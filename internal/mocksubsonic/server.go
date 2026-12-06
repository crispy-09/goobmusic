package mocksubsonic

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Made-up credentials accepted by the mock server.
const (
	User     = "test"
	Password = "test-password"
)

const (
	apiVersion      = "1.16.1"
	serverType      = "goobmock"
	serverVersion   = "0.1.0"
	ignoredArticles = "The El La Los Las Le Les"
	timeFormat      = "2006-01-02T15:04:05.000Z"
)

// Subsonic error codes used here.
const (
	errGeneric    = 0
	errMissing    = 10
	errWrongCreds = 40
	errNotFound   = 70
)

// Scrobble is one id of one scrobble call, in the order received.
type Scrobble struct {
	ID         string
	Submission bool
	Time       int64 // ms since the epoch
}

// Server is the mock Subsonic server.
type Server struct {
	lib    *library
	artDir string

	mu         sync.Mutex
	starred    map[string]time.Time // song, album or artist id -> when
	playCount  map[string]int       // song or album id
	lastPlayed map[string]time.Time // song or album id
	scrobbles  []Scrobble
	requests   map[string]int
	delay      time.Duration
	artCache   map[string][]byte

	handlers map[string]handlerFunc

	plMu sync.RWMutex // guards lib.playlists, lib.playlistByID and their entries (playlists can be edited)

	// test hooks for downloads (guarded by mu)
	gone     map[string]bool   // songs removed from the server
	fileFor  map[string]string // a song's file replaced (another file, another size)
	sizeFor  map[string]int64
	cutAfter int64           // stream/download answers stop after this many bytes (0: whole)
	hiddenPl map[string]bool // playlists getPlaylist says are gone (SetPlaylistGone)
	// streamHook answers stream and download requests instead of the server when it returns true (tests of
	// broken servers and proxies)
	streamHook func(w http.ResponseWriter, r *http.Request) bool
	rate       int64 // stream/download bytes per second (0: as fast as possible)
	lastStream url.Values
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func fail(code int, format string, a ...any) *apiError {
	return &apiError{code, fmt.Sprintf(format, a...)}
}

// A handler returns the payload to merge into "subsonic-response", or nil
// after writing a binary answer itself.
type handlerFunc func(w http.ResponseWriter, r *http.Request) (map[string]any, *apiError)

// New generates the library's audio and artwork into dataDir (reusing files
// already there when they match) and returns a server.
func New(dataDir string) (*Server, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	lib := buildLibrary()
	if err := generate(dataDir, lib); err != nil {
		return nil, err
	}
	s := &Server{
		lib:        lib,
		artDir:     filepath.Join(dataDir, "art"),
		starred:    map[string]time.Time{},
		playCount:  map[string]int{},
		lastPlayed: map[string]time.Time{},
		requests:   map[string]int{},
		artCache:   map[string][]byte{},
	}
	st := baseTime.Add(100 * 24 * time.Hour)
	for i, id := range []string{"tr-0001", "tr-0005", "tr-0007", "tr-0010", "tr-0250", "al-1", "al-3", "ar-2"} {
		s.starred[id] = st.Add(time.Duration(i) * time.Hour)
	}
	// Some play history so "recent" and "frequent" lists have content.
	for i, p := range []struct {
		id    string
		count int
	}{{"al-1", 5}, {"al-3", 2}, {"al-6", 1}, {"al-4", 3}} {
		s.playCount[p.id] = p.count
		s.lastPlayed[p.id] = st.Add(time.Duration(10+i) * time.Hour)
		al := lib.albumByID[p.id]
		s.playCount[al.Songs[0].ID] = p.count
		s.lastPlayed[al.Songs[0].ID] = s.lastPlayed[p.id]
	}
	s.handlers = map[string]handlerFunc{
		"ping":                      s.ping,
		"getLicense":                s.getLicense,
		"getOpenSubsonicExtensions": s.getExtensions,
		"getArtists":                s.getArtists,
		"getArtist":                 s.getArtist,
		"getAlbum":                  s.getAlbum,
		"getSong":                   s.getSong,
		"getAlbumList2":             s.getAlbumList2,
		"getPlaylists":              s.getPlaylists,
		"createPlaylist":            s.createPlaylist,
		"updatePlaylist":            s.updatePlaylist,
		"getTopSongs":               s.getTopSongs,
		"getArtistInfo2":            s.getArtistInfo2,
		"getRandomSongs":            s.getRandomSongs,
		"getPlaylist":               s.getPlaylist,
		"getStarred2":               s.getStarred2,
		"star":                      s.star,
		"unstar":                    s.unstar,
		"search3":                   s.search3,
		"stream":                    s.stream,
		"download":                  s.stream,
		"getCoverArt":               s.getCoverArt,
		"getLyricsBySongId":         s.getLyricsBySongID,
		"getLyrics":                 s.getLyrics,
		"scrobble":                  s.scrobble,
	}
	return s, nil
}

// Handler serves the Subsonic REST API under /rest/.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/rest/", s.serveREST)
	return mux
}

// Scrobbles returns the scrobbles received so far, in order.
func (s *Server) Scrobbles() []Scrobble {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.scrobbles)
}

// Requests returns how many times an endpoint (e.g. "stream") was called.
func (s *Server) Requests(endpoint string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[strings.TrimSuffix(endpoint, ".view")]
}

// SetDelay delays every API answer by d (0 turns it off).
func (s *Server) SetDelay(d time.Duration) {
	s.mu.Lock()
	s.delay = d
	s.mu.Unlock()
}

// GaplessAlbum returns the Gapless Suite's id and its track ids in order.
func (s *Server) GaplessAlbum() (id string, trackIDs []string) {
	for _, t := range s.lib.gapless.Songs {
		trackIDs = append(trackIDs, t.ID)
	}
	return s.lib.gapless.ID, trackIDs
}

// Starred says whether a song, album or artist is liked on the mock.
func (s *Server) Starred(id string) bool { return s.isStarred(id) }

// SweepSong is the id of the Test Tones sweep (SweepFrom to SweepTo Hz over SweepSecs seconds).
func (s *Server) SweepSong() string { return s.lib.sweep.ID }

func (s *Server) serveREST(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")
	s.mu.Lock()
	s.requests[name]++
	d := s.delay
	s.mu.Unlock()
	if d > 0 {
		t := time.NewTimer(d)
		select {
		case <-t.C:
		case <-r.Context().Done():
			t.Stop()
			return
		}
	}
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusOK, nil, fail(errGeneric, "bad request: %v", err))
		return
	}
	h, ok := s.handlers[name]
	if !ok {
		writeJSON(w, http.StatusNotFound, nil, fail(errGeneric, "unknown endpoint %q", name))
		return
	}
	if e := checkAuth(r.Form); e != nil {
		writeJSON(w, http.StatusOK, nil, e)
		return
	}
	payload, e := h(w, r)
	if e != nil {
		writeJSON(w, http.StatusOK, nil, e)
		return
	}
	if payload != nil {
		writeJSON(w, http.StatusOK, payload, nil)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload map[string]any, e *apiError) {
	resp := map[string]any{
		"status":        "ok",
		"version":       apiVersion,
		"type":          serverType,
		"serverVersion": serverVersion,
		"openSubsonic":  true,
	}
	for k, v := range payload {
		resp[k] = v
	}
	if e != nil {
		resp["status"] = "failed"
		resp["error"] = e
	}
	b, _ := json.Marshal(map[string]any{"subsonic-response": resp})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b)
}

func checkAuth(f url.Values) *apiError {
	for _, k := range []string{"u", "v", "c"} {
		if f.Get(k) == "" {
			return fail(errMissing, "Required parameter is missing: %s", k)
		}
	}
	ok := false
	switch {
	case f.Get("t") != "" || f.Get("s") != "":
		if f.Get("t") == "" || f.Get("s") == "" {
			return fail(errMissing, "Required parameter is missing: t and s go together")
		}
		sum := md5.Sum([]byte(Password + f.Get("s")))
		ok = strings.EqualFold(f.Get("t"), hex.EncodeToString(sum[:]))
	case f.Get("p") != "":
		p := f.Get("p")
		if h, found := strings.CutPrefix(p, "enc:"); found {
			b, err := hex.DecodeString(h)
			if err != nil {
				return fail(errWrongCreds, "Wrong username or password")
			}
			p = string(b)
		}
		ok = p == Password
	default:
		return fail(errMissing, "Required parameter is missing: p or t and s")
	}
	if !ok || f.Get("u") != User {
		return fail(errWrongCreds, "Wrong username or password")
	}
	return nil
}

// ---- parameter helpers

func required(r *http.Request, key string) (string, *apiError) {
	v := r.Form.Get(key)
	if v == "" {
		return "", fail(errMissing, "Required parameter is missing: %s", key)
	}
	return v, nil
}

func intParam(r *http.Request, key string, def int) (int, *apiError) {
	v := r.Form.Get(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fail(errGeneric, "Invalid value for %s: %q", key, v)
	}
	return n, nil
}

func boolParam(r *http.Request, key string, def bool) bool {
	v := r.Form.Get(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func page[T any](items []T, offset, size int) []T {
	offset = max(0, offset)
	size = max(0, size)
	if offset >= len(items) {
		return []T{}
	}
	return items[offset:min(len(items), offset+size)]
}

func ts(t time.Time) string { return t.UTC().Format(timeFormat) }

// ---- object encoding (callers hold no lock; these take it)

func (s *Server) songJSON(t *song) map[string]any {
	al := t.Album
	ar := al.Artist
	m := map[string]any{
		"id":                 t.ID,
		"parent":             al.ID,
		"isDir":              false,
		"title":              t.Title,
		"album":              al.Name,
		"artist":             ar.Name,
		"displayArtist":      ar.Name,
		"displayAlbumArtist": ar.Name,
		"artists":            []map[string]any{{"id": ar.ID, "name": ar.Name}},
		"albumArtists":       []map[string]any{{"id": ar.ID, "name": ar.Name}},
		"track":              t.Track,
		"discNumber":         t.Disc,
		"year":               al.Year,
		"genre":              al.Genre,
		"coverArt":           al.ID,
		"size":               t.Size,
		"contentType":        t.ContentType,
		"suffix":             t.Suffix,
		"duration":           t.DurationSeconds(),
		"bitRate":            t.BitRate,
		"samplingRate":       SampleRate,
		"channelCount":       2,
		"path":               fmt.Sprintf("%s/%s/%02d - %s.%s", ar.Name, al.Name, t.Track, shortTitle(t.Title), t.Suffix),
		"albumId":            al.ID,
		"artistId":           ar.ID,
		"type":               "music",
		"mediaType":          "song",
		"created":            ts(al.Created),
	}
	if len(t.ISRC) > 0 {
		m["isrc"] = t.ISRC
	}
	if t.MBID != "" {
		m["musicBrainzId"] = t.MBID
	}
	s.mu.Lock()
	if n, ok := s.sizeFor[t.ID]; ok {
		m["size"] = n
	}
	if st, ok := s.starred[t.ID]; ok {
		m["starred"] = ts(st)
	}
	if n := s.playCount[t.ID]; n > 0 {
		m["playCount"] = n
		m["played"] = ts(s.lastPlayed[t.ID])
	}
	s.mu.Unlock()
	return m
}

func shortTitle(t string) string {
	if len(t) > 60 {
		t = strings.TrimSpace(t[:60])
	}
	return t
}

func (s *Server) albumJSON(al *album, withSongs bool) map[string]any {
	dur := 0
	for _, t := range al.Songs {
		dur += t.DurationSeconds()
	}
	m := map[string]any{
		"id":            al.ID,
		"name":          al.Name,
		"artist":        al.Artist.Name,
		"artistId":      al.Artist.ID,
		"displayArtist": al.Artist.Name,
		"artists":       []map[string]any{{"id": al.Artist.ID, "name": al.Artist.Name}},
		"coverArt":      al.ID,
		"songCount":     len(al.Songs),
		"duration":      dur,
		"year":          al.Year,
		"genre":         al.Genre,
		"created":       ts(al.Created),
	}
	if al.MBID != "" {
		m["musicBrainzId"] = al.MBID
	}
	s.mu.Lock()
	if st, ok := s.starred[al.ID]; ok {
		m["starred"] = ts(st)
	}
	if n := s.playCount[al.ID]; n > 0 {
		m["playCount"] = n
		m["played"] = ts(s.lastPlayed[al.ID])
	}
	s.mu.Unlock()
	if withSongs {
		songs := make([]map[string]any, 0, len(al.Songs))
		for _, t := range al.Songs {
			if !s.isGone(t.ID) {
				songs = append(songs, s.songJSON(t))
			}
		}
		m["song"] = songs
	}
	return m
}

func (s *Server) artistJSON(ar *artist, withAlbums bool) map[string]any {
	m := map[string]any{
		"id":         ar.ID,
		"name":       ar.Name,
		"albumCount": len(ar.albums),
		"coverArt":   ar.ID,
	}
	s.mu.Lock()
	if st, ok := s.starred[ar.ID]; ok {
		m["starred"] = ts(st)
	}
	s.mu.Unlock()
	if withAlbums {
		albums := make([]map[string]any, 0, len(ar.albums))
		for _, al := range ar.albums {
			albums = append(albums, s.albumJSON(al, false))
		}
		m["album"] = albums
	}
	return m
}

func (s *Server) playlistJSON(p *playlist, withEntries bool) map[string]any {
	dur := 0
	for _, t := range p.Entries {
		dur += t.DurationSeconds()
	}
	owner := p.Owner
	if owner == "" {
		owner = User
	}
	m := map[string]any{
		"id":        p.ID,
		"name":      p.Name,
		"comment":   p.Comment,
		"owner":     owner,
		"public":    false,
		"songCount": len(p.Entries),
		"duration":  dur,
		"created":   ts(p.Created),
		"changed":   ts(p.Created),
	}
	if len(p.Entries) > 0 {
		m["coverArt"] = p.ID
	}
	if withEntries {
		entries := make([]map[string]any, 0, len(p.Entries))
		for _, t := range p.Entries {
			if !s.isGone(t.ID) {
				entries = append(entries, s.songJSON(t))
			}
		}
		m["entry"] = entries
	}
	return m
}

// ---- endpoints

func (s *Server) ping(http.ResponseWriter, *http.Request) (map[string]any, *apiError) {
	return map[string]any{}, nil
}

func (s *Server) getLicense(http.ResponseWriter, *http.Request) (map[string]any, *apiError) {
	return map[string]any{"license": map[string]any{
		"valid": true, "email": "test@example.invalid", "licenseExpires": "2099-12-31T00:00:00.000Z",
	}}, nil
}

func (s *Server) getExtensions(http.ResponseWriter, *http.Request) (map[string]any, *apiError) {
	return map[string]any{"openSubsonicExtensions": []map[string]any{
		{"name": "songLyrics", "versions": []int{1, 2}},
	}}, nil
}

// sortName strips an ignored leading article.
func sortName(name string) string {
	for _, a := range strings.Fields(ignoredArticles) {
		if rest, ok := strings.CutPrefix(name, a+" "); ok {
			return rest
		}
	}
	return name
}

func indexLetter(name string) string {
	n := sortName(name)
	if n == "" {
		return "#"
	}
	c := n[0]
	if c >= 'a' && c <= 'z' {
		c -= 'a' - 'A'
	}
	if c >= 'A' && c <= 'Z' {
		return string(c)
	}
	return "#"
}

func (s *Server) getArtists(http.ResponseWriter, *http.Request) (map[string]any, *apiError) {
	artists := slices.Clone(s.lib.artists)
	slices.SortFunc(artists, func(a, b *artist) int {
		return strings.Compare(strings.ToLower(sortName(a.Name)), strings.ToLower(sortName(b.Name)))
	})
	var index []map[string]any
	var cur string
	var list []map[string]any
	flush := func() {
		if list != nil {
			index = append(index, map[string]any{"name": cur, "artist": list})
		}
	}
	for _, a := range artists {
		l := indexLetter(a.Name)
		if l != cur {
			flush()
			cur, list = l, nil
		}
		list = append(list, s.artistJSON(a, false))
	}
	flush()
	// "#" sorts first, as Subsonic servers usually do.
	slices.SortStableFunc(index, func(a, b map[string]any) int {
		return strings.Compare(a["name"].(string), b["name"].(string))
	})
	return map[string]any{"artists": map[string]any{"ignoredArticles": ignoredArticles, "index": index}}, nil
}

func (s *Server) getArtist(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	ar := s.lib.artistByID[id]
	if ar == nil {
		return nil, fail(errNotFound, "Artist not found")
	}
	return map[string]any{"artist": s.artistJSON(ar, true)}, nil
}

func (s *Server) getAlbum(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	al := s.lib.albumByID[id]
	if al == nil {
		return nil, fail(errNotFound, "Album not found")
	}
	return map[string]any{"album": s.albumJSON(al, true)}, nil
}

func (s *Server) getSong(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	t := s.lib.songByID[id]
	if t == nil || s.isGone(id) {
		return nil, fail(errNotFound, "Song not found")
	}
	return map[string]any{"song": s.songJSON(t)}, nil
}

func (s *Server) getAlbumList2(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	typ, e := required(r, "type")
	if e != nil {
		return nil, e
	}
	size, e := intParam(r, "size", 10)
	if e != nil {
		return nil, e
	}
	offset, e := intParam(r, "offset", 0)
	if e != nil {
		return nil, e
	}
	size = min(size, 500)
	albums := slices.Clone(s.lib.albums)
	byName := func(a, b *album) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }
	s.mu.Lock()
	switch typ {
	case "alphabeticalByName":
		slices.SortStableFunc(albums, byName)
	case "alphabeticalByArtist":
		slices.SortStableFunc(albums, func(a, b *album) int {
			if c := strings.Compare(strings.ToLower(sortName(a.Artist.Name)), strings.ToLower(sortName(b.Artist.Name))); c != 0 {
				return c
			}
			return byName(a, b)
		})
	case "newest":
		slices.SortStableFunc(albums, func(a, b *album) int { return b.Created.Compare(a.Created) })
	case "recent":
		albums = slices.DeleteFunc(albums, func(a *album) bool { return s.playCount[a.ID] == 0 })
		slices.SortStableFunc(albums, func(a, b *album) int { return s.lastPlayed[b.ID].Compare(s.lastPlayed[a.ID]) })
	case "frequent":
		albums = slices.DeleteFunc(albums, func(a *album) bool { return s.playCount[a.ID] == 0 })
		slices.SortStableFunc(albums, func(a, b *album) int { return s.playCount[b.ID] - s.playCount[a.ID] })
	case "random":
		rand.Shuffle(len(albums), func(i, j int) { albums[i], albums[j] = albums[j], albums[i] })
	case "starred":
		albums = slices.DeleteFunc(albums, func(a *album) bool { _, ok := s.starred[a.ID]; return !ok })
		slices.SortStableFunc(albums, byName)
	case "byYear":
		from, err1 := strconv.Atoi(r.Form.Get("fromYear"))
		to, err2 := strconv.Atoi(r.Form.Get("toYear"))
		if err1 != nil || err2 != nil {
			s.mu.Unlock()
			return nil, fail(errMissing, "Required parameter is missing: fromYear and toYear")
		}
		lo, hi := min(from, to), max(from, to)
		albums = slices.DeleteFunc(albums, func(a *album) bool { return a.Year < lo || a.Year > hi })
		slices.SortStableFunc(albums, func(a, b *album) int {
			if from > to {
				return b.Year - a.Year
			}
			return a.Year - b.Year
		})
	case "byGenre":
		g := r.Form.Get("genre")
		if g == "" {
			s.mu.Unlock()
			return nil, fail(errMissing, "Required parameter is missing: genre")
		}
		albums = slices.DeleteFunc(albums, func(a *album) bool { return !strings.EqualFold(a.Genre, g) })
	default:
		s.mu.Unlock()
		return nil, fail(errGeneric, "Invalid list type: %s", typ)
	}
	s.mu.Unlock()
	out := []map[string]any{}
	for _, al := range page(albums, offset, size) {
		out = append(out, s.albumJSON(al, false))
	}
	return map[string]any{"albumList2": map[string]any{"album": out}}, nil
}

func (s *Server) getPlaylists(http.ResponseWriter, *http.Request) (map[string]any, *apiError) {
	s.plMu.RLock()
	defer s.plMu.RUnlock()
	out := []map[string]any{}
	for _, p := range s.lib.playlists {
		out = append(out, s.playlistJSON(p, false))
	}
	return map[string]any{"playlists": map[string]any{"playlist": out}}, nil
}

func (s *Server) getPlaylist(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	s.plMu.RLock()
	defer s.plMu.RUnlock()
	p := s.lib.playlistByID[id]
	s.mu.Lock()
	hidden := s.hiddenPl[id]
	s.mu.Unlock()
	if p == nil || hidden {
		return nil, fail(errNotFound, "Playlist not found")
	}
	return map[string]any{"playlist": s.playlistJSON(p, true)}, nil
}

func (s *Server) isStarred(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.starred[id]
	return ok
}

func (s *Server) getStarred2(http.ResponseWriter, *http.Request) (map[string]any, *apiError) {
	artists, albums, songs := []map[string]any{}, []map[string]any{}, []map[string]any{}
	for _, a := range s.lib.artists {
		if s.isStarred(a.ID) {
			artists = append(artists, s.artistJSON(a, false))
		}
	}
	for _, a := range s.lib.albums {
		if s.isStarred(a.ID) {
			albums = append(albums, s.albumJSON(a, false))
		}
	}
	for _, t := range s.lib.songs {
		if s.isStarred(t.ID) && !s.isGone(t.ID) {
			songs = append(songs, s.songJSON(t))
		}
	}
	return map[string]any{"starred2": map[string]any{"artist": artists, "album": albums, "song": songs}}, nil
}

func (s *Server) exists(id string) bool {
	return s.lib.songByID[id] != nil || s.lib.albumByID[id] != nil || s.lib.artistByID[id] != nil
}

func (s *Server) setStar(r *http.Request, on bool) (map[string]any, *apiError) {
	var ids []string
	ids = append(ids, r.Form["id"]...)
	ids = append(ids, r.Form["albumId"]...)
	ids = append(ids, r.Form["artistId"]...)
	ids = slices.DeleteFunc(ids, func(id string) bool { return id == "" })
	if len(ids) == 0 {
		return nil, fail(errMissing, "Required parameter is missing: id, albumId or artistId")
	}
	for _, id := range ids {
		if !s.exists(id) {
			return nil, fail(errNotFound, "Item not found: %s", id)
		}
	}
	s.mu.Lock()
	now := time.Now()
	for _, id := range ids {
		if on {
			if _, ok := s.starred[id]; !ok {
				s.starred[id] = now
			}
		} else {
			delete(s.starred, id)
		}
	}
	s.mu.Unlock()
	return map[string]any{}, nil
}

func (s *Server) star(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	return s.setStar(r, true)
}

func (s *Server) unstar(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	return s.setStar(r, false)
}

func (s *Server) search3(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	q := strings.TrimSpace(r.Form.Get("query"))
	if q == `""` {
		q = ""
	}
	q = strings.ToLower(q)
	match := func(name string) bool { return q == "" || strings.Contains(strings.ToLower(name), q) }
	var nums [6]int
	for i, k := range []string{"artistCount", "artistOffset", "albumCount", "albumOffset", "songCount", "songOffset"} {
		def := 0
		if i%2 == 0 {
			def = 20
		}
		n, e := intParam(r, k, def)
		if e != nil {
			return nil, e
		}
		nums[i] = n
	}
	var artists []*artist
	for _, a := range s.lib.artists {
		if match(a.Name) {
			artists = append(artists, a)
		}
	}
	var albums []*album
	for _, a := range s.lib.albums {
		if match(a.Name) {
			albums = append(albums, a)
		}
	}
	var songs []*song
	for _, t := range s.lib.songs {
		if match(t.Title) {
			songs = append(songs, t)
		}
	}
	ra, rl, rs := []map[string]any{}, []map[string]any{}, []map[string]any{}
	for _, a := range page(artists, nums[1], nums[0]) {
		ra = append(ra, s.artistJSON(a, false))
	}
	for _, a := range page(albums, nums[3], nums[2]) {
		rl = append(rl, s.albumJSON(a, false))
	}
	for _, t := range page(songs, nums[5], nums[4]) {
		rs = append(rs, s.songJSON(t))
	}
	return map[string]any{"searchResult3": map[string]any{"artist": ra, "album": rl, "song": rs}}, nil
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	hook := s.streamHook
	s.mu.Unlock()
	if hook != nil && hook(w, r) {
		return nil, nil
	}
	t := s.lib.songByID[id]
	if t == nil || s.isGone(id) {
		return nil, fail(errNotFound, "Song not found")
	}
	s.mu.Lock()
	file := t.File
	if f := s.fileFor[id]; f != "" {
		file = f
	}
	s.lastStream = url.Values{"_endpoint": {strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")}, "_range": {r.Header.Get("Range")}}
	for k, v := range r.Form {
		if k != "t" && k != "s" && k != "p" {
			s.lastStream[k] = v
		}
	}
	cut, rate := s.cutAfter, s.rate
	s.mu.Unlock()
	contentType := t.ContentType
	if format := r.Form.Get("format"); format != "" && format != "raw" && strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view") == "stream" {
		// a conversion, as Navidrome makes with ffmpeg; without ffmpeg the original is sent (as a server with no
		// converter set up for the format does)
		if out, ct, err := s.converted(file, r.Form.Get("format"), r.Form.Get("maxBitRate")); err == nil {
			file, contentType = out, ct
		}
	}
	if cut > 0 || rate > 0 {
		w = &limitedWriter{ResponseWriter: w, left: cut, rate: rate}
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, fail(errGeneric, "cannot open audio: %v", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fail(errGeneric, "cannot stat audio: %v", err)
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, filepath.Base(file), fi.ModTime(), f)
	return nil, nil
}

// limitedWriter cuts an answer after `left` bytes (the connection is dropped) and/or paces it at `rate` bytes a
// second, for tests of interrupted and paused downloads.
type limitedWriter struct {
	http.ResponseWriter
	left, rate int64
	cut        bool
}

func (l *limitedWriter) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		chunk := b
		if l.rate > 0 && int64(len(chunk)) > l.rate/20 {
			chunk = chunk[:max(1, l.rate/20)]
		}
		if l.cut || l.left > 0 {
			l.cut = true
			if l.left <= 0 {
				if fl, ok := l.ResponseWriter.(http.Flusher); ok {
					fl.Flush()
				}
				panic(http.ErrAbortHandler)
			}
			if int64(len(chunk)) > l.left {
				chunk = chunk[:l.left]
			}
			l.left -= int64(len(chunk))
		}
		m, err := l.ResponseWriter.Write(chunk)
		n += m
		if err != nil {
			return n, err
		}
		b = b[len(chunk):]
		if l.rate > 0 {
			if fl, ok := l.ResponseWriter.(http.Flusher); ok {
				fl.Flush()
			}
			time.Sleep(time.Duration(int64(len(chunk)) * int64(time.Second) / l.rate))
		}
	}
	return n, nil
}

func (s *Server) isGone(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone[id]
}

// RemoveSong makes the server forget a song: getSong and stream answer "not found", albums, playlists and
// starred lists leave it out.
func (s *Server) RemoveSong(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone == nil {
		s.gone = map[string]bool{}
	}
	s.gone[id] = true
}

// SongFile is the file a song is served from (tests compare downloads with it).
func (s *Server) SongFile(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.fileFor[id]; f != "" {
		return f
	}
	if t := s.lib.songByID[id]; t != nil {
		return t.File
	}
	return ""
}

// ReplaceSongFile gives a song another file (its bytes plus extra at the end, so it plays the same but has
// another size and date), as when the file is replaced on the server.
func (s *Server) ReplaceSongFile(id string, extra []byte) error {
	t := s.lib.songByID[id]
	data, err := os.ReadFile(t.File)
	if err != nil {
		return err
	}
	path := t.File + ".replaced"
	if err := os.WriteFile(path, append(data, extra...), 0o644); err != nil {
		return err
	}
	later := time.Now().Add(time.Hour)
	os.Chtimes(path, later, later)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fileFor == nil {
		s.fileFor, s.sizeFor = map[string]string{}, map[string]int64{}
	}
	s.fileFor[id], s.sizeFor[id] = path, int64(len(data)+len(extra))
	return nil
}

var convertMu sync.Mutex

// converted is the file converted to format (mp3, opus or aac) at kbps, made once with ffmpeg and kept beside
// the original.
func (s *Server) converted(file, format, kbps string) (string, string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || os.Getenv("GOOBMOCK_NO_FFMPEG") != "" {
		return "", "", fmt.Errorf("no ffmpeg")
	}
	if n, err := strconv.Atoi(kbps); err != nil || n <= 0 {
		kbps = "192"
	}
	var args []string
	var ct string
	switch format {
	case "mp3":
		args, ct = []string{"-c:a", "libmp3lame", "-f", "mp3"}, "audio/mpeg"
	case "opus":
		args, ct = []string{"-c:a", "libopus", "-f", "ogg"}, "audio/ogg"
	case "aac":
		args, ct = []string{"-c:a", "aac", "-f", "adts"}, "audio/aac"
	default:
		return "", "", fmt.Errorf("unknown format")
	}
	out := file + "." + kbps + "." + format
	convertMu.Lock()
	defer convertMu.Unlock()
	if _, err := os.Stat(out); err == nil {
		return out, ct, nil
	}
	tmp := out + ".tmp"
	cmd := append([]string{"-nostdin", "-loglevel", "error", "-y", "-i", file, "-map_metadata", "-1", "-b:a", kbps + "k"}, args...)
	if b, err := exec.Command(ffmpeg, append(cmd, tmp)...).CombinedOutput(); err != nil {
		os.Remove(tmp)
		return "", "", fmt.Errorf("ffmpeg: %v: %s", err, b)
	}
	return out, ct, os.Rename(tmp, out)
}

// SetPlaylistGone makes getPlaylist answer "not found" for a playlist (or answer it again), as a server does
// for a moment while a library is rescanned or a playlist is re-imported.
func (s *Server) SetPlaylistGone(id string, gone bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hiddenPl == nil {
		s.hiddenPl = map[string]bool{}
	}
	s.hiddenPl[id] = gone
}

// SetStreamHook lets a test answer stream and download requests itself: when hook returns true the server adds
// nothing (nil: the server answers again).
func (s *Server) SetStreamHook(hook func(w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	s.streamHook = hook
	s.mu.Unlock()
}

// CutDownloads makes stream and download answers stop after n bytes (0: whole answers again).
func (s *Server) CutDownloads(n int64) {
	s.mu.Lock()
	s.cutAfter = n
	s.mu.Unlock()
}

// SetDownloadRate paces stream and download answers at bytes a second (0: as fast as possible).
func (s *Server) SetDownloadRate(bytesPerSecond int64) {
	s.mu.Lock()
	s.rate = bytesPerSecond
	s.mu.Unlock()
}

// LastStream is the query of the last stream or download request, without the login.
func (s *Server) LastStream() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastStream
}

// artAlbum maps a coverArt id (album, song, artist or playlist id) to the
// album whose artwork it shows.
func (s *Server) artAlbum(id string) *album {
	if al := s.lib.albumByID[id]; al != nil {
		return al
	}
	if t := s.lib.songByID[id]; t != nil {
		return t.Album
	}
	if ar := s.lib.artistByID[id]; ar != nil && len(ar.albums) > 0 {
		return ar.albums[0]
	}
	if p := s.lib.playlistByID[id]; p != nil && len(p.Entries) > 0 {
		return p.Entries[0].Album
	}
	return nil
}

func (s *Server) getCoverArt(w http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	al := s.artAlbum(id)
	if al == nil {
		return nil, fail(errNotFound, "Cover art not found")
	}
	size, e := intParam(r, "size", artSize)
	if e != nil {
		return nil, e
	}
	if size <= 0 {
		size = artSize
	}
	size = min(size, maxArtSize)
	w.Header().Set("Content-Type", "image/png")
	if size == artSize {
		path := artPath(s.artDir, al.ID)
		f, err := os.Open(path)
		if err != nil {
			return nil, fail(errGeneric, "cannot open artwork: %v", err)
		}
		defer f.Close()
		fi, _ := f.Stat()
		http.ServeContent(w, r, al.ID+".png", fi.ModTime(), f)
		return nil, nil
	}
	key := fmt.Sprintf("%s@%d", al.ID, size)
	s.mu.Lock()
	b, ok := s.artCache[key]
	s.mu.Unlock()
	if !ok {
		var err error
		if b, err = encodeArt(al.ID, size); err != nil {
			return nil, fail(errGeneric, "cannot draw artwork: %v", err)
		}
		s.mu.Lock()
		if len(s.artCache) > 256 {
			clear(s.artCache)
		}
		s.artCache[key] = b
		s.mu.Unlock()
	}
	http.ServeContent(w, r, key+".png", baseTime, bytes.NewReader(b))
	return nil, nil
}

func (s *Server) getLyricsBySongID(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	t := s.lib.songByID[id]
	if t == nil {
		return nil, fail(errNotFound, "Song not found")
	}
	enhanced := boolParam(r, "enhanced", false)
	list := []map[string]any{}
	if l := t.Lyrics; l != nil {
		list = append(list, structuredLyrics(t, l, enhanced))
	}
	return map[string]any{"lyricsList": map[string]any{"structuredLyrics": list}}, nil
}

func structuredLyrics(t *song, l *lyricsDef, enhanced bool) map[string]any {
	lines := make([]map[string]any, 0, len(l.Lines))
	for _, ln := range l.Lines {
		m := map[string]any{"value": ln.Text}
		if l.Synced {
			m["start"] = ln.Start
			if enhanced {
				m["end"] = ln.End
			}
		}
		lines = append(lines, m)
	}
	entry := map[string]any{
		"lang":          l.Lang,
		"synced":        l.Synced,
		"offset":        0,
		"displayArtist": t.Album.Artist.Name,
		"displayTitle":  t.Title,
		"line":          lines,
	}
	if enhanced && l.Synced {
		entry["kind"] = "main"
		if l.Cues {
			cueLines := make([]map[string]any, 0, len(l.Lines))
			for i, ln := range l.Lines {
				cues := make([]map[string]any, 0, len(ln.Words))
				for _, c := range ln.Words {
					cues = append(cues, map[string]any{
						"start": c.Start, "end": c.End, "value": c.Text,
						"byteStart": c.ByteStart, "byteEnd": c.ByteEnd,
					})
				}
				cueLines = append(cueLines, map[string]any{
					"index": i, "start": ln.Start, "end": ln.End, "value": ln.Text, "cue": cues,
				})
			}
			entry["cueLine"] = cueLines
		}
	}
	return entry
}

func (s *Server) getLyrics(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	artistName := strings.TrimSpace(r.Form.Get("artist"))
	title := strings.TrimSpace(r.Form.Get("title"))
	for _, t := range s.lib.songs {
		if t.Lyrics == nil || !strings.EqualFold(t.Title, title) {
			continue
		}
		if artistName != "" && !strings.EqualFold(t.Album.Artist.Name, artistName) {
			continue
		}
		texts := make([]string, len(t.Lyrics.Lines))
		for i, ln := range t.Lyrics.Lines {
			texts[i] = ln.Text
		}
		return map[string]any{"lyrics": map[string]any{
			"artist": t.Album.Artist.Name, "title": t.Title, "value": strings.Join(texts, "\n"),
		}}, nil
	}
	return map[string]any{"lyrics": map[string]any{}}, nil
}

func (s *Server) scrobble(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	ids := r.Form["id"]
	if len(ids) == 0 || ids[0] == "" {
		return nil, fail(errMissing, "Required parameter is missing: id")
	}
	for _, id := range ids {
		if s.lib.songByID[id] == nil {
			return nil, fail(errNotFound, "Song not found: %s", id)
		}
	}
	times := r.Form["time"]
	submission := boolParam(r, "submission", true)
	now := time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, id := range ids {
		at := now
		if i < len(times) {
			if n, err := strconv.ParseInt(times[i], 10, 64); err == nil {
				at = n
			}
		}
		s.scrobbles = append(s.scrobbles, Scrobble{ID: id, Submission: submission, Time: at})
		if submission {
			t := s.lib.songByID[id]
			when := time.UnixMilli(at)
			s.playCount[id]++
			s.lastPlayed[id] = when
			s.playCount[t.Album.ID]++
			s.lastPlayed[t.Album.ID] = when
		}
	}
	return map[string]any{}, nil
}

// songsFor looks up song ids; an unknown id is an error.
func (s *Server) songsFor(ids []string) ([]*song, *apiError) {
	out := make([]*song, 0, len(ids))
	for _, id := range ids {
		t := s.lib.songByID[id]
		if t == nil {
			return nil, fail(errNotFound, "Song not found")
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Server) createPlaylist(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	name, e := required(r, "name")
	if e != nil {
		return nil, e
	}
	entries, e := s.songsFor(r.Form["songId"])
	if e != nil {
		return nil, e
	}
	s.plMu.Lock()
	defer s.plMu.Unlock()
	p := &playlist{ID: fmt.Sprintf("pl-%d", len(s.lib.playlists)+1), Name: name, Created: time.Now(), Entries: entries}
	s.lib.playlists = append(s.lib.playlists, p)
	s.lib.playlistByID[p.ID] = p
	return map[string]any{"playlist": s.playlistJSON(p, true)}, nil
}

// updatePlaylist supports name, songIdToAdd and songIndexToRemove.
func (s *Server) updatePlaylist(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "playlistId")
	if e != nil {
		return nil, e
	}
	add, e := s.songsFor(r.Form["songIdToAdd"])
	if e != nil {
		return nil, e
	}
	s.plMu.Lock()
	defer s.plMu.Unlock()
	p := s.lib.playlistByID[id]
	if p == nil {
		return nil, fail(errNotFound, "Playlist not found")
	}
	if n := r.Form.Get("name"); n != "" {
		p.Name = n
	}
	var remove []int
	for _, v := range r.Form["songIndexToRemove"] {
		i, err := strconv.Atoi(v)
		if err != nil || i < 0 || i >= len(p.Entries) {
			return nil, fail(errGeneric, "bad songIndexToRemove")
		}
		remove = append(remove, i)
	}
	slices.Sort(remove)
	for k := len(remove) - 1; k >= 0; k-- {
		if k > 0 && remove[k] == remove[k-1] {
			continue
		}
		p.Entries = slices.Delete(p.Entries, remove[k], remove[k]+1)
	}
	p.Entries = append(p.Entries, add...)
	return map[string]any{}, nil
}

// getTopSongs: the artist's songs by play count, then album order.
func (s *Server) getTopSongs(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	name, e := required(r, "artist")
	if e != nil {
		return nil, e
	}
	count, e := intParam(r, "count", 50)
	if e != nil {
		return nil, e
	}
	var list []*song
	for _, ar := range s.lib.artists {
		if strings.EqualFold(ar.Name, name) {
			for _, al := range ar.albums {
				list = append(list, al.Songs...)
			}
		}
	}
	s.mu.Lock()
	plays := map[string]int{}
	for _, t := range list {
		plays[t.ID] = s.playCount[t.ID]
	}
	s.mu.Unlock()
	slices.SortStableFunc(list, func(a, b *song) int { return plays[b.ID] - plays[a.ID] })
	out := []map[string]any{}
	for _, t := range list[:min(count, len(list))] {
		out = append(out, s.songJSON(t))
	}
	return map[string]any{"topSongs": map[string]any{"song": out}}, nil
}

// getArtistInfo2: every other artist counts as similar (up to count), plus a short biography.
func (s *Server) getArtistInfo2(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	id, e := required(r, "id")
	if e != nil {
		return nil, e
	}
	count, e := intParam(r, "count", 20)
	if e != nil {
		return nil, e
	}
	if s.lib.artistByID[id] == nil {
		return nil, fail(errNotFound, "Artist not found")
	}
	sim := []map[string]any{}
	for _, a := range s.lib.artists {
		if a.ID != id && len(sim) < count {
			sim = append(sim, s.artistJSON(a, false))
		}
	}
	return map[string]any{"artistInfo2": map[string]any{"biography": "A made-up artist of the mock library.", "similarArtist": sim}}, nil
}

// getRandomSongs: size songs in random order.
func (s *Server) getRandomSongs(_ http.ResponseWriter, r *http.Request) (map[string]any, *apiError) {
	size, e := intParam(r, "size", 10)
	if e != nil {
		return nil, e
	}
	size = min(size, 500, len(s.lib.songs))
	out := []map[string]any{}
	for _, i := range rand.Perm(len(s.lib.songs))[:size] {
		out = append(out, s.songJSON(s.lib.songs[i]))
	}
	return map[string]any{"randomSongs": map[string]any{"song": out}}, nil
}

// SetPlaylistOwner makes the playlist belong to another user (tests of what is shown to whom).
func (s *Server) SetPlaylistOwner(id, owner string) {
	s.plMu.Lock()
	defer s.plMu.Unlock()
	if p := s.lib.playlistByID[id]; p != nil {
		p.Owner = owner
	}
}
