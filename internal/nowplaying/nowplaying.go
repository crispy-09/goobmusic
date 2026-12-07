// Package nowplaying tells the system what is playing and takes its play, pause, skip and seek commands: on macOS
// through MPNowPlayingInfoCenter and MPRemoteCommandCenter (the Centre in the macos subpackage), so Control Center's
// media widget, the lock screen, media keys, headphones and now-playing utilities see and control the player.
//
// This package holds no system code: it maps the player's state to what the Centre shows, decides which commands
// are possible, and routes the Centre's commands to the player. That keeps it testable with a fake Centre.
package nowplaying

import (
	"context"
	"math"
	"sync"
	"time"
)

// Now is the player's state.
type Now struct {
	Playback   string // playing, buffering, paused or stopped
	HasTrack   bool
	Title      string
	Artist     string
	Album      string
	CoverID    string
	Duration   float64 // seconds
	Position   float64 // seconds, at PositionAt
	PositionAt time.Time
	Rate       float64 // the speed while playing (1 = normal)
	CanNext    bool
	CanPrev    bool
	Index      int // in the queue; -1 when unknown
	Count      int // songs in the queue
}

// Player is what the system controls.
type Player interface {
	Now() Now
	Play()
	Pause()
	TogglePlay()
	Next()
	Previous()
	Seek(seconds float64)
	// Cover is the artwork with that id as image bytes; never a URL (server URLs carry the login).
	Cover(ctx context.Context, id string) ([]byte, error)
}

// State is the system's playback state.
type State int

const (
	Stopped State = iota
	Playing
	Paused
)

// Info is what the system shows.
type Info struct {
	State      State
	Title      string
	Artist     string
	Album      string
	Duration   float64 // 0 when unknown
	Elapsed    float64 // seconds, at the moment it is set
	Rate       float64 // 0 while the position doesn't move
	QueueIndex int     // -1 when unknown
	QueueCount int
	ArtworkID  string // "" for none; Artwork is set only when the id changed since the last SetInfo
	Artwork    []byte
}

// Commands are the commands the system may offer.
type Commands struct {
	Play, Pause, Toggle, Next, Previous, Seek bool
}

// Command is a command from the system.
type Command int

const (
	CmdPlay Command = iota
	CmdPause
	CmdToggle
	CmdNext
	CmdPrevious
	CmdSeek
)

// Status is the answer to a command (MPRemoteCommandHandlerStatus).
type Status int

const (
	Success          Status = 0
	NoSuchContent    Status = 100 // e.g. next at the end of the queue
	NoActionableItem Status = 110 // nothing loaded
	Failed           Status = 200
)

// Centre is the system's now-playing service. Its methods must not block: the macOS one hands each call to the
// main queue.
type Centre interface {
	// SetInfo shows info (artwork kept from the last call while ArtworkID is the same).
	SetInfo(info Info)
	SetCommands(c Commands)
	// Clear shows nothing and the stopped state.
	Clear()
	// Attach starts sending the system's commands to handle; Detach stops it and disables every command.
	Attach(handle func(cmd Command, position float64) Status)
	Detach()
}

// Link keeps the Centre up to date with the Player while it is on.
type Link struct {
	p Player
	c Centre
	// run runs a command off the caller's thread (the macOS main thread); tests run it in place.
	run  func(func())
	logf func(string, ...any)

	mu       sync.Mutex
	on       bool
	cleared  bool
	last     Info // the last info set (Artwork aside)
	lastAt   time.Time
	haveLast bool
	cmds     Commands
	haveCmds bool
	now      Now
	art      string // the cover id whose bytes are in artData
	artData  []byte
	artSent  string // the artwork id last given to the Centre
	artBusy  string
	cancel   context.CancelFunc
}

// New makes a Link, off until Set(true).
func New(p Player, c Centre, logf func(string, ...any)) *Link {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Link{p: p, c: c, run: func(f func()) { go f() }, logf: logf}
}

// Set turns the Link on (shows what plays, takes commands) or off (shows nothing, takes no commands).
func (l *Link) Set(on bool) {
	l.mu.Lock()
	if on == l.on {
		l.mu.Unlock()
		return
	}
	l.on = on
	if !on {
		if l.cancel != nil {
			l.cancel()
			l.cancel = nil
		}
		l.haveLast, l.haveCmds, l.artSent, l.artBusy = false, false, "", ""
		l.mu.Unlock()
		l.c.Detach()
		l.c.Clear()
		return
	}
	l.cleared = false
	l.mu.Unlock()
	l.c.Attach(l.Handle)
	l.Update()
}

// Close turns the Link off (at quit).
func (l *Link) Close() { l.Set(false) }

// Update shows the player's state when it changed (call it on every change of state or queue). The elapsed time
// and rate are set together, so the system runs the clock itself; a position that moved other than at the rate
// (a seek) is set again.
func (l *Link) Update() {
	n := l.p.Now()
	at := time.Now()
	l.mu.Lock()
	if !l.on {
		l.mu.Unlock()
		return
	}
	l.now = n
	cmds := CommandsFor(n)
	sendCmds := !l.haveCmds || cmds != l.cmds
	l.cmds, l.haveCmds = cmds, true
	if !n.HasTrack {
		if l.cancel != nil {
			l.cancel()
			l.cancel = nil
		}
		l.art, l.artData, l.artBusy, l.artSent = "", nil, "", ""
		clear := !l.cleared
		l.cleared, l.haveLast = true, false
		l.mu.Unlock()
		if sendCmds {
			l.c.SetCommands(cmds)
		}
		if clear {
			l.c.Clear()
		}
		return
	}
	l.fetchArtLocked(n.CoverID)
	info := InfoFor(n, at)
	if l.art == n.CoverID && l.artData != nil {
		info.ArtworkID = n.CoverID
	}
	send := !l.haveLast || l.cleared || changed(l.last, l.lastAt, info, at)
	if send {
		if info.ArtworkID != l.artSent {
			info.Artwork = l.artData
			l.artSent = info.ArtworkID
		}
		l.last, l.lastAt, l.haveLast, l.cleared = info, at, true, false
		l.last.Artwork = nil
	}
	l.mu.Unlock()
	if sendCmds {
		l.c.SetCommands(cmds)
	}
	if send {
		l.c.SetInfo(info)
	}
}

// changed: anything shown differs, or the position isn't where the last info's clock puts it.
func changed(old Info, oldAt time.Time, n Info, at time.Time) bool {
	if old.State != n.State || old.Title != n.Title || old.Artist != n.Artist || old.Album != n.Album ||
		old.Duration != n.Duration || old.Rate != n.Rate || old.QueueIndex != n.QueueIndex ||
		old.QueueCount != n.QueueCount || old.ArtworkID != n.ArtworkID {
		return true
	}
	want := old.Elapsed + at.Sub(oldAt).Seconds()*old.Rate
	return math.Abs(want-n.Elapsed) > 0.5
}

// fetchArtLocked fetches the cover's bytes when the cover changed, then shows them.
func (l *Link) fetchArtLocked(id string) {
	if id == l.art || id == l.artBusy {
		return
	}
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.art, l.artData, l.artBusy = "", nil, ""
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	l.cancel, l.artBusy = cancel, id
	go func() {
		defer cancel()
		data, err := l.p.Cover(ctx, id)
		l.mu.Lock()
		if l.artBusy != id || !l.on {
			l.mu.Unlock()
			return
		}
		l.artBusy, l.cancel = "", nil
		if err != nil || len(data) == 0 {
			l.art = id // no artwork for this song; don't ask again
			l.mu.Unlock()
			if err != nil {
				l.logf("nowplaying: no cover: %v", err)
			}
			return
		}
		l.art, l.artData = id, data
		l.mu.Unlock()
		l.Update()
	}()
}

// InfoFor is what the system shows for n at time t.
func InfoFor(n Now, t time.Time) Info {
	if !n.HasTrack {
		return Info{State: Stopped, QueueIndex: -1}
	}
	i := Info{State: Paused, Title: n.Title, Artist: n.Artist, Album: n.Album, Duration: math.Max(n.Duration, 0),
		Elapsed: n.Position, QueueIndex: -1}
	switch n.Playback {
	case "playing":
		i.State, i.Rate = Playing, n.Rate
		if i.Rate <= 0 {
			i.Rate = 1
		}
		if !n.PositionAt.IsZero() {
			i.Elapsed += t.Sub(n.PositionAt).Seconds() * i.Rate
		}
	case "buffering":
		i.State = Playing // loading on its way to playing; the position stands still meanwhile
	case "stopped":
		i.State = Stopped
	}
	if i.Duration > 0 && i.Elapsed > i.Duration {
		i.Elapsed = i.Duration
	}
	i.Elapsed = math.Max(i.Elapsed, 0)
	if n.Count > 0 && n.Index >= 0 && n.Index < n.Count {
		i.QueueIndex, i.QueueCount = n.Index, n.Count
	}
	return i
}

// CommandsFor are the commands possible in state n.
func CommandsFor(n Now) Commands {
	if !n.HasTrack {
		return Commands{}
	}
	return Commands{Play: true, Pause: true, Toggle: true, Next: n.CanNext, Previous: n.CanPrev, Seek: n.Duration > 0}
}

// Handle answers a command from the system and runs it off the caller's thread. It never blocks on the player.
func (l *Link) Handle(cmd Command, position float64) Status {
	l.mu.Lock()
	on, n := l.on, l.now
	l.mu.Unlock()
	if !on {
		return Failed
	}
	if !n.HasTrack {
		return NoActionableItem
	}
	var f func()
	switch cmd {
	case CmdPlay:
		f = l.p.Play
	case CmdPause:
		f = l.p.Pause
	case CmdToggle:
		f = l.p.TogglePlay
	case CmdNext:
		if !n.CanNext {
			return NoSuchContent
		}
		f = l.p.Next
	case CmdPrevious:
		if !n.CanPrev {
			return NoSuchContent
		}
		f = l.p.Previous
	case CmdSeek:
		if math.IsNaN(position) || math.IsInf(position, 0) {
			return Failed
		}
		pos := math.Max(position, 0)
		if n.Duration > 0 {
			pos = math.Min(pos, n.Duration)
		}
		f = func() { l.p.Seek(pos) }
	default:
		return Failed
	}
	l.run(f)
	return Success
}
