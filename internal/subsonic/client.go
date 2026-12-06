// Package subsonic is a client for the Subsonic API and its OpenSubsonic extensions (Navidrome and others).
//
// Logins use the salted token (t = md5(password + salt)), so the password itself is never kept: only the token
// and salt are stored, in the system keychain. URLs carry the token: never log or persist them.
package subsonic

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Auth is a login: the server's base URL, the user, and a salted token.
type Auth struct {
	Server string `json:"server"`
	User   string `json:"user"`
	Token  string `json:"token"`
	Salt   string `json:"salt"`
}

// NewAuth makes a login from a password: a fresh salt and its token. The password isn't kept.
func NewAuth(server, user, password string) (Auth, error) {
	srv, err := NormalizeServer(server)
	if err != nil {
		return Auth{}, err
	}
	b := make([]byte, 8)
	rand.Read(b)
	salt := hex.EncodeToString(b)
	sum := md5.Sum([]byte(password + salt))
	return Auth{Server: srv, User: strings.TrimSpace(user), Token: hex.EncodeToString(sum[:]), Salt: salt}, nil
}

// NormalizeServer trims the address, adds https:// when no scheme is given and drops trailing slashes.
func NormalizeServer(s string) (string, error) {
	s = strings.TrimSpace(s)
	for strings.HasSuffix(s, "/") {
		s = strings.TrimSuffix(s, "/")
	}
	if s == "" {
		return "", errors.New("Enter the server's address")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("That isn't a server address")
	}
	return s, nil
}

// Error is an error the server answered with.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Unreachable is a request that never got an answer from the server (no network, the server down, a proxy in
// front of it answering 502/503/504). Its message never holds the URL.
type Unreachable struct{ Cause string }

func (e *Unreachable) Error() string { return "couldn't reach the server: " + e.Cause }

// IsUnreachable reports whether err means the server couldn't be reached (as opposed to the server answering
// with an error).
func IsUnreachable(err error) bool {
	var e *Unreachable
	return errors.As(err, &e)
}

// IsAuth reports whether err is the server refusing the login.
func IsAuth(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Code == 40 || e.Code == 41 || e.Code == 44)
}

// IsInvalidItem reports whether err is the server saying the request itself can't ever succeed: the thing it
// names doesn't exist (code 70) or a required parameter is missing (10). Only such an answer drops a queued play
// or like; a login refused, a 5xx, a proxy's page or no answer keep it for later.
func IsInvalidItem(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Code == 70 || e.Code == 10)
}

// IsNotFound reports whether err is the server saying the thing asked for doesn't exist (code 70).
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == 70
}

// OwnPlaylists keeps the playlists the signed-in user made. Server playlists carry their owner; names are compared
// without regard to case. A playlist whose server doesn't say who owns it counts as the user's. With shared true
// every playlist is kept (the ones other users made public too).
func OwnPlaylists(list []Playlist, user string, shared bool) []Playlist {
	if shared {
		return list
	}
	out := make([]Playlist, 0, len(list))
	for _, p := range list {
		if p.Owner == "" || strings.EqualFold(p.Owner, user) {
			out = append(out, p)
		}
	}
	return out
}

const (
	apiVersion = "1.16.1"
	clientName = "GoobMusic"
	userAgent  = "GoobMusic/0.1"
)

// Client talks to one server with one login. Safe for concurrent use.
type Client struct {
	auth Auth
	http *http.Client

	extMu sync.Mutex
	ext   map[string][]int
}

// New makes a client. The HTTP client keeps nothing on disk.
func New(a Auth) *Client {
	return &Client{auth: a, http: &http.Client{Timeout: 30 * time.Second}}
}

// Auth is the client's login.
func (c *Client) Auth() Auth { return c.auth }

func (c *Client) params(extra url.Values) url.Values {
	q := url.Values{}
	q.Set("u", c.auth.User)
	q.Set("t", c.auth.Token)
	q.Set("s", c.auth.Salt)
	q.Set("v", apiVersion)
	q.Set("c", clientName)
	for k, vs := range extra {
		q[k] = vs
	}
	return q
}

// URL is an endpoint's URL with the login (it carries the token: don't log or keep it).
func (c *Client) URL(endpoint string, extra url.Values) string {
	return c.auth.Server + "/rest/" + endpoint + "?" + c.params(extra).Encode()
}

// StreamURL is the URL mpv plays a song from (it carries the token).
func (c *Client) StreamURL(id string) string {
	return c.URL("stream", url.Values{"id": {id}})
}

// call runs an endpoint and decodes `subsonic-response` into out (which may be nil).
func (c *Client) call(ctx context.Context, endpoint string, extra url.Values, out any) error {
	q := c.params(extra)
	q.Set("f", "json")
	var req *http.Request
	var err error
	if len(extra) > 20 || len(q.Encode()) > 1500 { // long id lists don't fit a URL
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.auth.Server+"/rest/"+endpoint, strings.NewReader(q.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, c.auth.Server+"/rest/"+endpoint+"?"+q.Encode(), nil)
	}
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		// the URL in a *url.Error carries the token: keep only the cause
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			return &Unreachable{Cause: ue.Err.Error()}
		}
		return &Unreachable{Cause: "network error"}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout {
		return &Unreachable{Cause: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	if resp.StatusCode != http.StatusOK {
		return &Error{Code: -resp.StatusCode, Message: fmt.Sprintf("The server answered HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	var env struct {
		R json.RawMessage `json:"subsonic-response"`
	}
	if json.Unmarshal(body, &env) != nil || env.R == nil {
		return &Error{Code: -1, Message: "That doesn't look like a Subsonic server"}
	}
	var head struct {
		Status string `json:"status"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(env.R, &head)
	if head.Status != "ok" {
		if head.Error != nil {
			return &Error{Code: head.Error.Code, Message: head.Error.Message}
		}
		return &Error{Code: -1, Message: "The server refused the request"}
	}
	if out != nil {
		return json.Unmarshal(env.R, out)
	}
	return nil
}

// Ping checks the server and the login.
func (c *Client) Ping(ctx context.Context) error { return c.call(ctx, "ping", nil, nil) }

// Extensions are the server's OpenSubsonic extensions (name → versions); empty for a plain Subsonic server. An
// answer from the server is kept for the session (a plain server's error included); a failed request isn't, so
// the next call asks again.
func (c *Client) Extensions(ctx context.Context) map[string][]int {
	c.extMu.Lock()
	defer c.extMu.Unlock()
	if c.ext != nil {
		return c.ext
	}
	var r struct {
		Ext []struct {
			Name     string `json:"name"`
			Versions []int  `json:"versions"`
		} `json:"openSubsonicExtensions"`
	}
	err := c.call(ctx, "getOpenSubsonicExtensions", nil, &r)
	var apiErr *Error
	switch {
	case err == nil:
		ext := map[string][]int{}
		for _, e := range r.Ext {
			ext[e.Name] = e.Versions
		}
		c.ext = ext
	case errors.As(err, &apiErr) && apiErr.Code >= 0: // a Subsonic error, not HTTP or a broken answer
		c.ext = map[string][]int{} // the server answered: no extensions
	default:
		return map[string][]int{} // not reached: ask again next time
	}
	return c.ext
}

// --- the library ---

// Song is a track.
type Song struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Artist      string   `json:"artist"`
	ArtistID    string   `json:"artistId"`
	Album       string   `json:"album"`
	AlbumID     string   `json:"albumId"`
	AlbumArtist string   `json:"albumArtist"`
	Duration    float64  `json:"duration"`
	Track       int      `json:"track"`
	Disc        int      `json:"discNumber"`
	Year        int      `json:"year"`
	Genre       string   `json:"genre"`
	CoverArt    string   `json:"coverArt"`
	Suffix      string   `json:"suffix"`
	ContentType string   `json:"contentType"`
	Starred     bool     `json:"starred"`
	ISRC        []string `json:"isrc"`
	MBID        string   `json:"musicBrainzId"`
	Size        int64    `json:"size"`    // bytes of the original file (0: not given)
	BitRate     int      `json:"bitRate"` // kbit/s of the original (0: not given)
}

// Album is an album.
type Album struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Artist    string  `json:"artist"`
	ArtistID  string  `json:"artistId"`
	CoverArt  string  `json:"coverArt"`
	SongCount int     `json:"songCount"`
	Duration  float64 `json:"duration"`
	Year      int     `json:"year"`
	Genre     string  `json:"genre"`
	Starred   bool    `json:"starred"`
}

// Artist is an artist.
type Artist struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	AlbumCount int    `json:"albumCount"`
	CoverArt   string `json:"coverArt"`
	Starred    bool   `json:"starred"`
}

// Playlist is a playlist.
type Playlist struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	SongCount int     `json:"songCount"`
	Duration  float64 `json:"duration"`
	CoverArt  string  `json:"coverArt"`
	Owner     string  `json:"owner"`
}

// raw shapes: `starred` is a date on the wire; isrc may be a string on older servers.
type rawSong struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Artist      string          `json:"artist"`
	ArtistID    string          `json:"artistId"`
	Album       string          `json:"album"`
	AlbumID     string          `json:"albumId"`
	AlbumArtist string          `json:"displayAlbumArtist"`
	Duration    float64         `json:"duration"`
	Track       int             `json:"track"`
	Disc        int             `json:"discNumber"`
	Year        int             `json:"year"`
	Genre       string          `json:"genre"`
	CoverArt    string          `json:"coverArt"`
	Suffix      string          `json:"suffix"`
	ContentType string          `json:"contentType"`
	Starred     string          `json:"starred"`
	ISRC        json.RawMessage `json:"isrc"`
	MBID        string          `json:"musicBrainzId"`
	Size        int64           `json:"size"`
	BitRate     int             `json:"bitRate"`
}

func (r rawSong) song() Song {
	s := Song{ID: r.ID, Title: txt(r.Title), Artist: txt(r.Artist), ArtistID: r.ArtistID, Album: txt(r.Album),
		AlbumID: r.AlbumID, AlbumArtist: txt(r.AlbumArtist), Duration: r.Duration, Track: r.Track, Disc: r.Disc,
		Year: r.Year, Genre: txt(r.Genre), CoverArt: r.CoverArt, Suffix: r.Suffix, ContentType: r.ContentType,
		Starred: r.Starred != "", MBID: r.MBID, Size: r.Size, BitRate: r.BitRate}
	var list []string
	var one string
	if json.Unmarshal(r.ISRC, &list) == nil {
		s.ISRC = list
	} else if json.Unmarshal(r.ISRC, &one) == nil && one != "" {
		s.ISRC = []string{one}
	}
	return s
}

func songs(r []rawSong) []Song {
	out := make([]Song, len(r))
	for i, s := range r {
		out[i] = s.song()
	}
	return out
}

type rawAlbum struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Title     string  `json:"title"`
	Artist    string  `json:"artist"`
	ArtistID  string  `json:"artistId"`
	CoverArt  string  `json:"coverArt"`
	SongCount int     `json:"songCount"`
	Duration  float64 `json:"duration"`
	Year      int     `json:"year"`
	Genre     string  `json:"genre"`
	Starred   string  `json:"starred"`
	Song      []rawSong
}

func (r rawAlbum) album() Album {
	name := r.Name
	if name == "" {
		name = r.Title
	}
	return Album{ID: r.ID, Name: txt(name), Artist: txt(r.Artist), ArtistID: r.ArtistID, CoverArt: r.CoverArt,
		SongCount: r.SongCount, Duration: r.Duration, Year: r.Year, Genre: txt(r.Genre), Starred: r.Starred != ""}
}

func albums(r []rawAlbum) []Album {
	out := make([]Album, len(r))
	for i, a := range r {
		out[i] = a.album()
	}
	return out
}

type rawArtist struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	AlbumCount int        `json:"albumCount"`
	CoverArt   string     `json:"coverArt"`
	Starred    string     `json:"starred"`
	Album      []rawAlbum `json:"album"`
}

func (r rawArtist) artist() Artist {
	return Artist{ID: r.ID, Name: txt(r.Name), AlbumCount: r.AlbumCount, CoverArt: r.CoverArt, Starred: r.Starred != ""}
}

func artists(r []rawArtist) []Artist {
	out := make([]Artist, len(r))
	for i, a := range r {
		out[i] = a.artist()
	}
	return out
}

// txt decodes HTML entities some servers leave in tags ("It&#039;s").
func txt(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return html.UnescapeString(s)
}

// Artists lists every artist.
func (c *Client) Artists(ctx context.Context) ([]Artist, error) {
	var r struct {
		Artists struct {
			Index []struct {
				Artist []rawArtist `json:"artist"`
			} `json:"index"`
		} `json:"artists"`
	}
	if err := c.call(ctx, "getArtists", nil, &r); err != nil {
		return nil, err
	}
	var out []Artist
	for _, ix := range r.Artists.Index {
		out = append(out, artists(ix.Artist)...)
	}
	return out, nil
}

// Artist is an artist with their albums.
func (c *Client) Artist(ctx context.Context, id string) (Artist, []Album, error) {
	var r struct {
		Artist rawArtist `json:"artist"`
	}
	if err := c.call(ctx, "getArtist", url.Values{"id": {id}}, &r); err != nil {
		return Artist{}, nil, err
	}
	return r.Artist.artist(), albums(r.Artist.Album), nil
}

// AlbumList is one page of albums. kind: alphabeticalByName, alphabeticalByArtist, newest, recent, frequent,
// random, starred. size is at most 500.
func (c *Client) AlbumList(ctx context.Context, kind string, size, offset int) ([]Album, error) {
	var r struct {
		List struct {
			Album []rawAlbum `json:"album"`
		} `json:"albumList2"`
	}
	q := url.Values{"type": {kind}, "size": {strconv.Itoa(size)}, "offset": {strconv.Itoa(offset)}}
	if err := c.call(ctx, "getAlbumList2", q, &r); err != nil {
		return nil, err
	}
	return albums(r.List.Album), nil
}

// AllAlbums pages through every album (500 at a time, up to 10,000).
func (c *Client) AllAlbums(ctx context.Context, kind string) ([]Album, error) {
	var all []Album
	seen := map[string]bool{}
	for page := 0; page < 20; page++ {
		part, err := c.AlbumList(ctx, kind, 500, page*500)
		if err != nil {
			return all, err
		}
		for _, a := range part {
			if !seen[a.ID] {
				seen[a.ID] = true
				all = append(all, a)
			}
		}
		if len(part) < 500 || kind == "random" {
			break
		}
	}
	return all, nil
}

// Album is an album with its songs.
func (c *Client) Album(ctx context.Context, id string) (Album, []Song, error) {
	var r struct {
		Album rawAlbum `json:"album"`
	}
	if err := c.call(ctx, "getAlbum", url.Values{"id": {id}}, &r); err != nil {
		return Album{}, nil, err
	}
	return r.Album.album(), songs(r.Album.Song), nil
}

// Song is one song.
func (c *Client) Song(ctx context.Context, id string) (Song, error) {
	var r struct {
		Song rawSong `json:"song"`
	}
	if err := c.call(ctx, "getSong", url.Values{"id": {id}}, &r); err != nil {
		return Song{}, err
	}
	return r.Song.song(), nil
}

// Playlists lists the playlists.
func (c *Client) Playlists(ctx context.Context) ([]Playlist, error) {
	var r struct {
		Playlists struct {
			Playlist []Playlist `json:"playlist"`
		} `json:"playlists"`
	}
	if err := c.call(ctx, "getPlaylists", nil, &r); err != nil {
		return nil, err
	}
	for i := range r.Playlists.Playlist {
		r.Playlists.Playlist[i].Name = txt(r.Playlists.Playlist[i].Name)
	}
	return r.Playlists.Playlist, nil
}

// Playlist is a playlist with its songs (the same song may appear twice).
func (c *Client) Playlist(ctx context.Context, id string) (Playlist, []Song, error) {
	var r struct {
		Playlist struct {
			Playlist
			Entry []rawSong `json:"entry"`
		} `json:"playlist"`
	}
	if err := c.call(ctx, "getPlaylist", url.Values{"id": {id}}, &r); err != nil {
		return Playlist{}, nil, err
	}
	p := r.Playlist.Playlist
	p.Name = txt(p.Name)
	return p, songs(r.Playlist.Entry), nil
}

// Starred is what the user has liked.
type Starred struct {
	Songs   []Song   `json:"songs"`
	Albums  []Album  `json:"albums"`
	Artists []Artist `json:"artists"`
}

// Starred lists the liked songs, albums and artists.
func (c *Client) Starred(ctx context.Context) (Starred, error) {
	var r struct {
		S struct {
			Song   []rawSong   `json:"song"`
			Album  []rawAlbum  `json:"album"`
			Artist []rawArtist `json:"artist"`
		} `json:"starred2"`
	}
	if err := c.call(ctx, "getStarred2", nil, &r); err != nil {
		return Starred{}, err
	}
	return Starred{Songs: songs(r.S.Song), Albums: albums(r.S.Album), Artists: artists(r.S.Artist)}, nil
}

// SearchResult holds what search3 found.
type SearchResult struct {
	Songs   []Song   `json:"songs"`
	Albums  []Album  `json:"albums"`
	Artists []Artist `json:"artists"`
}

// Search runs search3 with the given counts (and song offset, for paging songs).
func (c *Client) Search(ctx context.Context, query string, songCount, albumCount, artistCount, songOffset int) (SearchResult, error) {
	var r struct {
		S struct {
			Song   []rawSong   `json:"song"`
			Album  []rawAlbum  `json:"album"`
			Artist []rawArtist `json:"artist"`
		} `json:"searchResult3"`
	}
	q := url.Values{"query": {query}, "songCount": {strconv.Itoa(songCount)}, "albumCount": {strconv.Itoa(albumCount)},
		"artistCount": {strconv.Itoa(artistCount)}, "songOffset": {strconv.Itoa(songOffset)}}
	if err := c.call(ctx, "search3", q, &r); err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Songs: songs(r.S.Song), Albums: albums(r.S.Album), Artists: artists(r.S.Artist)}, nil
}

// Star likes songs (or albums with album=true).
func (c *Client) Star(ctx context.Context, on bool, ids ...string) error {
	ep := "unstar"
	if on {
		ep = "star"
	}
	return c.call(ctx, ep, url.Values{"id": ids}, nil)
}

// Scrobble reports a play: submission false is "now playing", true counts it as played.
func (c *Client) Scrobble(ctx context.Context, id string, submission bool, at time.Time) error {
	return c.call(ctx, "scrobble", url.Values{"id": {id}, "submission": {strconv.FormatBool(submission)},
		"time": {strconv.FormatInt(at.UnixMilli(), 10)}}, nil)
}

// Cover fetches cover art at size px (0: the server's size).
func (c *Client) Cover(ctx context.Context, id string, size int) ([]byte, string, error) {
	q := url.Values{"id": {id}}
	if size > 0 {
		q.Set("size", strconv.Itoa(size))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL("getCoverArt", q), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil { // given up by the caller (the page scrolled on): says nothing about the server
			return nil, "", ctx.Err()
		}
		return nil, "", &Unreachable{Cause: "network error"}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, "", err
	}
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK || strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/xml") {
		return nil, "", &Error{Code: 70, Message: "No cover art"}
	}
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	return data, ct, nil
}

// TopSongs is an artist's most played songs as the server ranks them (getTopSongs takes the artist's name).
// Servers without play data (or without the call) give an empty list.
func (c *Client) TopSongs(ctx context.Context, artist string, count int) ([]Song, error) {
	var r struct {
		Top struct {
			Song []rawSong `json:"song"`
		} `json:"topSongs"`
	}
	if err := c.call(ctx, "getTopSongs", url.Values{"artist": {artist}, "count": {strconv.Itoa(count)}}, &r); err != nil {
		return nil, err
	}
	return songs(r.Top.Song), nil
}

// SimilarArtists lists artists the server calls similar (getArtistInfo2), only those in the library.
func (c *Client) SimilarArtists(ctx context.Context, id string, count int) ([]Artist, error) {
	var r struct {
		Info struct {
			Similar []rawArtist `json:"similarArtist"`
		} `json:"artistInfo2"`
	}
	q := url.Values{"id": {id}, "count": {strconv.Itoa(count)}, "includeNotPresent": {"false"}}
	if err := c.call(ctx, "getArtistInfo2", q, &r); err != nil {
		return nil, err
	}
	out := artists(r.Info.Similar)
	// some servers list artists that aren't in the library even when asked not to; they have no id
	return slices.DeleteFunc(out, func(a Artist) bool { return a.ID == "" }), nil
}

// RandomSongs is a random pick of songs.
func (c *Client) RandomSongs(ctx context.Context, size int) ([]Song, error) {
	var r struct {
		R struct {
			Song []rawSong `json:"song"`
		} `json:"randomSongs"`
	}
	if err := c.call(ctx, "getRandomSongs", url.Values{"size": {strconv.Itoa(size)}}, &r); err != nil {
		return nil, err
	}
	return songs(r.R.Song), nil
}

// Songs is one page of every song in the library: search3 with an empty query, which Navidrome and the
// OpenSubsonic servers answer with everything (in their own order).
func (c *Client) Songs(ctx context.Context, offset, count int) ([]Song, error) {
	r, err := c.Search(ctx, `""`, count, 0, 0, offset)
	return r.Songs, err
}

// AddToPlaylist appends songs to a playlist.
func (c *Client) AddToPlaylist(ctx context.Context, playlistID string, songIDs ...string) error {
	return c.call(ctx, "updatePlaylist", url.Values{"playlistId": {playlistID}, "songIdToAdd": songIDs}, nil)
}

// CreatePlaylist makes a playlist with the given songs and returns it.
func (c *Client) CreatePlaylist(ctx context.Context, name string, songIDs ...string) (Playlist, error) {
	var r struct {
		Playlist Playlist `json:"playlist"`
	}
	if err := c.call(ctx, "createPlaylist", url.Values{"name": {name}, "songId": songIDs}, &r); err != nil {
		return Playlist{}, err
	}
	r.Playlist.Name = txt(r.Playlist.Name)
	return r.Playlist, nil
}

// OpenDownload asks for a song's file to keep: the original through `download`, or with format (such as "mp3" or
// "opus") a copy made by the server through `stream` with format and maxBitRate (kbps; 0 the server's choice).
// from > 0 asks for the rest of the file from that byte, with ifRange (an ETag or Last-Modified value from the
// first answer) so a file that changed on the server comes back whole (200) instead of as a part (206). The caller
// closes the body. An answer that is a Subsonic error comes back as *Error.
func (c *Client) OpenDownload(ctx context.Context, id, format string, kbps int, from int64, ifRange string) (*http.Response, error) {
	q := url.Values{"id": {id}}
	ep := "download"
	if format != "" {
		ep = "stream"
		q.Set("format", format)
		if kbps > 0 {
			q.Set("maxBitRate", strconv.Itoa(kbps))
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL(ep, q), nil)
	if err != nil {
		return nil, errors.New("bad request")
	}
	req.Header.Set("User-Agent", userAgent)
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
		if ifRange != "" {
			req.Header.Set("If-Range", ifRange)
		}
	}
	resp, err := downloadHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, &Unreachable{Cause: ue.Err.Error()}
		}
		return nil, &Unreachable{Cause: "network error"}
	}
	switch {
	case resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout:
		resp.Body.Close()
		return nil, &Unreachable{Cause: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent:
		resp.Body.Close()
		return nil, &Error{Code: -resp.StatusCode, Message: fmt.Sprintf("The server answered HTTP %d", resp.StatusCode)}
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !audioType(ct) {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var env struct {
			R struct {
				Error *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"subsonic-response"`
		}
		if json.Unmarshal(body, &env) == nil && env.R.Error != nil {
			return nil, &Error{Code: env.R.Error.Code, Message: env.R.Error.Message}
		}
		return nil, &Error{Code: -1, Message: "The server sent no file"}
	}
	return resp, nil
}

// audioType: a Content-Type a song's file may come with (audio, or bytes of no stated kind). Anything else (an
// error page, a proxy's or captive portal's HTML, JSON) is not the song.
func audioType(ct string) bool {
	mt, _, _ := strings.Cut(ct, ";")
	mt = strings.TrimSpace(mt)
	return strings.HasPrefix(mt, "audio/") || mt == "application/octet-stream" || mt == "application/ogg" ||
		mt == "application/x-ogg" || mt == "application/flac" || mt == "application/x-flac"
}

// downloadHTTP has no overall time limit (a large file takes as long as it takes), only for connecting and for
// the answer's headers.
var downloadHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
	MaxIdleConnsPerHost:   4,
}}
