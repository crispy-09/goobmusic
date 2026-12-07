package nowplaying

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"
)

type fakePlayer struct {
	mu    sync.Mutex
	now   Now
	calls []string
	seek  float64
	cover map[string][]byte
}

func (p *fakePlayer) Now() Now  { p.mu.Lock(); defer p.mu.Unlock(); return p.now }
func (p *fakePlayer) set(n Now) { p.mu.Lock(); p.now = n; p.mu.Unlock() }
func (p *fakePlayer) call(s string) {
	p.mu.Lock()
	p.calls = append(p.calls, s)
	p.mu.Unlock()
}
func (p *fakePlayer) Play()       { p.call("play") }
func (p *fakePlayer) Pause()      { p.call("pause") }
func (p *fakePlayer) TogglePlay() { p.call("toggle") }
func (p *fakePlayer) Next()       { p.call("next") }
func (p *fakePlayer) Previous()   { p.call("previous") }
func (p *fakePlayer) Seek(s float64) {
	p.mu.Lock()
	p.seek = s
	p.mu.Unlock()
	p.call("seek")
}
func (p *fakePlayer) Cover(_ context.Context, id string) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, ok := p.cover[id]; ok {
		return b, nil
	}
	return nil, errors.New("no cover")
}

type fakeCentre struct {
	mu       sync.Mutex
	infos    []Info
	cmds     []Commands
	clears   int
	handler  func(Command, float64) Status
	detaches int
	art      []byte // what the system would show
}

func (c *fakeCentre) SetInfo(i Info) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i.Artwork != nil || i.ArtworkID == "" {
		c.art = i.Artwork
	}
	c.infos = append(c.infos, i)
}
func (c *fakeCentre) SetCommands(x Commands) { c.mu.Lock(); c.cmds = append(c.cmds, x); c.mu.Unlock() }
func (c *fakeCentre) Clear()                 { c.mu.Lock(); c.clears++; c.art = nil; c.mu.Unlock() }
func (c *fakeCentre) Attach(h func(Command, float64) Status) {
	c.mu.Lock()
	c.handler = h
	c.mu.Unlock()
}
func (c *fakeCentre) Detach() { c.mu.Lock(); c.handler = nil; c.detaches++; c.mu.Unlock() }
func (c *fakeCentre) lastInfo() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.infos[len(c.infos)-1]
}
func (c *fakeCentre) count() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.infos) }

func song(playback string, pos float64, at time.Time) Now {
	return Now{Playback: playback, HasTrack: true, Title: "Song", Artist: "Artist", Album: "Album", CoverID: "c1",
		Duration: 200, Position: pos, PositionAt: at, Rate: 1, CanNext: true, CanPrev: true, Index: 2, Count: 5}
}

func newLink(p *fakePlayer, c *fakeCentre) *Link {
	l := New(p, c, nil)
	l.run = func(f func()) { f() }
	return l
}

func TestInfoFor(t *testing.T) {
	t0 := time.Unix(1000, 0)
	cases := []struct {
		name  string
		n     Now
		at    time.Time
		state State
		rate  float64
		el    float64
	}{
		{"playing, clock run on", song("playing", 10, t0), t0.Add(2 * time.Second), Playing, 1, 12},
		{"playing faster", func() Now { n := song("playing", 10, t0); n.Rate = 1.5; return n }(), t0.Add(2 * time.Second), Playing, 1.5, 13},
		{"paused", song("paused", 10, t0), t0.Add(5 * time.Second), Paused, 0, 10},
		{"loading counts as playing, clock still", song("buffering", 0, t0), t0.Add(time.Second), Playing, 0, 0},
		{"past the end", song("playing", 199, t0), t0.Add(5 * time.Second), Playing, 1, 200},
		{"nothing", Now{Playback: "stopped"}, t0, Stopped, 0, 0},
	}
	for _, c := range cases {
		i := InfoFor(c.n, c.at)
		if i.State != c.state || i.Rate != c.rate || math.Abs(i.Elapsed-c.el) > 1e-9 {
			t.Errorf("%s: got state %v rate %v elapsed %v", c.name, i.State, i.Rate, i.Elapsed)
		}
	}
	i := InfoFor(song("paused", 3, t0), t0)
	if i.Title != "Song" || i.Artist != "Artist" || i.Album != "Album" || i.Duration != 200 || i.QueueIndex != 2 || i.QueueCount != 5 {
		t.Errorf("fields: %+v", i)
	}
	n := song("paused", 3, t0)
	n.Index, n.Count = -1, 0
	if i := InfoFor(n, t0); i.QueueIndex != -1 || i.QueueCount != 0 {
		t.Errorf("unknown queue position: %+v", i)
	}
}

func TestCommandsFor(t *testing.T) {
	if c := CommandsFor(Now{}); c != (Commands{}) {
		t.Errorf("nothing loaded: %+v", c)
	}
	n := song("playing", 0, time.Now())
	n.CanNext = false
	c := CommandsFor(n)
	if !c.Play || !c.Pause || !c.Toggle || c.Next || !c.Previous || !c.Seek {
		t.Errorf("end of the queue: %+v", c)
	}
	n.Duration = 0
	if CommandsFor(n).Seek {
		t.Error("seek without a length")
	}
}

func TestUpdateSetsOnlyOnChange(t *testing.T) {
	p := &fakePlayer{cover: map[string][]byte{}}
	c := &fakeCentre{}
	l := newLink(p, c)
	start := time.Now()
	p.set(song("playing", 10, start))
	l.Set(true)
	if c.handler == nil || c.count() != 1 || c.lastInfo().State != Playing || c.lastInfo().Rate != 1 {
		t.Fatalf("on: handler %v, infos %d", c.handler != nil, c.count())
	}
	// the same state again (a tick): nothing new
	l.Update()
	if c.count() != 1 {
		t.Fatalf("unchanged state sent again: %d", c.count())
	}
	// a seek: the position jumped
	p.set(song("playing", 100, time.Now()))
	l.Update()
	if c.count() != 2 || math.Abs(c.lastInfo().Elapsed-100) > 0.1 {
		t.Fatalf("seek: %d %+v", c.count(), c.lastInfo())
	}
	// pause: rate 0, state paused
	p.set(song("paused", 101, time.Now()))
	l.Update()
	if i := c.lastInfo(); i.State != Paused || i.Rate != 0 || math.Abs(i.Elapsed-101) > 1e-9 {
		t.Fatalf("pause: %+v", i)
	}
	// next song
	n := song("playing", 0, time.Now())
	n.Title, n.Index, n.CanNext = "Other", 3, false
	p.set(n)
	l.Update()
	if i := c.lastInfo(); i.Title != "Other" || i.QueueIndex != 3 {
		t.Fatalf("next song: %+v", i)
	}
	if last := c.cmds[len(c.cmds)-1]; last.Next {
		t.Fatalf("next still enabled at the end: %+v", last)
	}
	// nothing loaded: cleared once
	p.set(Now{Playback: "stopped"})
	l.Update()
	l.Update()
	if c.clears != 1 || c.cmds[len(c.cmds)-1] != (Commands{}) {
		t.Fatalf("clears %d cmds %+v", c.clears, c.cmds[len(c.cmds)-1])
	}
	// a song again: shown again
	p.set(song("paused", 0, time.Now()))
	l.Update()
	if c.lastInfo().Title != "Song" {
		t.Fatal("not shown after a clear")
	}
	// off: detached and cleared; updates ignored
	before := c.count()
	l.Set(false)
	l.Update()
	if c.handler != nil || c.detaches != 1 || c.clears != 2 || c.count() != before {
		t.Fatalf("off: handler %v detaches %d clears %d infos %d", c.handler != nil, c.detaches, c.clears, c.count())
	}
	// on again: shown at once
	l.Set(true)
	if c.count() != before+1 || c.handler == nil {
		t.Fatal("on again: not shown")
	}
}

func TestArtwork(t *testing.T) {
	p := &fakePlayer{cover: map[string][]byte{"c1": []byte("png1"), "c2": []byte("png2")}}
	c := &fakeCentre{}
	l := newLink(p, c)
	p.set(song("playing", 0, time.Now()))
	l.Set(true)
	waitFor(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return string(c.art) == "png1" })
	if i := c.lastInfo(); i.ArtworkID != "c1" {
		t.Fatalf("artwork id %q", i.ArtworkID)
	}
	// a pause keeps the artwork without sending the bytes again
	p.set(song("paused", 1, time.Now()))
	l.Update()
	if i := c.lastInfo(); i.Artwork != nil || i.ArtworkID != "c1" || string(c.art) != "png1" {
		t.Fatalf("pause resent the artwork or lost it: %+v art %q", i, c.art)
	}
	// a song with another cover: none until fetched (the old one isn't shown for it), then the new one
	n := song("playing", 0, time.Now())
	n.Title, n.CoverID = "Other", "c2"
	p.set(n)
	l.Update()
	waitFor(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return string(c.art) == "png2" })
	// a song without a cover available: none shown
	n.Title, n.CoverID = "Third", "missing"
	p.set(n)
	l.Update()
	if c.lastInfo().Title != "Third" || c.art != nil {
		t.Fatalf("old artwork kept for a song without one: %q", c.art)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestHandleRoutesCommands(t *testing.T) {
	p := &fakePlayer{}
	c := &fakeCentre{}
	l := newLink(p, c)
	if s := l.Handle(CmdPlay, 0); s != Failed {
		t.Fatalf("off: %v", s)
	}
	p.set(Now{Playback: "stopped"})
	l.Set(true)
	if s := c.handler(CmdPlay, 0); s != NoActionableItem {
		t.Fatalf("nothing loaded: %v", s)
	}
	n := song("paused", 0, time.Now())
	n.CanNext = false
	p.set(n)
	l.Update()
	for _, x := range []struct {
		cmd  Command
		want Status
		call string
	}{{CmdPlay, Success, "play"}, {CmdPause, Success, "pause"}, {CmdToggle, Success, "toggle"},
		{CmdPrevious, Success, "previous"}, {CmdNext, NoSuchContent, ""}, {CmdSeek, Success, "seek"}, {Command(99), Failed, ""}} {
		p.calls = nil
		if s := c.handler(x.cmd, 42); s != x.want {
			t.Errorf("command %d: status %v, want %v", x.cmd, s, x.want)
		}
		if (x.call == "" && len(p.calls) != 0) || (x.call != "" && (len(p.calls) != 1 || p.calls[0] != x.call)) {
			t.Errorf("command %d: calls %v", x.cmd, p.calls)
		}
	}
	if p.seek != 42 {
		t.Errorf("seek to %v", p.seek)
	}
	c.handler(CmdSeek, 900)
	if p.seek != 200 {
		t.Errorf("seek past the end went to %v", p.seek)
	}
	c.handler(CmdSeek, -3)
	if p.seek != 0 {
		t.Errorf("seek before the start went to %v", p.seek)
	}
	if s := c.handler(CmdSeek, math.NaN()); s != Failed {
		t.Errorf("NaN seek: %v", s)
	}
	// next is possible again once the queue has more
	n.CanNext = true
	p.set(n)
	l.Update()
	p.calls = nil
	if s := c.handler(CmdNext, 0); s != Success || len(p.calls) != 1 || p.calls[0] != "next" {
		t.Errorf("next: %v %v", s, p.calls)
	}
}

// Handle must not run the command on the caller's thread (the macOS main thread).
func TestHandleRunsOffThread(t *testing.T) {
	p := &fakePlayer{}
	block := make(chan struct{})
	p.set(song("playing", 0, time.Now()))
	l := New(blockingPlayer{p, block}, &fakeCentre{}, nil)
	l.Set(true)
	done := make(chan Status)
	go func() { done <- l.Handle(CmdPause, 0) }()
	select {
	case s := <-done:
		if s != Success {
			t.Fatalf("status %v", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Handle waited for the player")
	}
	close(block)
}

type blockingPlayer struct {
	*fakePlayer
	block chan struct{}
}

func (b blockingPlayer) Pause() { <-b.block }
