//go:build goobdev

package core

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/subsonic"
)

// ctlServer wraps the mock: it can be "down" (every request's connection is dropped, streams in progress are cut),
// stream slowly, and answer searches for one title late.
type ctlServer struct {
	down      atomic.Bool
	throttle  atomic.Bool
	slowTitle atomic.Value // string
	slowFor   time.Duration
	srv       *httptest.Server
}

func newCtl(t *testing.T) *ctlServer {
	c := &ctlServer{slowFor: 2 * time.Second}
	c.slowTitle.Store("")
	inner := mock.Handler()
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.down.Load() {
			panic(http.ErrAbortHandler) // the connection drops: no answer at all
		}
		if q := r.URL.Query().Get("query"); q != "" && q == c.slowTitle.Load().(string) {
			time.Sleep(c.slowFor)
		}
		if c.throttle.Load() && strings.Contains(r.URL.Path, "stream") {
			inner.ServeHTTP(&slowWriter{ResponseWriter: w, ctl: c}, r)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

// slowWriter sends a stream at about 200 KB/s and cuts it when the server goes down.
type slowWriter struct {
	http.ResponseWriter
	ctl *ctlServer
}

func (s *slowWriter) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		if s.ctl.down.Load() {
			panic(http.ErrAbortHandler)
		}
		k := min(len(b), 8<<10)
		m, err := s.ResponseWriter.Write(b[:k])
		n += m
		if err != nil {
			return n, err
		}
		if f, ok := s.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
		b = b[k:]
		time.Sleep(40 * time.Millisecond)
	}
	return n, nil
}

// A1: with gapless off, each song is loaded when the one before ends; the queue's end goes back to its start.
func TestGaplessOff(t *testing.T) {
	f := setupWith(t, mockURL, false)
	songs := album(t, f.c, "al-4")[:3] // 2-second songs
	f.c.PlaySongs(songs, 0)
	time.Sleep(4600 * time.Millisecond)
	st := f.req(t, map[string]any{"type": "getState"})
	if trackID(st) != songs[2].ID || st["playback"] != "playing" {
		t.Fatalf("after 4.6 s: %s %v, want %s playing", trackID(st), st["playback"], songs[2].ID)
	}
	waitState(t, f, 4*time.Second, func(s map[string]any) bool {
		return trackID(s) == songs[0].ID && s["playback"] == "paused"
	})
	// turned off while playing gaplessly
	g := setup(t)
	g.c.PlaySongs(songs, 0)
	time.Sleep(500 * time.Millisecond)
	g.c.SetGapless(false)
	time.Sleep(2500 * time.Millisecond)
	st = g.req(t, map[string]any{"type": "getState"})
	if trackID(st) != songs[1].ID || st["playback"] != "playing" {
		t.Errorf("gapless turned off mid-song: %s %v, want %s playing", trackID(st), st["playback"], songs[1].ID)
	}
}

// A2: songs that can't be played: a few are tried, then playback stops on the first, paused, with a problem; no
// lapping of the queue. When the server is back, Play plays.
func TestUnplayableStops(t *testing.T) {
	ctl := newCtl(t)
	f := setupWith(t, ctl.srv.URL, true)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state", "queue"}})
	songs := album(t, f.c, "al-1")
	ctl.down.Store(true)
	f.c.PlaySongs(songs, 1)
	changes, tracks := 0, map[string]bool{}
	end := time.After(5 * time.Second)
loop:
	for {
		select {
		case m := <-f.src.Events():
			changes++
			if m["type"] == "state" {
				tracks[trackID(m)] = true
			}
		case <-end:
			break loop
		}
	}
	np := f.c.NowPlaying()
	t.Logf("server down for 5 s: %d events, %d different tracks, landed on %s %s, problem %q", changes, len(tracks), np.Song.ID, np.Playback, np.Problem)
	if changes > 40 || np.Song.ID != songs[1].ID || np.Playback != ms.Paused || np.Problem == "" {
		t.Fatalf("not a calm stop")
	}
	ctl.down.Store(false)
	f.c.Play()
	waitState(t, f, 5*time.Second, func(s map[string]any) bool { return trackID(s) == songs[1].ID && s["playback"] == "playing" })
	if f.c.NowPlaying().Problem != "" {
		t.Error("the problem stayed after playing again")
	}
}

// A2: the connection lost in the middle of a song: a calm stop, position kept, Play resumes there.
func TestNetworkLossMidStream(t *testing.T) {
	ctl := newCtl(t)
	ctl.throttle.Store(true)
	f := setupWith(t, ctl.srv.URL, true)
	songs := album(t, f.c, "al-1") // ~26 s songs
	f.c.PlaySongs(songs, 0)
	waitState(t, f, 5*time.Second, func(s map[string]any) bool { return s["playback"] == "playing" })
	time.Sleep(2 * time.Second)
	cutAt := consumerPosition(f.req(t, map[string]any{"type": "getState"}))
	ctl.down.Store(true)
	var np NowPlaying
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		np = f.c.NowPlaying()
		if np.Problem != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("cut at %.2f s; stopped on %s %s at %.2f s, problem %q", cutAt, np.Song.ID, np.Playback, np.Position, np.Problem)
	if np.Problem == "" || np.Song.ID != songs[0].ID || np.Playback != ms.Paused || np.Position < cutAt-0.5 {
		t.Fatalf("not a calm stop with the position kept")
	}
	kept := np.Position
	ctl.down.Store(false)
	f.c.Play()
	st := waitState(t, f, 10*time.Second, func(s map[string]any) bool { return s["playback"] == "playing" && trackID(s) == songs[0].ID })
	if p := consumerPosition(st); math.Abs(p-kept) > 1.5 {
		t.Errorf("resumed at %.2f, kept %.2f", p, kept)
	}
}

// A3: late finds go to the right place, and never into a queue that replaced the hand-over's.
func TestLateFinds(t *testing.T) {
	ctl := newCtl(t)
	f := setupWith(t, ctl.srv.URL, true)
	ctl.slowTitle.Store("Calibrated Morning")
	items := []any{
		map[string]any{"title": "Bracket Weather", "artist": "The Fixtures"},
		map[string]any{"title": "Calibrated Morning", "artist": "The Fixtures"},
		map[string]any{"title": "Placeholder Garden", "artist": "The Fixtures"},
	}
	r := f.req(t, map[string]any{"type": "playItems", "start": 2, "paused": true, "items": items})
	if r["pending"].(float64) < 1 {
		t.Fatalf("reply: %v", r)
	}
	time.Sleep(ctl.slowFor + 500*time.Millisecond)
	ids := func() (out []string) {
		for _, it := range f.c.Queue().Items {
			out = append(out, it.Song.ID)
		}
		return
	}
	if got := strings.Join(ids(), ","); got != "tr-0001,tr-0002,tr-0003" || f.c.Queue().Index != 2 {
		t.Errorf("late find placed wrongly: %s (current %d)", got, f.c.Queue().Index)
	}
	// replaced before the late find arrives: it must not appear
	r = f.req(t, map[string]any{"type": "playItems", "start": 0, "paused": true, "items": items})
	if r["pending"].(float64) < 1 {
		t.Fatalf("reply: %v", r)
	}
	f.c.PlaySongs(album(t, f.c, "al-3"), 0)
	time.Sleep(ctl.slowFor + 500*time.Millisecond)
	for _, id := range ids() {
		if id == "tr-0002" {
			t.Errorf("a late find went into the queue that replaced the hand-over's: %v", ids())
		}
	}
}

// B1/B2: how far behind the old player the new one starts. The request says the old player is at 10 s, playing;
// the server answers searches slowly (300 ms), as a real one might.
func TestHandOverLag(t *testing.T) {
	ctl := newCtl(t)
	ctl.slowFor = 300 * time.Millisecond
	ctl.slowTitle.Store("Calibrated Morning")
	f := setupWith(t, ctl.srv.URL, true)
	for i := 0; i < 3; i++ {
		sent := time.Now()
		r := f.req(t, map[string]any{"type": "playItems", "start": 0, "position": 10.0,
			"items": []any{map[string]any{"title": "Calibrated Morning", "artist": "The Fixtures"}}})
		replied := time.Since(sent)
		if r["type"] != "ok" {
			t.Fatalf("%v", r)
		}
		st := f.req(t, map[string]any{"type": "getState"})
		old := 10 + time.Since(sent).Seconds()
		lag := old - consumerPosition(st)
		t.Logf("reply after %v; new player %+.0f ms behind the old one (%s)", replied.Round(time.Millisecond), lag*1000, st["playback"])
		if math.Abs(lag) > 0.25 {
			t.Errorf("hand-over lag %.3f s", lag)
		}
	}
}

// A9: an unknown duration is null, not 0.
func TestUnknownDuration(t *testing.T) {
	tr := Track(subsonic.Song{ID: "x", Title: "t"}, 0)
	data, _ := json.Marshal(tr)
	if tr.Duration != nil || !strings.Contains(string(data), `"duration":null`) {
		t.Errorf("unknown duration: %s", data)
	}
	if tr := Track(subsonic.Song{ID: "x", Title: "t", Duration: 12}, 0); tr.Duration == nil || *tr.Duration != 12 {
		t.Error("known duration lost")
	}
}

// A10: repeat one: every play reports "now playing".
func TestRepeatOneScrobbles(t *testing.T) {
	f := setup(t)
	song := album(t, f.c, "al-4")[0] // 2 s
	before := len(mock.Scrobbles())
	f.c.PlaySongs([]subsonic.Song{song}, 0)
	f.c.SetRepeat("one")
	time.Sleep(5500 * time.Millisecond)
	n := 0
	for _, s := range mock.Scrobbles()[before:] {
		if s.ID == song.ID && !s.Submission {
			n++
		}
	}
	if n < 2 {
		t.Errorf("repeat one: %d now-playing reports in 5.5 s of a 2 s song", n)
	}
}

// A6: a failed extensions request isn't kept: once the server answers, synced lyrics come.
func TestExtensionsRetry(t *testing.T) {
	ctl := newCtl(t)
	auth, _ := subsonic.NewAuth(ctl.srv.URL, mocksubsonic.User, mocksubsonic.Password)
	cl := subsonic.New(auth)
	ctl.down.Store(true)
	if len(cl.Extensions(context.Background())) != 0 {
		t.Fatal("extensions while down")
	}
	ctl.down.Store(false)
	if _, ok := cl.Extensions(context.Background())["songLyrics"]; !ok {
		t.Error("the failure was kept: no songLyrics after the server came back")
	}
}

// keep io imported for the slow writer's interface checks
var _ io.Writer = (*slowWriter)(nil)

// A hand-over looks up only its start item before it starts; the rest are looked up after the song opened, in
// order, and an item that isn't found is skipped without losing the ones after it.
func TestHandOverStartsFirst(t *testing.T) {
	type query struct {
		q  string
		at time.Time
	}
	var mu sync.Mutex
	var queries []query
	inner := mock.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("query"); q != "" {
			mu.Lock()
			queries = append(queries, query{q, time.Now()})
			mu.Unlock()
			if q == "Calibrated Morning" {
				time.Sleep(300 * time.Millisecond)
			}
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	f := setupWith(t, srv.URL, true)
	items := []any{
		map[string]any{"title": "Calibrated Morning", "artist": "The Fixtures"},
		map[string]any{"title": "Bracket Weather", "artist": "The Fixtures"},
		map[string]any{"title": "Nothing Like This", "artist": "Nobody"},
		map[string]any{"title": "Placeholder Garden", "artist": "The Fixtures"},
	}
	sent := time.Now()
	r := f.req(t, map[string]any{"type": "playItems", "start": 0, "paused": true, "items": items})
	replied := time.Now()
	if r["type"] != "ok" || r["found"] != 1.0 || r["pending"] != 3.0 {
		t.Fatalf("reply: %v", r)
	}
	mu.Lock()
	for _, q := range queries {
		if (q.q == "Bracket Weather" || q.q == "Nothing Like This" || q.q == "Placeholder Garden") && q.at.Before(replied) {
			t.Errorf("another item was looked up %v after the request, before the reply (%v)", q.at.Sub(sent), replied.Sub(sent))
		}
	}
	mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for len(f.c.Queue().Items) < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	var ids []string
	for _, it := range f.c.Queue().Items {
		ids = append(ids, it.Song.ID)
	}
	if got := strings.Join(ids, ","); got != "tr-0002,tr-0001,tr-0003" {
		t.Errorf("queue after the late finds: %s", got)
	}
}

// A newer hand-over (from another consumer) that arrives while an older one still looks its song up wins: the older one doesn't replace
// the queue after it.
func TestNewerHandOverWins(t *testing.T) {
	ctl := newCtl(t)
	ctl.slowFor = 800 * time.Millisecond
	ctl.slowTitle.Store("Calibrated Morning")
	f := setupWith(t, ctl.srv.URL, true)
	slow := make(chan map[string]any, 1)
	go func() {
		slow <- f.req(t, map[string]any{"type": "playItems", "start": 0, "paused": true,
			"items": []any{map[string]any{"title": "Calibrated Morning", "artist": "The Fixtures"}}})
	}()
	time.Sleep(200 * time.Millisecond)
	// from another consumer (each connection's commands run in turn, so not through the same one)
	if _, err := f.c.PlayItems(context.Background(), ms.PlayItems{Paused: true,
		Items: []ms.PlayItem{{Title: "Bracket Weather", Artist: "The Fixtures"}}}); err != nil {
		t.Fatalf("newer: %v", err)
	}
	if r := <-slow; r["code"] != "busy" {
		t.Errorf("older: %v", r)
	}
	if q := f.c.Queue(); len(q.Items) != 1 || q.Items[0].Song.ID != "tr-0001" {
		t.Errorf("queue: %+v", q.Items)
	}
}
