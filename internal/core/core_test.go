//go:build goobdev

package core

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/subsonic"
)

var mock *mocksubsonic.Server
var mockURL string
var mockDir string // the mock's generated files (another mock server can reuse them)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "goobmusic-core")
	var err error
	mockDir = dir
	mock, err = mocksubsonic.New(dir)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	srv := httptest.NewServer(mock.Handler())
	mockURL = srv.URL
	code := m.Run()
	srv.Close()
	os.RemoveAll(dir)
	os.Exit(code)
}

type memKeychain struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (k *memKeychain) Set(a string, d []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[a] = d
	return nil
}
func (k *memKeychain) Get(a string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d, ok := k.m[a]
	if !ok {
		return nil, fmt.Errorf("none")
	}
	return d, nil
}
func (k *memKeychain) Delete(a string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, a)
	return nil
}

// fixture: a core signed in to the mock, serving as a source in a temporary folder, and a consumer.
type fixture struct {
	c   *Core
	src *ms.Client
	kc  *memKeychain
}

func setup(t *testing.T) *fixture { return setupWith(t, mockURL, true) }

// setupWith: a core on the server at url, gapless or not.
func setupWith(t *testing.T, url string, gapless bool) *fixture {
	t.Helper()
	mockURL := url
	kc := &memKeychain{m: map[string][]byte{}}
	c, err := New(Options{AudioOutput: "null", Volume: 0, Gapless: gapless, Scrobble: true, Keychain: kc, Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	ctx := context.Background()
	if err := c.SignIn(ctx, mockURL, mocksubsonic.User, "wrong"); err == nil {
		t.Fatal("a wrong password was accepted")
	}
	if err := c.SignIn(ctx, mockURL, mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(kc.m[loginAccount]), mocksubsonic.Password) {
		t.Fatal("the password itself was stored")
	}
	dir, _ := os.MkdirTemp("/tmp", "gm")
	os.Chmod(dir, 0o700)
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := c.StartSource(SourceOptions{Folder: dir, Checker: ms.SameUserOnly()}); err != nil {
		t.Fatal(err)
	}
	cl, w, err := ms.Dial(ctx, dir, SourceID, ms.SameUserOnly(), nil, ms.ConsumerInfo{ID: "dev.goob.bar", Name: "GoobBar"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	if len(w.Capabilities) != len(Capabilities) {
		t.Errorf("capabilities: %v", w.Capabilities)
	}
	return &fixture{c: c, src: cl, kc: kc}
}

func (f *fixture) req(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := f.src.Request(ctx, m)
	if err != nil {
		t.Fatalf("%v: %v", m["type"], err)
	}
	return r
}

// consumerPosition computes the position as a consumer does.
func consumerPosition(st map[string]any) float64 {
	p := st["position"].(float64)
	if st["playback"] == "playing" {
		p += float64(time.Now().UnixMilli()-int64(st["positionAt"].(float64))) / 1000 * st["rate"].(float64)
	}
	return p
}

func waitState(t *testing.T, f *fixture, d time.Duration, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(d)
	var last map[string]any
	for time.Now().Before(deadline) {
		last = f.req(t, map[string]any{"type": "getState"})
		if ok(last) {
			return last
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("state never matched; last %v", last)
	return nil
}

func trackID(st map[string]any) string {
	if tr, ok := st["track"].(map[string]any); ok {
		return tr["id"].(string)
	}
	return ""
}

func album(t *testing.T, c *Core, id string) []subsonic.Song {
	t.Helper()
	_, songs, err := c.Client().Album(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return songs
}

func TestTransportFromConsumer(t *testing.T) {
	f := setup(t)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state", "queue", "lyrics"}})
	if err := f.c.PlaySongs(album(t, f.c, "al-1"), 0); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, f, 5*time.Second, func(s map[string]any) bool { return s["playback"] == "playing" && trackID(s) == "tr-0001" })
	tr := st["track"].(map[string]any)
	if tr["title"] == "" || tr["album"] != "Sample Data" || tr["external"].(map[string]any)["isrc"] != "XX0000000001" {
		t.Errorf("track: %v", tr)
	}
	// pause / play
	f.req(t, map[string]any{"type": "pause"})
	waitState(t, f, 3*time.Second, func(s map[string]any) bool { return s["playback"] == "paused" })
	f.req(t, map[string]any{"type": "togglePlay"})
	waitState(t, f, 3*time.Second, func(s map[string]any) bool { return s["playback"] == "playing" })
	// seek: exact
	f.req(t, map[string]any{"type": "seek", "position": 10.0})
	time.Sleep(500 * time.Millisecond)
	st = f.req(t, map[string]any{"type": "getState"})
	if p := consumerPosition(st); p < 10.3 || p > 10.8 {
		t.Errorf("0.5 s after seeking to 10: %.3f", p)
	}
	// previous after 3 s restarts the song
	f.req(t, map[string]any{"type": "previous"})
	time.Sleep(300 * time.Millisecond)
	st = f.req(t, map[string]any{"type": "getState"})
	if trackID(st) != "tr-0001" || consumerPosition(st) > 1 {
		t.Errorf("previous restarts: %s at %.2f", trackID(st), consumerPosition(st))
	}
	f.req(t, map[string]any{"type": "next"})
	waitState(t, f, 3*time.Second, func(s map[string]any) bool { return trackID(s) == "tr-0002" && s["playback"] == "playing" })
	f.req(t, map[string]any{"type": "previous"})
	waitState(t, f, 3*time.Second, func(s map[string]any) bool { return trackID(s) == "tr-0001" })
	// volume, rate, shuffle, repeat show in the state
	f.req(t, map[string]any{"type": "setVolume", "volume": 0.0})
	f.req(t, map[string]any{"type": "setRepeat", "mode": "one"})
	f.req(t, map[string]any{"type": "setRate", "rate": 1.25})
	st = waitState(t, f, 3*time.Second, func(s map[string]any) bool { return s["repeat"] == "one" && s["rate"] == 1.25 })
	if st["volume"] != 0.0 {
		t.Errorf("volume: %v", st["volume"])
	}
	f.req(t, map[string]any{"type": "setRate", "rate": 1.0})
	f.req(t, map[string]any{"type": "setShuffle", "on": true})
	waitState(t, f, 3*time.Second, func(s map[string]any) bool { return s["shuffle"] == true })
}

func TestLyricsKinds(t *testing.T) {
	f := setup(t)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"lyrics"}})
	cases := []struct {
		album, id string
		check     func(l map[string]any) string
	}{
		{"al-1", "tr-0001", func(l map[string]any) string {
			lines := l["lines"].([]any)
			first := lines[0].(map[string]any)
			words, _ := first["words"].([]any)
			if l["synced"] != true || len(words) < 2 {
				return "synced with words"
			}
			var b strings.Builder
			for _, w := range words {
				b.WriteString(w.(map[string]any)["text"].(string))
			}
			if b.String() != first["text"] || first["t"] != words[0].(map[string]any)["t"] {
				return "words add up to the line, which starts with its first word"
			}
			return ""
		}},
		{"al-1", "tr-0004", func(l map[string]any) string {
			first := l["lines"].([]any)[0].(map[string]any)
			if l["synced"] != true || first["words"] != nil || first["end"] == nil {
				return "line-synced, with ends, no words"
			}
			return ""
		}},
		{"al-2", "tr-0005", func(l map[string]any) string {
			first := l["lines"].([]any)[0].(map[string]any)
			if l["synced"] != false || first["t"] != nil {
				return "unsynced, no times"
			}
			return ""
		}},
		{"al-2", "tr-0006", func(l map[string]any) string {
			if len(l["lines"].([]any)) != 0 {
				return "no lyrics: empty lines"
			}
			return ""
		}},
		{"al-3", "tr-0007", func(l map[string]any) string {
			first := l["lines"].([]any)[0].(map[string]any)
			words, _ := first["words"].([]any)
			var b strings.Builder
			for _, w := range words {
				b.WriteString(w.(map[string]any)["text"].(string))
			}
			if len(words) < 2 || b.String() != first["text"] || strings.Contains(first["text"].(string), " ") {
				return "Japanese words without spaces add up"
			}
			return ""
		}},
	}
	for _, tc := range cases {
		songs := album(t, f.c, tc.album)
		start := 0
		for i, s := range songs {
			if s.ID == tc.id {
				start = i
			}
		}
		f.c.PlaySongs(songs, start)
		deadline := time.After(5 * time.Second)
		var got map[string]any
	wait:
		for {
			select {
			case m := <-f.src.Events():
				if m["type"] == "lyrics" && m["trackId"] == tc.id && (len(m["lines"].([]any)) > 0 || tc.id == "tr-0006") {
					got = m
					if tc.id != "tr-0006" {
						break wait
					}
				}
			case <-deadline:
				break wait
			}
		}
		if got == nil {
			t.Errorf("%s: no lyrics", tc.id)
			continue
		}
		if why := tc.check(got); why != "" {
			t.Errorf("%s: want %s; got %v", tc.id, why, got)
		}
	}
}

func TestGaplessAndQueue(t *testing.T) {
	f := setup(t)
	_, songs, err := f.c.Client().Playlist(context.Background(), "pl-2") // 243 items: the Gapless Suite and more
	if err != nil || len(songs) != 243 {
		t.Fatalf("%d %v", len(songs), err)
	}
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"queue"}})
	f.c.PlaySongs(songs, 100)
	// the pushed window: 200 items from 50 before the current one
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-f.src.Events():
			if m["type"] == "queue" && m["current"] == 100.0 {
				// 200 items starting up to 50 before the current one, but not past the end: 243 − 200 = 43
				if m["offset"] != 43.0 || len(m["items"].([]any)) != 200 || m["total"] != 243.0 {
					t.Errorf("window: offset %v total %v", m["offset"], m["total"])
				}
				goto paged
			}
		case <-deadline:
			t.Fatal("no queue window")
		}
	}
paged:
	p := f.req(t, map[string]any{"type": "getQueue", "offset": 200, "limit": 200})
	if p["offset"] != 200.0 || len(p["items"].([]any)) != 43 {
		t.Errorf("page: %v items", len(p["items"].([]any)))
	}
	// 2-second movements: after 4.6 s two have passed gaplessly
	time.Sleep(4600 * time.Millisecond)
	st := f.req(t, map[string]any{"type": "getState"})
	if got := trackID(st); got != songs[102].ID {
		t.Errorf("after 4.6 s: %s, want %s", got, songs[102].ID)
	}
	// stale and good playQueueItem
	if r := f.req(t, map[string]any{"type": "playQueueItem", "index": 5, "itemId": "tr-9999"}); r["code"] != "stale" {
		t.Errorf("stale: %v", r)
	}
	if r := f.req(t, map[string]any{"type": "playQueueItem", "index": 240, "itemId": songs[240].ID}); r["type"] != "ok" {
		t.Errorf("playQueueItem: %v", r)
	}
	waitState(t, f, 3*time.Second, func(s map[string]any) bool { return trackID(s) == songs[240].ID })
	// moving and removing items reach the consumer as new revisions
	q := f.c.Queue()
	rev := q.Revision
	if err := f.c.MoveItem(q.Items[242].UID, 241); err != nil {
		t.Fatal(err)
	}
	if err := f.c.RemoveItem(q.Items[0].UID); err != nil {
		t.Fatal(err)
	}
	if err := f.c.RemoveItem(q.Items[0].UID); err == nil {
		t.Error("removing an item no longer in the queue succeeded")
	}
	if q := f.c.Queue(); q.Revision <= rev || q.Index != 239 {
		t.Errorf("after edits: revision %d, index %d", q.Revision, q.Index)
	}
}

func TestPlayItems(t *testing.T) {
	f := setup(t)
	d := 29.0
	r := f.req(t, map[string]any{"type": "playItems", "from": "dev.goob.other", "start": 1, "position": 5.5, "paused": true,
		"items": []any{
			map[string]any{"title": "Nothing Like This", "artist": "Nobody"},
			// the external id decides, though the artist given disagrees
			map[string]any{"title": "Calibrated Morning (Remastered 2021)", "artist": "Someone Else", "external": map[string]any{"isrc": "XX0000000003"}, "duration": d},
			map[string]any{"title": "Untitled Hum", "artist": "Instrumental Unit"},
			map[string]any{"id": "tr-0009", "title": "wrong"},
		}})
	// playback starts as soon as the start item is found: the others may still be pending
	if r["type"] != "ok" || r["found"].(float64)+r["missing"].(float64)+r["pending"].(float64) != 4 || r["started"] != 1.0 {
		t.Fatalf("reply: %v", r)
	}
	// the reply comes once the start item is open: the state is already settled, not buffering
	st := f.req(t, map[string]any{"type": "getState"})
	if trackID(st) != "tr-0002" || st["playback"] != "paused" || math.Abs(consumerPosition(st)-5.5) > 0.3 || st["shuffle"] != false {
		t.Errorf("at the reply: started paused at 5.5 with shuffle off: %s %v at %.2f", trackID(st), st["playback"], consumerPosition(st))
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(f.c.Queue().Items) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if q := f.c.Queue(); len(q.Items) != 2 || q.Items[1].Song.ID != "tr-0006" || q.Index != 0 {
		t.Errorf("queue: %+v", q.Items)
	}
	// our own ids, start item missing: the next found one begins, at 0
	r = f.req(t, map[string]any{"type": "playItems", "from": "dev.goob.music", "start": 0, "position": 12,
		"items": []any{map[string]any{"id": "tr-nope", "title": "Gone"}, map[string]any{"id": "tr-0003", "title": "?"}}})
	if r["started"] != 1.0 || r["found"] != 1.0 {
		t.Errorf("fallback: %v", r)
	}
	// next at the end of the queue: ok, nothing changes
	if r := f.req(t, map[string]any{"type": "next"}); r["type"] != "ok" {
		t.Errorf("next at the end: %v", r)
	}
	st = waitState(t, f, 5*time.Second, func(s map[string]any) bool { return trackID(s) == "tr-0003" && s["playback"] == "playing" })
	if consumerPosition(st) > 2 {
		t.Errorf("position ignored when the start item wasn't found: %.2f", consumerPosition(st))
	}
	if r := f.req(t, map[string]any{"type": "playItems", "start": 0, "items": []any{map[string]any{"title": "Nothing At All"}}}); r["code"] != "notFound" {
		t.Errorf("none: %v", r)
	}
}

func TestArtwork(t *testing.T) {
	f := setup(t)
	r := f.req(t, map[string]any{"type": "getArtwork", "artworkId": "al-1", "maxSize": 200})
	data, _ := base64.StdEncoding.DecodeString(r["data"].(string))
	if r["type"] != "artwork" || r["width"].(float64) > 200 || len(data) == 0 || len(data) > ms.MaxArtworkBytes {
		t.Errorf("artwork: %v %v %d bytes", r["type"], r["width"], len(data))
	}
	if r := f.req(t, map[string]any{"type": "getArtwork", "artworkId": "nothing-here"}); r["code"] != "notFound" {
		t.Errorf("missing: %v", r)
	}
}

func TestScrobbleNowPlaying(t *testing.T) {
	f := setup(t)
	before := len(mock.Scrobbles())
	f.c.PlaySongs(album(t, f.c, "al-1"), 2)
	start := time.Now()
	count := func() (n int) {
		for _, s := range mock.Scrobbles()[before:] {
			if s.ID == "tr-0003" && !s.Submission {
				n++
			}
		}
		return n
	}
	for count() == 0 && time.Since(start) < 6*time.Second {
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("now playing reported after %v", time.Since(start).Round(time.Millisecond))
	time.Sleep(1500 * time.Millisecond)
	if n := count(); n != 1 {
		t.Errorf("now playing reported %d times", n)
	}
}

func TestEndOfQueueStopsAtStart(t *testing.T) {
	f := setup(t)
	songs := album(t, f.c, "al-4")[:2]
	f.c.PlaySongs(songs, 0)
	st := waitState(t, f, 8*time.Second, func(s map[string]any) bool {
		return trackID(s) == songs[0].ID && s["playback"] == "paused" && f.c.Queue().Index == 0
	})
	if consumerPosition(st) > 0.1 {
		t.Errorf("back at the start: %.2f", consumerPosition(st))
	}
}

// TestPositionAccuracy compares what a consumer computes from the last state with mpv's own position.
func TestPositionAccuracy(t *testing.T) {
	f := setup(t)
	f.c.PlaySongs(album(t, f.c, "al-1"), 1)
	waitState(t, f, 5*time.Second, func(s map[string]any) bool { return s["playback"] == "playing" })
	var worst float64
	for i := 0; i < 10; i++ {
		time.Sleep(900 * time.Millisecond)
		st := f.req(t, map[string]any{"type": "getState"})
		off, ok := f.c.Player().PreciseOffset()
		if !ok {
			continue
		}
		mpvNow := off + float64(time.Now().UnixNano())/1e9
		d := math.Abs(consumerPosition(st) - mpvNow)
		worst = math.Max(worst, d)
	}
	t.Logf("worst difference between the consumer's clock and mpv's over 9 s: %.1f ms", worst*1000)
	if worst > 0.05 {
		t.Errorf("clock off by %.3f s", worst)
	}
}

// `show`: offered only when the app has a window to bring forward, and it reaches Options.ShowWindow.
func TestShow(t *testing.T) {
	f := setup(t)
	var e *ms.Error
	if err := f.src.Show(context.Background()); !errors.As(err, &e) || e.Code != ms.CodeUnsupported {
		t.Errorf("show without a window: %v", err)
	}
	shown := make(chan bool, 1)
	c, err := New(Options{AudioOutput: "null", Seed: 3, ShowWindow: func(toggle bool) { shown <- toggle }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	dir, _ := os.MkdirTemp("/tmp", "gm")
	os.Chmod(dir, 0o700)
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := c.StartSource(SourceOptions{Folder: dir, Checker: ms.SameUserOnly()}); err != nil {
		t.Fatal(err)
	}
	cl, w, err := ms.Dial(context.Background(), dir, SourceID, ms.SameUserOnly(), nil, ms.ConsumerInfo{ID: "dev.goob.bar", Name: "GoobBar"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	if !w.Has(ms.CapShow) {
		t.Fatalf("capabilities: %v", w.Capabilities)
	}
	if err := cl.Show(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case toggle := <-shown:
		if toggle {
			t.Error("show without toggle arrived as a toggle")
		}
	default:
		t.Error("ShowWindow wasn't called")
	}
	// the Library button: show with toggle
	if err := cl.ToggleShow(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case toggle := <-shown:
		if !toggle {
			t.Error("toggle wasn't passed on")
		}
	default:
		t.Error("ShowWindow wasn't called for the toggle")
	}
}
