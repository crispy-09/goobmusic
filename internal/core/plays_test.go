//go:build goobdev

package core

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"goobmusic/internal/subsonic"
)

// fakePlays records what the core tells a PlayReporter (internal/scrobble in the app).
type fakePlays struct {
	active   atomic.Bool
	mu       sync.Mutex
	now      []string
	listened []string
}

func (f *fakePlays) Active() bool { return f.active.Load() }
func (f *fakePlays) NowPlaying(s subsonic.Song) {
	f.mu.Lock()
	f.now = append(f.now, s.ID)
	f.mu.Unlock()
}
func (f *fakePlays) Listened(s subsonic.Song, started time.Time) {
	f.mu.Lock()
	f.listened = append(f.listened, s.ID)
	f.mu.Unlock()
}
func (f *fakePlays) counts(id string) (now, listened int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.now {
		if x == id {
			now++
		}
	}
	for _, x := range f.listened {
		if x == id {
			listened++
		}
	}
	return
}

// playFor plays song (with the duration the server would report) and adds listening time in steps of 1.9 s (the
// ticker adds its own seconds as well), as if `seconds` of it had been heard.
func playFor(t *testing.T, f *fixture, song subsonic.Song, seconds float64) {
	t.Helper()
	if err := f.c.PlaySongs([]subsonic.Song{song}, 0); err != nil {
		t.Fatal(err)
	}
	waitState(t, f, 8*time.Second, func(s map[string]any) bool { return s["playback"] == "playing" && trackID(s) == song.ID })
	for heard := 0.0; heard < seconds; heard += 1.9 {
		f.c.countListening(1900 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // the reports go out on goroutines of their own
}

// The services hear of plays by the server report's rule, from the same place: one "now playing" and one listen
// per play of a song over 30 s heard for half its length; nothing counted for a skip or a short song; and
// nothing at all while the reporter isn't active. The server's own switch doesn't matter.
func TestPlaysFollowTheRule(t *testing.T) {
	f := setup(t)
	f.c.SetScrobble(false)
	plays := &fakePlays{}
	plays.active.Store(true)
	f.c.SetPlays(plays)
	songs := album(t, f.c, "al-1")

	long := songs[0]
	long.Duration = 40 // counted after 20 s heard
	playFor(t, f, long, 24)
	if now, l := plays.counts(long.ID); now != 1 || l != 1 {
		t.Errorf("a song heard past the half: now playing %d, listened %d; want 1 and 1", now, l)
	}
	for range 10 {
		f.c.countListening(1900 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if _, l := plays.counts(long.ID); l != 1 {
		t.Errorf("listening on counted the play %d times", l)
	}

	skipped := songs[1]
	skipped.Duration = 40
	playFor(t, f, skipped, 6)
	f.c.Next()
	time.Sleep(300 * time.Millisecond)
	if now, l := plays.counts(skipped.ID); now != 1 || l != 0 {
		t.Errorf("a skip: now playing %d, listened %d; want 1 and 0", now, l)
	}

	short := songs[2] // 24 s: never a listen
	playFor(t, f, short, 30)
	if now, l := plays.counts(short.ID); now != 1 || l != 0 {
		t.Errorf("a short song: now playing %d, listened %d; want 1 and 0", now, l)
	}

	plays.active.Store(false)
	quiet := songs[3]
	quiet.Duration = 40
	playFor(t, f, quiet, 30)
	if now, l := plays.counts(quiet.ID); now != 0 || l != 0 {
		t.Errorf("not active: now playing %d, listened %d; want none", now, l)
	}
}
