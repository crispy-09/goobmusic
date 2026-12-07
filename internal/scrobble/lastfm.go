package scrobble

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Last.fm's API 2.0 (https://www.last.fm/api). Every call here is a signed POST, so neither the key nor the
// session ever appears in a URL.
const (
	LastfmRoot     = "https://ws.audioscrobbler.com/2.0/"
	LastfmAuthPage = "https://www.last.fm/api/auth/"
)

// ErrNotApproved: the user hasn't approved the app on Last.fm's page yet (error 14).
var ErrNotApproved = errors.New("not approved yet")

// Lastfm is Last.fm with the user's own API account (key and shared secret) and, once connected, a session.
type Lastfm struct {
	root    string
	key     string
	secret  string
	session string
	http    *http.Client
}

// NewLastfm is a client for the API at root (LastfmRoot; tests give a local fake).
func NewLastfm(root, key, secret, session string) *Lastfm {
	return &Lastfm{root: root, key: key, secret: secret, session: session, http: httpClient()}
}

func (f *Lastfm) MaxBatch() int { return 50 }

// sign is Last.fm's api_sig: every parameter but format and callback, sorted by name, written as name then
// value, the shared secret after them, md5 in hex.
func sign(params url.Values, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "format" && k != "callback" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params.Get(k))
	}
	b.WriteString(secret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// lastfmError classifies Last.fm's error codes: 11 (service offline), 16 (temporary error) and 29 (rate limit)
// are tried again; 9 (invalid session), and a key or signature Last.fm no longer takes (4, 10, 13, 26), need the
// user to connect again; anything else is a refusal of what was sent.
func lastfmError(code int, msg string) *Error {
	switch code {
	case 11, 16:
		return &Error{Kind: Retry, Msg: "Last.fm error " + strconv.Itoa(code)}
	case 29:
		return &Error{Kind: Retry, After: 5 * time.Minute, Msg: "Last.fm error 29 (rate limit)"}
	case 9, 4, 10, 13, 26:
		return &Error{Kind: Unauthorized, Msg: "Last.fm error " + strconv.Itoa(code)}
	case 14:
		return &Error{Kind: Unauthorized, Msg: ErrNotApproved.Error()}
	}
	return &Error{Kind: Rejected, Msg: "Last.fm error " + strconv.Itoa(code)}
}

// call makes one signed call and decodes the answer into out.
func (f *Lastfm) call(ctx context.Context, method string, params url.Values, out any) error {
	if params == nil {
		params = url.Values{}
	}
	params.Set("method", method)
	params.Set("api_key", f.key)
	params.Set("api_sig", sign(params, f.secret))
	params.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.root, strings.NewReader(params.Encode()))
	if err != nil {
		return &Error{Kind: Rejected, Msg: "bad request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	resp, err := f.http.Do(req)
	if err != nil {
		return &Error{Kind: Retry, Msg: "no answer"}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	var e struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != 0 {
		return lastfmError(e.Error, e.Message)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		after := time.Duration(0)
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
			after = time.Duration(s) * time.Second
		}
		return statusError(resp.StatusCode, after)
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return &Error{Kind: Retry, Msg: "an answer that isn't Last.fm's"}
	}
	return nil
}

// GetToken starts the web sign-in (auth.getToken).
func (f *Lastfm) GetToken(ctx context.Context) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	if err := f.call(ctx, "auth.getToken", nil, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", &Error{Kind: Retry, Msg: "no token in the answer"}
	}
	return out.Token, nil
}

// AuthURL is the page where the user approves the app for token.
func (f *Lastfm) AuthURL(token string) string {
	return LastfmAuthPage + "?" + url.Values{"api_key": {f.key}, "token": {token}}.Encode()
}

// GetSession finishes the web sign-in (auth.getSession): the account's name and the session key, which does
// not expire. ErrNotApproved until the user has approved the app.
func (f *Lastfm) GetSession(ctx context.Context, token string) (name, key string, err error) {
	var out struct {
		Session struct {
			Name string `json:"name"`
			Key  string `json:"key"`
		} `json:"session"`
	}
	if err := f.call(ctx, "auth.getSession", url.Values{"token": {token}}, &out); err != nil {
		if errorOf(err).Msg == ErrNotApproved.Error() {
			return "", "", ErrNotApproved
		}
		return "", "", err
	}
	if out.Session.Key == "" {
		return "", "", &Error{Kind: Retry, Msg: "no session in the answer"}
	}
	return out.Session.Name, out.Session.Key, nil
}

// trackParams writes a track's fields, each name followed by suffix ("" or "[i]").
func trackParams(p url.Values, t Track, suffix string) {
	p.Set("artist"+suffix, t.Artist)
	p.Set("track"+suffix, t.Title)
	if t.Album != "" {
		p.Set("album"+suffix, t.Album)
	}
	if t.AlbumArtist != "" && t.AlbumArtist != t.Artist {
		p.Set("albumArtist"+suffix, t.AlbumArtist)
	}
	if t.Duration > 0 {
		p.Set("duration"+suffix, strconv.Itoa(int(t.Duration+0.5)))
	}
	if t.TrackNumber > 0 {
		p.Set("trackNumber"+suffix, strconv.Itoa(t.TrackNumber))
	}
}

// nowPlayingParams and scrobbleParams build the parameters of track.updateNowPlaying and track.scrobble
// (without method, key, session and signature).
func nowPlayingParams(t Track) url.Values {
	p := url.Values{}
	trackParams(p, t, "")
	return p
}

func scrobbleParams(ls []Listen) url.Values {
	p := url.Values{}
	for i, l := range ls {
		s := "[" + strconv.Itoa(i) + "]"
		trackParams(p, l.Track, s)
		p.Set("timestamp"+s, strconv.FormatInt(l.At, 10))
		p.Set("chosenByUser"+s, "1")
	}
	return p
}

func (f *Lastfm) NowPlaying(ctx context.Context, t Track) error {
	p := nowPlayingParams(t)
	p.Set("sk", f.session)
	return f.call(ctx, "track.updateNowPlaying", p, nil)
}

// Submit sends up to 50 listens in one track.scrobble. Listens Last.fm accepts but ignores (too old, a
// filtered artist) are done with as well: sending them again wouldn't change that.
func (f *Lastfm) Submit(ctx context.Context, ls []Listen) error {
	p := scrobbleParams(ls)
	p.Set("sk", f.session)
	return f.call(ctx, "track.scrobble", p, nil)
}
