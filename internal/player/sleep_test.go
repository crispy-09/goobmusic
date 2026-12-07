package player

import (
	"math"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

// asIfSlept returns at moved back on the wall clock by d while its monotonic reading stays the same: what an anchor
// taken before the computer slept for d looks like afterwards (Go's monotonic clock doesn't count sleep on macOS or
// Linux; the wall clock does). Test only: it writes time.Time's monotonic field directly.
func asIfSlept(t *testing.T, at time.Time, d time.Duration) time.Time {
	t.Helper()
	moved := at.Add(-d) // both readings back by d
	type rawTime struct {
		wall uint64
		ext  int64
		loc  unsafe.Pointer
	}
	const hasMonotonic = 1 << 63
	r := (*rawTime)(unsafe.Pointer(&moved))
	if r.wall&hasMonotonic == 0 {
		t.Skip("no monotonic reading to adjust")
	}
	r.ext += int64(d) // the monotonic reading forward again
	if moved.Sub(at) != 0 || at.UnixMilli()-moved.UnixMilli() != d.Milliseconds() {
		t.Skip("time.Time's layout changed")
	}
	return moved
}

// TestClockAfterSleep: the position is published as position + positionAt in wall-clock milliseconds, and every
// consumer (the window, GoobBar, GoobLink) runs it on the wall clock. After the computer sleeps mid-song, the wall
// clock has moved on by the sleep while the audio (and Go's monotonic clock) hasn't, so those consumers ran ahead by
// the whole sleep (synced lyrics at the end of the song) until the next pause, seek or song. The clock check must
// compare on the wall clock, as consumers do, and re-anchor.
func TestClockAfterSleep(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a.wav")
	writeWAV(t, f, 0, 30*rate)
	r := newRecorder()
	p, err := New(Options{AudioOutput: "null", Gapless: true}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Load(Entry{UID: 1, URL: f}, nil, 0, false)
	r.wait(t, Opened, 1, 5*time.Second)
	time.Sleep(800 * time.Millisecond)

	p.mu.Lock()
	p.st.PositionAt = asIfSlept(t, p.st.PositionAt, 8*time.Second)
	p.mu.Unlock()

	// what a consumer computes from the published state, against mpv
	consumerOff := func() float64 {
		s := p.Status()
		off, _ := p.PreciseOffset()
		now := time.Now()
		consumer := s.Position + float64(now.UnixMilli()-s.PositionAt.UnixMilli())/1000*s.Rate
		return consumer - (off + s.Rate*float64(now.UnixNano())/1e9)
	}
	before := consumerOff()
	p.refine(0.04)
	after := consumerOff()
	t.Logf("after a simulated 8 s sleep: consumers %.3f s ahead; after the clock check %.3f s", before, after)
	if math.Abs(after) > 0.05 {
		t.Errorf("after the clock check consumers are still %.3f s off", after)
	}
}
