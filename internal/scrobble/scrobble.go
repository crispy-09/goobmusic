// Package scrobble reports plays to ListenBrainz and Last.fm directly, without the music server passing them on.
// The core decides when a play counts (internal/core/state.go, the same rule as the report to the server) and
// tells the Manager; the Manager sends "now playing" to each connected service that is switched on and keeps
// finished listens in a queue on disk per service until the service has them.
//
// Secrets (the ListenBrainz token, Last.fm's API secret and session key) are kept in the Store (the system
// keychain), never in the settings, the queues or the logs, and never handed back to the window.
package scrobble

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"goobmusic/internal/subsonic"
)

// ClientName and ClientVersion name the app to the services (ListenBrainz's submission_client, the User-Agent).
const (
	ClientName    = "GoobMusic"
	ClientVersion = "0.1"
	userAgent     = ClientName + "/" + ClientVersion
)

// Track is what is sent about a song.
type Track struct {
	Artist      string  `json:"artist"`
	Title       string  `json:"title"`
	Album       string  `json:"album,omitempty"`
	AlbumArtist string  `json:"albumArtist,omitempty"`
	Duration    float64 `json:"duration,omitempty"` // seconds; 0 unknown
	TrackNumber int     `json:"track,omitempty"`
}

// Listen is one counted play: the track and when it began (Unix seconds).
type Listen struct {
	Track
	At  int64  `json:"at"`
	Seq uint64 `json:"-"` // its place in its queue (Queue)
}

// TrackOf is what the services are told about a song from the server.
func TrackOf(s subsonic.Song) Track {
	return Track{Artist: s.Artist, Title: s.Title, Album: s.Album, AlbumArtist: s.AlbumArtist, Duration: s.Duration,
		TrackNumber: s.Track}
}

// Service is one scrobbling service with a login.
type Service interface {
	// NowPlaying says what has just started. It is never retried.
	NowPlaying(ctx context.Context, t Track) error
	// Submit sends finished listens, at most MaxBatch at a time, oldest first.
	Submit(ctx context.Context, ls []Listen) error
	MaxBatch() int
}

// Kind says what to do after a failed call.
type Kind int

const (
	// Retry: the service couldn't take it now (no answer, a 5xx, a rate limit, Last.fm's 11, 16, 29); keep it.
	Retry Kind = iota
	// Rejected: the service refused these listens for good; they are dropped.
	Rejected
	// Unauthorized: the token or session is no longer accepted; the user has to connect again.
	Unauthorized
)

// Error is a failed call. Its text never holds a token, a key or an address.
type Error struct {
	Kind  Kind
	After time.Duration // Retry: how long the service asked to wait (0: the Manager's own backoff)
	Msg   string
}

func (e *Error) Error() string { return e.Msg }

// errorOf turns any error into an *Error: anything that isn't one already (the network) is worth retrying.
func errorOf(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Kind: Retry, Msg: "no answer"}
}

// httpClient: timeouts, the system's certificate checks, and no redirects (an API that redirects is not followed:
// the token must only reach the address the user gave).
func httpClient() *http.Client {
	return &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// statusError classifies a non-2xx HTTP answer that carried no service error of its own.
func statusError(code int, after time.Duration) *Error {
	switch {
	case code == http.StatusTooManyRequests:
		return &Error{Kind: Retry, After: after, Msg: "rate limited"}
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return &Error{Kind: Unauthorized, Msg: fmt.Sprintf("not accepted (HTTP %d)", code)}
	case code >= 500 || code == http.StatusRequestTimeout:
		return &Error{Kind: Retry, Msg: fmt.Sprintf("HTTP %d", code)}
	default:
		return &Error{Kind: Rejected, Msg: fmt.Sprintf("refused (HTTP %d)", code)}
	}
}
