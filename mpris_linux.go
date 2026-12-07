//go:build linux

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"goobmusic/internal/core"
	"goobmusic/internal/mpris"

	"github.com/godbus/dbus/v5"
)

// mprisLink puts GoobMusic on the session bus as an MPRIS player while the "mpris" setting is on (Settings > Shown
// in; on by default), so media keys, playerctl and the desktop's panels see and control it.
type mprisLink struct {
	music    *core.Core
	settings *Settings
	name     string // org.mpris.MediaPlayer2.<name>
	artDir   string
	raise    func()
	quit     func()

	mu   sync.Mutex
	conn *dbus.Conn
	srv  *mpris.Server
}

// newMPRIS: inst is the development instance's name ("" for the installed app), so a development copy takes its
// own bus name beside the installed one.
func newMPRIS(music *core.Core, settings *Settings, inst string, raise, quit func()) *mprisLink {
	name := "goobmusic"
	if inst != "" {
		name += "_" + strings.ToLower(inst)
	}
	cache, err := os.UserCacheDir()
	art := ""
	if err == nil {
		art = filepath.Join(cache, "GoobMusic", "mpris")
		if inst != "" {
			art += "-" + strings.ToLower(inst)
		}
	}
	return &mprisLink{music: music, settings: settings, name: name, artDir: art, raise: raise, quit: quit}
}

// Set starts or stops the player on the bus.
func (m *mprisLink) Set(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !on {
		if m.srv != nil {
			m.srv.Close()
			m.conn.Close()
			m.srv, m.conn = nil, nil
		}
		return
	}
	if m.srv != nil {
		return
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("mpris: no session bus: %v", err)
		return
	}
	srv, err := mpris.Start(conn, mprisPlayer{m}, mpris.Options{Name: m.name, Identity: appName, DesktopEntry: "goobmusic",
		ArtDir: m.artDir, Logf: log.Printf})
	if err != nil {
		conn.Close()
		log.Printf("mpris: %v", err)
		return
	}
	m.conn, m.srv = conn, srv
}

// Changed passes the core's changes on.
func (m *mprisLink) Changed(what string) {
	if what != "state" && what != "queue" {
		return
	}
	m.mu.Lock()
	srv := m.srv
	m.mu.Unlock()
	if srv != nil {
		srv.Update()
	}
}

// Close takes the player off the bus (at quit).
func (m *mprisLink) Close() { m.Set(false) }

type mprisPlayer struct{ m *mprisLink }

func (p mprisPlayer) Now() mpris.Now {
	np := p.m.music.NowPlaying()
	n := mpris.Now{Status: "Stopped", Position: np.Position, PositionAt: time.UnixMilli(np.PositionAt), Rate: np.Rate,
		Volume: np.Volume, Shuffle: np.Shuffle, Loop: "None", CanNext: np.CanNext, CanPrev: np.CanPrev, Length: np.Duration}
	switch np.Playback {
	case "playing", "buffering":
		n.Status = "Playing"
	case "paused":
		n.Status = "Paused"
	}
	switch np.Repeat {
	case "all":
		n.Loop = "Playlist"
	case "one":
		n.Loop = "Track"
	}
	if s := np.Song; s != nil {
		n.HasTrack, n.TrackUID = true, np.UID
		n.Title, n.Artist, n.Album, n.AlbumArtist = s.Title, s.Artist, s.Album, s.AlbumArtist
		n.TrackNumber, n.CoverID = s.Track, s.CoverArt
	}
	if np.Playback == "buffering" {
		n.Rate = 0 // the position doesn't move while the song loads
	}
	return n
}

func (p mprisPlayer) Play()             { p.m.music.Play() }
func (p mprisPlayer) Pause()            { p.m.music.Pause() }
func (p mprisPlayer) PlayPause()        { p.m.music.TogglePlay() }
func (p mprisPlayer) Next()             { p.m.music.Next() }
func (p mprisPlayer) Previous()         { p.m.music.Previous() }
func (p mprisPlayer) Seek(s float64)    { p.m.music.Seek(s) }
func (p mprisPlayer) SetShuffle(b bool) { p.m.music.SetShuffle(b) }
func (p mprisPlayer) Raise()            { p.m.raise() }
func (p mprisPlayer) Quit()             { p.m.quit() }

// Stop pauses and goes back to the start of the song (GoobMusic has no stopped state of its own while a queue is
// loaded).
func (p mprisPlayer) Stop() {
	p.m.music.Pause()
	p.m.music.Seek(0)
}

// SetVolume goes through the setting, so the window's slider and the next start follow.
func (p mprisPlayer) SetVolume(v float64) { p.m.settings.Set("volume", v, "mpris") }

func (p mprisPlayer) SetLoop(l string) {
	switch l {
	case "Track":
		p.m.music.SetRepeat("one")
	case "Playlist":
		p.m.music.SetRepeat("all")
	default:
		p.m.music.SetRepeat("off")
	}
}

func (p mprisPlayer) Cover(ctx context.Context, id string) ([]byte, string, error) {
	a, err := p.m.music.Artwork(ctx, id, 600)
	if err != nil {
		return nil, "", err
	}
	return a.Data, a.Mime, nil
}
