package scrobble

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ListenBrainzRoot is the API's address; a self-hosted ListenBrainz-compatible server can be given instead.
const ListenBrainzRoot = "https://api.listenbrainz.org"

// ListenBrainz is the ListenBrainz API with a user token (https://listenbrainz.readthedocs.io, "API").
type ListenBrainz struct {
	root  string
	token string
	http  *http.Client

	mu        sync.Mutex
	waitUntil time.Time // the rate limit is used up until then
}

// CheckRoot checks an API address typed by the user: "" is ListenBrainz itself; otherwise https (http only to
// this computer), with no login, query or fragment. It returns the address without a trailing slash.
func CheckRoot(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ListenBrainzRoot, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Enter an address such as https://api.listenbrainz.org.")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopback(u.Hostname()) {
			return "", errors.New("The address must start with https://.")
		}
	default:
		return "", errors.New("The address must start with https://.")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// NewListenBrainz is a client for the API at root (already checked with CheckRoot).
func NewListenBrainz(root, token string) *ListenBrainz {
	return &ListenBrainz{root: root, token: token, http: httpClient()}
}

func (l *ListenBrainz) MaxBatch() int { return 100 }

// Validate checks the token and returns the account's name.
func (l *ListenBrainz) Validate(ctx context.Context) (string, error) {
	var out struct {
		Valid bool   `json:"valid"`
		User  string `json:"user_name"`
	}
	if err := l.do(ctx, http.MethodGet, "/1/validate-token", nil, &out); err != nil {
		return "", err
	}
	if !out.Valid {
		return "", &Error{Kind: Unauthorized, Msg: "token not valid"}
	}
	return out.User, nil
}

type lbMeta struct {
	Artist  string         `json:"artist_name"`
	Track   string         `json:"track_name"`
	Release string         `json:"release_name,omitempty"`
	Info    map[string]any `json:"additional_info"`
}

type lbListen struct {
	ListenedAt int64  `json:"listened_at,omitempty"`
	Meta       lbMeta `json:"track_metadata"`
}

type lbSubmission struct {
	Type    string     `json:"listen_type"`
	Payload []lbListen `json:"payload"`
}

func lbMetaOf(t Track) lbMeta {
	info := map[string]any{
		"submission_client":         ClientName,
		"submission_client_version": ClientVersion,
		"media_player":              ClientName,
	}
	if t.Duration > 0 {
		info["duration_ms"] = int64(t.Duration * 1000)
	}
	if t.TrackNumber > 0 {
		info["tracknumber"] = t.TrackNumber
	}
	if t.AlbumArtist != "" {
		info["release_artist_name"] = t.AlbumArtist
	}
	return lbMeta{Artist: t.Artist, Track: t.Title, Release: t.Album, Info: info}
}

// lbPayload builds a submission: "playing_now" (one track, no time), "single" (one listen) or "import" (more).
func lbPayload(kind string, ls []Listen) lbSubmission {
	s := lbSubmission{Type: kind, Payload: make([]lbListen, len(ls))}
	for i, l := range ls {
		s.Payload[i] = lbListen{Meta: lbMetaOf(l.Track)}
		if kind != "playing_now" {
			s.Payload[i].ListenedAt = l.At
		}
	}
	return s
}

func (l *ListenBrainz) NowPlaying(ctx context.Context, t Track) error {
	return l.do(ctx, http.MethodPost, "/1/submit-listens", lbPayload("playing_now", []Listen{{Track: t}}), nil)
}

func (l *ListenBrainz) Submit(ctx context.Context, ls []Listen) error {
	kind := "import"
	if len(ls) == 1 {
		kind = "single"
	}
	return l.do(ctx, http.MethodPost, "/1/submit-listens", lbPayload(kind, ls), nil)
}

// do makes one call. ListenBrainz says in every answer how many calls are left in the current window
// (X-RateLimit-Remaining) and when it starts again (X-RateLimit-Reset-In, seconds); once none are left, calls
// wait until then without going out.
func (l *ListenBrainz) do(ctx context.Context, method, path string, body any, out any) error {
	l.mu.Lock()
	wait := time.Until(l.waitUntil)
	l.mu.Unlock()
	if wait > 0 {
		return &Error{Kind: Retry, After: wait, Msg: "rate limited"}
	}
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return &Error{Kind: Rejected, Msg: "couldn't encode"}
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.root+path, rd)
	if err != nil {
		return &Error{Kind: Rejected, Msg: "bad request"}
	}
	req.Header.Set("Authorization", "Token "+l.token)
	req.Header.Set("User-Agent", userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := l.http.Do(req)
	if err != nil {
		return &Error{Kind: Retry, Msg: "no answer"}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	resetIn := time.Duration(0)
	if s, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Reset-In")); err == nil && s >= 0 {
		resetIn = time.Duration(s)*time.Second + time.Second
	} else if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
		resetIn = time.Duration(s) * time.Second
	}
	if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.StatusCode == http.StatusTooManyRequests {
		if resetIn == 0 {
			resetIn = time.Minute
		}
		l.mu.Lock()
		l.waitUntil = time.Now().Add(resetIn)
		l.mu.Unlock()
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return statusError(resp.StatusCode, resetIn)
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return &Error{Kind: Retry, Msg: "an answer that isn't ListenBrainz's"}
	}
	return nil
}
