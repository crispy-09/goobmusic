//go:build linux

package mpris

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// privateBus starts a dbus-daemon of the test's own (no service activation, nothing of the user's session bus)
// and returns its address. Skips when dbus-daemon isn't installed.
func privateBus(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon isn't installed")
	}
	dir := t.TempDir()
	sock := filepath.Join(dir, "bus")
	conf := filepath.Join(dir, "bus.conf")
	os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:path=`+sock+`</listen>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy>
</busconfig>`), 0o600)
	cmd := exec.Command(bin, "--config-file="+conf, "--nofork", "--nopidfile")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	addr := "unix:path=" + sock
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(sock); err == nil {
			return addr
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the private bus didn't start")
	return ""
}

func connect(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

type fake struct {
	mu    sync.Mutex
	now   Now
	calls []string
}

func (f *fake) Now() Now { f.mu.Lock(); defer f.mu.Unlock(); return f.now }
func (f *fake) set(fn func(*Now)) {
	f.mu.Lock()
	fn(&f.now)
	f.mu.Unlock()
}
func (f *fake) call(s string)       { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fake) Play()               { f.call("play") }
func (f *fake) Pause()              { f.call("pause") }
func (f *fake) PlayPause()          { f.call("playpause") }
func (f *fake) Stop()               { f.call("stop") }
func (f *fake) Next()               { f.call("next") }
func (f *fake) Previous()           { f.call("previous") }
func (f *fake) Raise()              { f.call("raise") }
func (f *fake) Quit()               { f.call("quit") }
func (f *fake) Seek(s float64)      { f.call(fmt.Sprint("seek ", s)) }
func (f *fake) SetVolume(v float64) { f.call(fmt.Sprint("volume ", v)) }
func (f *fake) SetShuffle(on bool) {
	if on {
		f.call("shuffle on")
	} else {
		f.call("shuffle off")
	}
}
func (f *fake) SetLoop(l string) { f.call("loop " + l) }
func (f *fake) Cover(ctx context.Context, id string) ([]byte, string, error) {
	return []byte("\x89PNG cover " + id), "image/png", nil
}
func (f *fake) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func song() Now {
	return Now{Status: "Playing", HasTrack: true, TrackUID: 7, Title: "Song", Artist: "Artist", Album: "Album",
		AlbumArtist: "Artist", TrackNumber: 3, CoverID: "al-1", Length: 200, Position: 10, PositionAt: time.Now(),
		Rate: 1, Volume: 0.5, Loop: "None", CanNext: true, CanPrev: true}
}

func start(t *testing.T, addr string, f *fake) (*Server, string) {
	t.Helper()
	art := t.TempDir()
	s, err := Start(connect(t, addr), f, Options{Name: "goobtest", Identity: "GoobMusic", DesktopEntry: "goobmusic", ArtDir: art})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, art
}

func get(t *testing.T, c *dbus.Conn, dest, iface, prop string) any {
	t.Helper()
	var v dbus.Variant
	if err := c.Object(dest, path).Call(propsIface+".Get", 0, iface, prop).Store(&v); err != nil {
		t.Fatalf("Get %s: %v", prop, err)
	}
	return v.Value()
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for " + what)
}

func TestPropertiesAndCover(t *testing.T) {
	addr := privateBus(t)
	f := &fake{now: song()}
	s, art := start(t, addr, f)
	if s.Name() != "org.mpris.MediaPlayer2.goobtest" {
		t.Fatalf("name %q", s.Name())
	}
	c := connect(t, addr)
	if got := get(t, c, s.Name(), rootIface, "Identity"); got != "GoobMusic" {
		t.Fatalf("Identity %v", got)
	}
	if got := get(t, c, s.Name(), rootIface, "CanQuit"); got != true {
		t.Fatalf("CanQuit %v", got)
	}
	if got := get(t, c, s.Name(), playerIfce, "PlaybackStatus"); got != "Playing" {
		t.Fatalf("PlaybackStatus %v", got)
	}
	if pos := get(t, c, s.Name(), playerIfce, "Position").(int64); pos < 10e6 || pos > 12e6 {
		t.Fatalf("Position %d", pos)
	}
	var md map[string]dbus.Variant
	waitFor(t, "the cover", func() bool {
		md = get(t, c, s.Name(), playerIfce, "Metadata").(map[string]dbus.Variant)
		_, ok := md["mpris:artUrl"]
		return ok
	})
	if md["xesam:title"].Value() != "Song" || md["mpris:length"].Value() != int64(200e6) ||
		md["mpris:trackid"].Value() != dbus.ObjectPath("/dev/goob/music/track/7") ||
		md["xesam:artist"].Value().([]string)[0] != "Artist" || md["xesam:trackNumber"].Value() != int32(3) {
		t.Fatalf("metadata %v", md)
	}
	u := md["mpris:artUrl"].Value().(string)
	file := strings.TrimPrefix(u, "file://")
	if !strings.HasPrefix(u, "file://") || filepath.Dir(file) != art || !strings.HasSuffix(file, ".png") {
		t.Fatalf("artUrl %q not a file in %s", u, art)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "al-1") {
		t.Fatalf("cover file: %v", err)
	}

	// a new cover replaces the file: only the current one is kept
	f.set(func(n *Now) { n.TrackUID, n.CoverID = 8, "al-2" })
	s.Update()
	waitFor(t, "the second cover", func() bool {
		md = get(t, c, s.Name(), playerIfce, "Metadata").(map[string]dbus.Variant)
		v, ok := md["mpris:artUrl"]
		return ok && strings.Contains(v.Value().(string), "al-2")
	})
	if entries, _ := os.ReadDir(art); len(entries) != 1 {
		t.Fatalf("%d files in the cover folder, want 1", len(entries))
	}

	// nothing playing: no track, Stopped, no cover
	f.set(func(n *Now) { *n = Now{Volume: 0.5} })
	s.Update()
	if got := get(t, c, s.Name(), playerIfce, "PlaybackStatus"); got != "Stopped" {
		t.Fatalf("PlaybackStatus %v", got)
	}
	md = get(t, c, s.Name(), playerIfce, "Metadata").(map[string]dbus.Variant)
	if md["mpris:trackid"].Value() != noTrack || len(md) != 1 {
		t.Fatalf("metadata without a song %v", md)
	}
	if entries, _ := os.ReadDir(art); len(entries) != 0 {
		t.Fatalf("%d files left in the cover folder", len(entries))
	}
}

func TestMethodsAndSet(t *testing.T) {
	addr := privateBus(t)
	f := &fake{now: song()}
	s, _ := start(t, addr, f)
	c := connect(t, addr)
	o := c.Object(s.Name(), path)
	for _, m := range []string{"Play", "Pause", "PlayPause", "Stop", "Next", "Previous"} {
		if err := o.Call(playerIfce+"."+m, 0).Err; err != nil {
			t.Fatal(m, err)
		}
	}
	if err := o.Call(rootIface+".Raise", 0).Err; err != nil {
		t.Fatal(err)
	}
	o.Call(playerIfce+".SetPosition", 0, dbus.ObjectPath("/dev/goob/music/track/7"), int64(42e6))
	o.Call(playerIfce+".SetPosition", 0, dbus.ObjectPath("/dev/goob/music/track/99"), int64(5e6)) // not the song: ignored
	f.set(func(n *Now) { n.Status, n.Position = "Paused", 100 })
	o.Call(playerIfce+".Seek", 0, int64(-30e6))
	o.Call(playerIfce+".Seek", 0, int64(500e6)) // past the end: next song
	o.Call(propsIface+".Set", 0, playerIfce, "Volume", dbus.MakeVariant(0.25))
	o.Call(propsIface+".Set", 0, playerIfce, "Volume", dbus.MakeVariant(3.0))
	o.Call(propsIface+".Set", 0, playerIfce, "Shuffle", dbus.MakeVariant(true))
	o.Call(propsIface+".Set", 0, playerIfce, "LoopStatus", dbus.MakeVariant("Playlist"))
	if err := o.Call(propsIface+".Set", 0, playerIfce, "LoopStatus", dbus.MakeVariant("Sometimes")).Err; err == nil {
		t.Fatal("a bad LoopStatus was accepted")
	}
	if err := o.Call(propsIface+".Set", 0, playerIfce, "PlaybackStatus", dbus.MakeVariant("Playing")).Err; err == nil {
		t.Fatal("PlaybackStatus was writable")
	}
	if err := o.Call(playerIfce+".OpenUri", 0, "http://example.com/a.mp3").Err; err == nil {
		t.Fatal("OpenUri was accepted")
	}
	o.Call(rootIface+".Quit", 0)
	waitFor(t, "quit", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) >= 15 })
	got := strings.Join(f.took(), ", ")
	want := "play, pause, playpause, stop, next, previous, raise, seek 42, seek 70, next, volume 0.25, volume 1, shuffle on, loop Playlist, quit"
	if got != want {
		t.Fatalf("calls\n got %s\nwant %s", got, want)
	}
}

func TestSignals(t *testing.T) {
	addr := privateBus(t)
	f := &fake{now: song()}
	s, _ := start(t, addr, f)
	c := connect(t, addr)
	if err := c.AddMatchSignal(dbus.WithMatchObjectPath(path)); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *dbus.Signal, 32)
	c.Signal(ch)
	next := func(name string) *dbus.Signal {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for {
			select {
			case sig := <-ch:
				if sig.Name == name {
					return sig
				}
			case <-timeout:
				t.Fatal("no " + name)
			}
		}
	}
	for len(ch) > 0 {
		<-ch
	}
	f.set(func(n *Now) { n.Status, n.Position, n.PositionAt = "Paused", n.PositionNow(time.Now()), time.Now() })
	s.Update()
	sig := next(propsIface + ".PropertiesChanged")
	changed := sig.Body[1].(map[string]dbus.Variant)
	if changed["PlaybackStatus"].Value() != "Paused" {
		t.Fatalf("changed %v", changed)
	}
	if _, ok := changed["Metadata"]; ok {
		t.Fatalf("Metadata announced though it didn't change: %v", changed)
	}
	if _, ok := changed["Position"]; ok {
		t.Fatal("Position announced")
	}
	// a jump in the same song: Seeked with the new position
	f.set(func(n *Now) { n.Position = 150 })
	s.Update()
	sig = next(playerIfce + ".Seeked")
	if sig.Body[0].(int64) != 150e6 {
		t.Fatalf("Seeked %v", sig.Body)
	}
	// a new song: no Seeked, new Metadata
	f.set(func(n *Now) { n.TrackUID, n.Title, n.Position = 9, "Other", 0 })
	s.Update()
	sig = next(propsIface + ".PropertiesChanged")
	if md, ok := sig.Body[1].(map[string]dbus.Variant)["Metadata"]; !ok || md.Value().(map[string]dbus.Variant)["xesam:title"].Value() != "Other" {
		t.Fatalf("changed %v", sig.Body[1])
	}
	select {
	case sig := <-ch:
		if sig.Name == playerIfce+".Seeked" {
			t.Fatal("Seeked on a new song")
		}
	case <-time.After(200 * time.Millisecond):
	}
}

func TestNameTakenAndClose(t *testing.T) {
	addr := privateBus(t)
	a, _ := start(t, addr, &fake{now: song()})
	b, artB := start(t, addr, &fake{now: song()})
	if !strings.HasPrefix(b.Name(), "org.mpris.MediaPlayer2.goobtest.instance") {
		t.Fatalf("second name %q", b.Name())
	}
	c := connect(t, addr)
	waitFor(t, "the cover", func() bool { e, _ := os.ReadDir(artB); return len(e) == 1 })
	b.Close()
	var has bool
	c.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, b.Name()).Store(&has)
	if has {
		t.Fatal("name still held after Close")
	}
	if e, _ := os.ReadDir(artB); len(e) != 0 {
		t.Fatal("cover left after Close")
	}
	c.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, a.Name()).Store(&has)
	if !has {
		t.Fatal("first name lost")
	}
}
