//go:build darwin

package main

import (
	"context"
	"log"
	"os"
	"time"

	"goobmusic/internal/core"
	"goobmusic/internal/nowplaying"
	"goobmusic/internal/nowplaying/macos"
)

// nowPlayingLink is GoobMusic in the system's Now Playing (Control Center, the lock screen, media keys, headphones)
// while the "mpris" setting is on (Settings > Shown in; on by default). A development instance stays out of it
// unless GOOBMUSIC_NOWPLAYING=1, so a test copy never takes over the system's media controls by accident.
type nowPlayingLink struct {
	l       *nowplaying.Link
	allowed bool
}

func newNowPlaying(music *core.Core, dev bool) *nowPlayingLink {
	return &nowPlayingLink{l: nowplaying.New(npPlayer{music}, macos.New(), log.Printf),
		allowed: !dev || os.Getenv("GOOBMUSIC_NOWPLAYING") == "1"}
}

func (n *nowPlayingLink) Set(on bool) { n.l.Set(on && n.allowed) }

func (n *nowPlayingLink) Changed(what string) {
	if what == "state" || what == "queue" {
		n.l.Update()
	}
}

func (n *nowPlayingLink) Close() { n.l.Close() }

type npPlayer struct{ c *core.Core }

func (p npPlayer) Now() nowplaying.Now { return npNow(p.c.NowPlaying(), p.c.QueueLength()) }

// npNow maps the core's state to what the system is told.
func npNow(np core.NowPlaying, count int) nowplaying.Now {
	n := nowplaying.Now{Playback: np.Playback, Position: np.Position, PositionAt: time.UnixMilli(np.PositionAt),
		Rate: np.Rate, Duration: np.Duration, CanNext: np.CanNext, CanPrev: np.CanPrev, Index: np.Index, Count: count}
	if s := np.Song; s != nil {
		n.HasTrack = true
		n.Title, n.Artist, n.Album, n.CoverID = s.Title, s.Artist, s.Album, s.CoverArt
	}
	return n
}

func (p npPlayer) Play()            { p.c.Play() }
func (p npPlayer) Pause()           { p.c.Pause() }
func (p npPlayer) TogglePlay()      { p.c.TogglePlay() }
func (p npPlayer) Next()            { p.c.Next() }
func (p npPlayer) Previous()        { p.c.Previous() }
func (p npPlayer) Seek(pos float64) { p.c.Seek(pos) }

// Cover is the artwork's bytes (from the cache or the server through the core), never a URL.
func (p npPlayer) Cover(ctx context.Context, id string) ([]byte, error) {
	a, err := p.c.Artwork(ctx, id, 600)
	if err != nil {
		return nil, err
	}
	return a.Data, nil
}
