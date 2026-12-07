//go:build goobdev

package core

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/player"
)

func liked(st map[string]any) (bool, bool) {
	tr, _ := st["track"].(map[string]any)
	v, ok := tr["liked"].(bool)
	return v, ok
}

func code(err error) string {
	var e *ms.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// `like`: the state carries the liked state; setLiked from a consumer reaches the server and the window, a like
// from the window reaches the consumer, and a trackId that isn't playing any more is `stale`.
func TestLikeBothWays(t *testing.T) {
	f := setup(t)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state"}})
	songs := album(t, f.c, "al-6")
	k := 0
	for k < len(songs) && mock.Starred(songs[k].ID) {
		k++
	}
	if k == len(songs) {
		t.Fatal("no song the mock doesn't have liked")
	}
	s := songs[k]
	f.c.PlaySongs(songs, k)
	st := waitState(t, f, 5*time.Second, func(m map[string]any) bool { return trackID(m) == s.ID })
	if v, ok := liked(st); !ok || v {
		t.Fatalf("liked in state: %v %v", v, ok)
	}
	ctx := context.Background()
	if err := f.src.SetLiked(ctx, true, "tr-9999"); code(err) != ms.CodeStale {
		t.Errorf("another track: %v", err)
	}
	if mock.Starred(s.ID) {
		t.Fatal("a stale like reached the server")
	}
	if err := f.src.SetLiked(ctx, true, s.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, f, 3*time.Second, func(m map[string]any) bool { v, _ := liked(m); return v })
	if !mock.Starred(s.ID) {
		t.Error("the consumer's like didn't reach the server")
	}
	if v, ok := f.c.Likes()[s.ID]; !ok || !v {
		t.Error("the window wasn't told")
	}
	// from the window
	if r, err := f.c.SetLiked(s.ID, false); err != nil || r.Queued {
		t.Fatal(r, err)
	}
	waitState(t, f, 3*time.Second, func(m map[string]any) bool { v, _ := liked(m); return !v })
	if mock.Starred(s.ID) {
		t.Error("the window's unlike didn't reach the server")
	}
}

// A like made while the server can't be reached is shown at once, kept in the likes file, and sent when the
// server answers again, also after a restart.
func TestLikeOffline(t *testing.T) {
	r := newRestartable(t)
	dir := t.TempDir()
	kc := &memKeychain{m: map[string][]byte{}}
	file := filepath.Join(dir, "likes.json")
	start := func() *Core {
		c, err := New(Options{AudioOutput: "null", Keychain: kc, LikesFile: file, Logf: t.Logf})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := start()
	if err := c.SignIn(context.Background(), r.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, s := range album(t, c, "al-7") {
		if !r.mock.Starred(s.ID) {
			id = s.ID
		}
	}
	r.stop()
	c.CheckServer()
	if c.Online() {
		t.Fatal("still online")
	}
	res, err := c.SetLiked(id, true)
	if err != nil || !res.Queued {
		t.Fatalf("offline like: %v %v", res, err)
	}
	if !c.Likes()[id] || c.PendingLikes() != 1 {
		t.Fatal("not shown or not kept")
	}
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("likes file: %v %v", fi, err)
	}
	c.Close()
	// a new run, the server back: sent at start
	r.start()
	c = start()
	defer c.Close()
	if !c.Likes()[id] {
		t.Error("the kept like isn't shown after a restart")
	}
	waitFor(t, "the kept like to be sent", 10*time.Second, func() bool { return r.mock.Starred(id) && c.PendingLikes() == 0 })
	waitFor(t, "the likes file to go", 2*time.Second, func() bool { _, err := os.Stat(file); return os.IsNotExist(err) })
	r.mock.Handler()      // (keeps r alive until here)
	c.SetLiked(id, false) // leave the mock as it was
}

// `queueEdit`: moveQueueItem, removeQueueItem and clearQueue from a consumer, checked by item id, reach the
// window's queue; a wrong id is `stale` and changes nothing; `to` outside the queue is `invalid`.
func TestQueueEditsFromConsumer(t *testing.T) {
	f := setup(t)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"queue"}})
	songs := album(t, f.c, "al-1")
	f.c.PlaySongs(songs, 1)
	waitFor(t, "the queue", 5*time.Second, func() bool { return f.c.Queue().Index == 1 })
	time.Sleep(300 * time.Millisecond) // the published queue the library checks against
	ctx := context.Background()
	q := f.c.Queue()
	if err := f.src.MoveQueueItem(ctx, 3, "tr-9999", 0); code(err) != ms.CodeStale {
		t.Errorf("wrong id: %v", err)
	}
	if err := f.src.MoveQueueItem(ctx, 3, q.Items[3].Song.ID, 99); code(err) != ms.CodeInvalid {
		t.Errorf("to outside: %v", err)
	}
	if err := f.src.MoveQueueItem(ctx, 3, q.Items[3].Song.ID, 2); err != nil {
		t.Fatal(err)
	}
	q2 := f.c.Queue()
	if q2.Items[2].UID != q.Items[3].UID || q2.Index != 1 {
		t.Fatalf("after move: index %d, item 2 is %s", q2.Index, q2.Items[2].Song.ID)
	}
	time.Sleep(300 * time.Millisecond)
	if err := f.src.RemoveQueueItem(ctx, 0, q2.Items[0].Song.ID); err != nil {
		t.Fatal(err)
	}
	q3 := f.c.Queue()
	if len(q3.Items) != len(q2.Items)-1 || q3.Index != 0 || q3.Items[0].UID != q2.Items[1].UID {
		t.Fatalf("after remove: %d items, index %d", len(q3.Items), q3.Index)
	}
	time.Sleep(300 * time.Millisecond)
	if err := f.src.ClearQueue(ctx); err != nil {
		t.Fatal(err)
	}
	q4 := f.c.Queue()
	if len(q4.Items) != 1 || q4.Items[0].UID != q3.Items[0].UID {
		t.Fatalf("after clear: %d items", len(q4.Items))
	}
	if np := f.c.NowPlaying(); np.UID != q3.Items[0].UID {
		t.Error("clearQueue changed the song playing")
	}
}

// `levels`: nothing is computed without a subscriber; with one, the sweep on the mock is followed: about 30
// messages a second, the loudest band is where the sweep is at the time `at` says the sound is heard, and it
// moves from low to high; a final all-zero message when paused; the analysis leaves the player when the
// subscriber goes.
func TestLevelsFromConsumer(t *testing.T) {
	if !player.LevelsSupported {
		t.Skip("no levels on this system")
	}
	f := setup(t)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state"}})
	if err := f.c.PlaySongs(album(t, f.c, "al-17"), 0); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, f, 5*time.Second, func(m map[string]any) bool { return m["playback"] == "playing" })
	if f.c.Player().LevelsOn() {
		t.Fatal("the analysis runs with nobody subscribed")
	}
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state", "levels"}})
	waitFor(t, "the analysis", 2*time.Second, f.c.Player().LevelsOn)
	st = f.req(t, map[string]any{"type": "getState"})
	secs := float64(mocksubsonic.SweepSecs)
	freqAt := func(pos float64) float64 {
		return mocksubsonic.SweepFrom * math.Pow(mocksubsonic.SweepTo/mocksubsonic.SweepFrom, pos/secs)
	}
	nearest := func(f float64) int {
		best, bd := 0, math.Inf(1)
		for i, c := range player.LevelFreqs {
			if d := math.Abs(math.Log(f / c)); d < bd {
				best, bd = i, d
			}
		}
		return best
	}
	n, off, first, last := 0, 0, -1, -1
	began := time.Now()
	deadline := time.After(time.Duration(secs*float64(time.Second)) - 1500*time.Millisecond)
loop:
	for {
		select {
		case lv := <-f.src.Levels():
			if len(lv.Bands) != player.LevelBands {
				t.Fatalf("%d bands", len(lv.Bands))
			}
			if lv.At > time.Now().UnixMilli() {
				t.Errorf("at is in the future")
			}
			// the position heard at `at`, as a consumer computes it from the state
			pos := st["position"].(float64) + float64(lv.At-int64(st["positionAt"].(float64)))/1000*st["rate"].(float64)
			k := 0
			for i, v := range lv.Bands {
				if v > lv.Bands[k] {
					k = i
				}
			}
			if want := nearest(freqAt(pos)); k < want-1 || k > want+1 {
				off++
				if off <= 5 {
					t.Logf("at %.3f s: band %d, the sweep is in band %d", pos, k, want)
				}
			}
			if first < 0 {
				first = k
				began = time.Now()
			}
			last = k
			n++
		case <-deadline:
			break loop
		}
	}
	rate := float64(n-1) / time.Since(began).Seconds()
	t.Logf("%d levels messages (%.1f a second), %d with the loudest band away from the sweep; band %d first, %d last", n, rate, off, first, last)
	if rate < 25 || rate > 30.5 {
		t.Errorf("%.1f messages a second", rate)
	}
	if off > n/50 {
		t.Errorf("%d of %d off", off, n)
	}
	if last-first < player.LevelBands/2 {
		t.Errorf("the loudest band went from %d to %d", first, last)
	}
	f.c.Pause()
	zero := false
	end := time.After(2 * time.Second)
wait:
	for {
		select {
		case lv := <-f.src.Levels():
			zero = true
			for _, v := range lv.Bands {
				if v != 0 {
					zero = false
				}
			}
			if zero {
				break wait
			}
		case <-end:
			break wait
		}
	}
	if !zero {
		t.Error("no all-zero message after pausing")
	}
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state"}})
	waitFor(t, "the analysis to leave", 2*time.Second, func() bool { return !f.c.Player().LevelsOn() })
}

// Likes made offline belong to the account they were made under: a sign-out keeps them (song ids only), another
// account never gets them, and they are sent when that account signs in again.
func TestLikesKeptPerAccount(t *testing.T) {
	r := newRestartable(t)
	file := filepath.Join(t.TempDir(), "likes.json")
	kc := &memKeychain{m: map[string][]byte{}}
	c, err := New(Options{AudioOutput: "null", Keychain: kc, LikesFile: file, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if err := c.SignIn(ctx, r.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, s := range album(t, c, "al-8") {
		if !r.mock.Starred(s.ID) {
			id = s.ID
		}
	}
	r.stop()
	c.CheckServer()
	if res, err := c.SetLiked(id, true); err != nil || !res.Queued {
		t.Fatalf("offline like: %v %v", res, err)
	}
	if err := c.SignOut(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("signing out dropped the unsent like")
	}
	r.start()
	// another account (the same server under another address counts as another server)
	other := strings.Replace(r.url(), "127.0.0.1", "localhost", 1)
	if err := c.SignIn(ctx, other, mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if r.mock.Starred(id) || c.Likes()[id] || c.PendingLikes() != 0 {
		t.Fatal("another account got the like")
	}
	if err := c.SignIn(ctx, r.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the kept like to be sent", 10*time.Second, func() bool { return r.mock.Starred(id) && c.PendingLikes() == 0 })
	waitFor(t, "the likes file to go", 2*time.Second, func() bool { _, err := os.Stat(file); return os.IsNotExist(err) })
	c.SetLiked(id, false)
}

// Two flushes at once (two reconnections) send each like once.
func TestOneLikesFlushAtATime(t *testing.T) {
	r := newRestartable(t)
	c, err := New(Options{AudioOutput: "null", Keychain: &memKeychain{m: map[string][]byte{}}, LikesFile: filepath.Join(t.TempDir(), "l.json"), Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if err := c.SignIn(ctx, r.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // the sign-in's own flush
	songs := album(t, c, "al-9")
	r.stop()
	c.CheckServer()
	for _, s := range songs {
		c.SetLiked(s.ID, !r.mock.Starred(s.ID))
	}
	r.start()
	before := r.mock.Requests("star") + r.mock.Requests("unstar")
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.flushLikes(ctx, c.Client()) }()
	}
	wg.Wait()
	c.flushLikes(ctx, c.Client())
	if n := r.mock.Requests("star") + r.mock.Requests("unstar") - before; n != len(songs) {
		t.Errorf("%d requests for %d likes", n, len(songs))
	}
	for _, s := range songs { // put the mock back
		c.SetLiked(s.ID, !r.mock.Starred(s.ID))
	}
}

// Removing the last item while it plays goes on as `next` would: the queue has ended, so back to its start, paused.
func TestRemoveLastPlayingItem(t *testing.T) {
	f := setup(t)
	songs := album(t, f.c, "al-1")
	f.c.PlaySongs(songs, len(songs)-1)
	waitFor(t, "playing", 5*time.Second, func() bool { s := f.c.p.Status(); return s.Loaded && !s.Paused })
	q := f.c.Queue()
	if err := f.c.RemoveItem(q.Items[len(songs)-1].UID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the start, paused", 5*time.Second, func() bool {
		s := f.c.p.Status()
		return f.c.Queue().Index == 0 && s.Paused
	})
}

// The analysis runs only while a consumer listens, the source serves and the user's switch is on: the switch
// turns it off and on, and a LevelsListening(true) that arrives after StopSource changes nothing.
func TestLevelsSwitchAndLateListening(t *testing.T) {
	if !player.LevelsSupported {
		t.Skip("no levels on this system")
	}
	f := setup(t)
	f.req(t, map[string]any{"type": "subscribe", "topics": []string{"state", "levels"}})
	waitFor(t, "the analysis", 2*time.Second, f.c.Player().LevelsOn)
	f.c.SetLevelsShared(false)
	if f.c.Player().LevelsOn() {
		t.Error("the switch off left the analysis running")
	}
	f.c.SetLevelsShared(true)
	if !f.c.Player().LevelsOn() {
		t.Error("the switch on didn't bring it back while a consumer listens")
	}
	f.c.StopSource()
	if f.c.Player().LevelsOn() {
		t.Fatal("the analysis runs after StopSource")
	}
	f.c.levelsListening(true) // queued in the library before the source closed
	time.Sleep(100 * time.Millisecond)
	if f.c.Player().LevelsOn() {
		t.Error("a late LevelsListening(true) turned the analysis on with nobody listening")
	}
	f.c.mu.Lock()
	running := f.c.levelsRunning
	f.c.mu.Unlock()
	if running {
		t.Error("the levels loop still runs")
	}
}

// A consumer that offers a device (GoobLink and the phone) shows in the source status, and MoveMusic reaches that
// consumer as `move`; the device goes with the consumer.
func TestDevicesFromConsumer(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.src.OfferDevices(ctx, []ms.Device{{ID: "phone", Name: "Phone", Kind: "phone", Reachable: true, Playing: true}}); err != nil {
		t.Fatal(err)
	}
	var d Device
	waitFor(t, "the device", 3*time.Second, func() bool {
		l := f.c.SourceStatus().Devices
		if len(l) == 1 {
			d = l[0]
		}
		return len(l) == 1
	})
	if d.ID != "phone" || !d.Reachable || !d.Playing || d.App != "GoobBar" || d.Via == "" {
		t.Fatalf("%+v", d)
	}
	if err := f.c.MoveMusic(d.Via, d.ID, ms.MoveToDevice); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case ev := <-f.src.Events():
			if m, ok := ms.ParseMove(ev); ok {
				if m.Device != "phone" || m.To != ms.MoveToDevice {
					t.Errorf("%+v", m)
				}
				goto moved
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no move")
		}
	}
moved:
	f.src.Close()
	waitFor(t, "the device gone", 3*time.Second, func() bool { return len(f.c.SourceStatus().Devices) == 0 })
	if err := f.c.MoveMusic(d.Via, d.ID, ms.MoveToSource); err == nil {
		t.Error("moved through a consumer that's gone")
	}
}
