//go:build linux

// Package mpris puts the player on the D-Bus session bus as an MPRIS player (org.mpris.MediaPlayer2 and
// org.mpris.MediaPlayer2.Player, https://specifications.freedesktop.org/mpris-spec/latest/), so desktop media keys,
// playerctl, panels and lock screens on Linux see and control it. Linux only.
//
// What it shows: the song's title, artist, album, album artist, track number, length and cover. The cover is a file
// written to ArtDir (only the current one is kept), never a server URL: those carry the login token.
package mpris

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
)

const (
	path       = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	rootIface  = "org.mpris.MediaPlayer2"
	playerIfce = "org.mpris.MediaPlayer2.Player"
	propsIface = "org.freedesktop.DBus.Properties"
	namePrefix = "org.mpris.MediaPlayer2."
	trackBase  = "/dev/goob/music/track/"
	noTrack    = dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")
)

// Now is the player's state as MPRIS needs it.
type Now struct {
	Status      string // Playing, Paused or Stopped
	HasTrack    bool
	TrackUID    uint64 // the queue entry: the same song twice in the queue has two
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	TrackNumber int
	CoverID     string
	Length      float64 // seconds
	Position    float64 // seconds, at PositionAt
	PositionAt  time.Time
	Rate        float64
	Volume      float64 // 0 to 1
	Shuffle     bool
	Loop        string // None, Track or Playlist
	CanNext     bool
	CanPrev     bool
}

// PositionNow is the position at t: it moves on at Rate while playing.
func (n Now) PositionNow(t time.Time) float64 {
	p := n.Position
	if n.Status == "Playing" && !n.PositionAt.IsZero() {
		p += t.Sub(n.PositionAt).Seconds() * n.Rate
	}
	if n.Length > 0 && p > n.Length {
		p = n.Length
	}
	return math.Max(p, 0)
}

// Player is what the bus controls.
type Player interface {
	Now() Now
	Play()
	Pause()
	PlayPause()
	Stop()
	Next()
	Previous()
	Seek(seconds float64) // to that position
	SetVolume(v float64)
	SetShuffle(on bool)
	SetLoop(loop string) // None, Track or Playlist
	Raise()              // shows the window
	Quit()
	// Cover is the artwork with that id, as image bytes and their MIME type.
	Cover(ctx context.Context, id string) ([]byte, string, error)
}

// Options are the player's names and where covers go.
type Options struct {
	Name         string // the bus name is org.mpris.MediaPlayer2.<Name>
	Identity     string // shown to people, e.g. "GoobMusic"
	DesktopEntry string // the .desktop file's name without the extension; empty if none
	ArtDir       string // a folder of this app's own (the cache); the current cover is written there
	Logf         func(format string, args ...any)
}

// Server is the player on the bus.
type Server struct {
	conn *dbus.Conn
	p    Player
	o    Options
	name string

	mu       sync.Mutex
	last     Now
	haveLast bool
	sent     map[string]dbus.Variant // the Player properties last announced (Position aside)
	art      string                  // the cover id written to artFile
	artFile  string
	artBusy  string // the cover id being fetched
	cancel   context.CancelFunc
	closed   bool
}

// Start exports the player on conn and takes its bus name: org.mpris.MediaPlayer2.<Name>, or, if another program
// holds that, org.mpris.MediaPlayer2.<Name>.instance<pid> as the specification suggests.
func Start(conn *dbus.Conn, p Player, o Options) (*Server, error) {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.Identity == "" {
		o.Identity = o.Name
	}
	s := &Server{conn: conn, p: p, o: o, sent: map[string]dbus.Variant{}}
	for _, e := range []struct {
		v     any
		iface string
	}{{root{s}, rootIface}, {player{s}, playerIfce}, {props{s}, propsIface}, {introspect.Introspectable(introspection), "org.freedesktop.DBus.Introspectable"}} {
		if err := conn.ExportWithMap(e.v, map[string]string{"SeekBy": "Seek"}, path, e.iface); err != nil {
			return nil, err
		}
	}
	for _, n := range []string{namePrefix + o.Name, namePrefix + o.Name + ".instance" + strconv.Itoa(os.Getpid())} {
		r, err := conn.RequestName(n, dbus.NameFlagDoNotQueue)
		if err != nil {
			s.unexport()
			return nil, err
		}
		if r == dbus.RequestNameReplyPrimaryOwner || r == dbus.RequestNameReplyAlreadyOwner {
			s.name = n
			break
		}
	}
	if s.name == "" {
		s.unexport()
		return nil, errors.New("mpris: the bus name is taken")
	}
	s.Update()
	return s, nil
}

// Name is the bus name held.
func (s *Server) Name() string { return s.name }

// Close gives up the bus name and removes the cover file. The connection stays open (it is the caller's).
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	f := s.artFile
	s.mu.Unlock()
	s.conn.ReleaseName(s.name)
	s.unexport()
	if f != "" {
		os.Remove(f)
	}
}

func (s *Server) unexport() {
	for _, i := range []string{rootIface, playerIfce, propsIface, "org.freedesktop.DBus.Introspectable"} {
		s.conn.Export(nil, path, i)
	}
}

// Update announces what changed since the last call (PropertiesChanged), and Seeked when the position jumped.
// Call it whenever the player's state changes.
func (s *Server) Update() {
	now := time.Now()
	n := s.p.Now()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	seeked := false
	if s.haveLast && s.last.HasTrack && n.HasTrack && s.last.TrackUID == n.TrackUID {
		seeked = math.Abs(n.PositionNow(now)-s.last.PositionNow(now)) > 1
	}
	s.last, s.haveLast = n, true
	s.fetchArtLocked(n)
	changed := s.diffLocked(n)
	s.mu.Unlock()
	if len(changed) > 0 {
		s.conn.Emit(path, propsIface+".PropertiesChanged", playerIfce, changed, []string{})
	}
	if seeked {
		s.conn.Emit(path, playerIfce+".Seeked", us(n.PositionNow(now)))
	}
}

// diffLocked is the Player properties that differ from those last announced, which it then remembers.
func (s *Server) diffLocked(n Now) map[string]dbus.Variant {
	all := s.playerPropsLocked(n)
	delete(all, "Position") // changes all the time: read, never announced (the specification says so)
	out := map[string]dbus.Variant{}
	for k, v := range all {
		if old, ok := s.sent[k]; !ok || !reflect.DeepEqual(old.Value(), v.Value()) {
			out[k] = v
			s.sent[k] = v
		}
	}
	return out
}

// fetchArtLocked writes the song's cover to ArtDir when the cover changed, then announces the new metadata.
func (s *Server) fetchArtLocked(n Now) {
	id := n.CoverID
	if !n.HasTrack {
		id = ""
	}
	if s.o.ArtDir == "" || id != "" && (id == s.art || id == s.artBusy) || id == "" && s.art == "" && s.artBusy == "" {
		return
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.artBusy = ""
	if id == "" {
		s.dropArtLocked()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	s.cancel, s.artBusy = cancel, id
	go func() {
		defer cancel()
		data, mime, err := s.p.Cover(ctx, id)
		var file string
		if err == nil {
			file, err = s.writeArt(id, data, mime)
		}
		s.mu.Lock()
		if s.closed || s.artBusy != id {
			s.mu.Unlock()
			if file != "" {
				os.Remove(file)
			}
			return
		}
		s.artBusy = ""
		if err != nil {
			s.o.Logf("mpris: no cover for the song: %v", err)
			s.dropArtLocked()
			s.art = id // don't try again for this cover
		} else {
			if s.artFile != "" && s.artFile != file {
				os.Remove(s.artFile)
			}
			s.art, s.artFile = id, file
		}
		s.mu.Unlock()
		s.Update()
	}()
}

func (s *Server) dropArtLocked() {
	if s.artFile != "" {
		os.Remove(s.artFile)
	}
	s.art, s.artFile = "", ""
}

// writeArt writes the cover under a name made from its id (letters and digits only), so ids can't climb out of the
// folder.
func (s *Server) writeArt(id string, data []byte, mime string) (string, error) {
	if err := os.MkdirAll(s.o.ArtDir, 0o700); err != nil {
		return "", err
	}
	ext := ".img"
	switch mime {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	}
	safe := []rune{}
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			safe = append(safe, r)
		}
	}
	if len(safe) > 64 {
		safe = safe[:64]
	}
	f, err := os.CreateTemp(s.o.ArtDir, "cover-"+string(safe)+"-*"+ext)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), f.Close()
}

func us(seconds float64) int64 { return int64(math.Round(seconds * 1e6)) }

func trackID(uid uint64) dbus.ObjectPath {
	return dbus.ObjectPath(trackBase + strconv.FormatUint(uid, 10))
}

func (s *Server) metadataLocked(n Now) map[string]dbus.Variant {
	if !n.HasTrack {
		return map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(noTrack)}
	}
	m := map[string]dbus.Variant{
		"mpris:trackid": dbus.MakeVariant(trackID(n.TrackUID)),
		"xesam:title":   dbus.MakeVariant(n.Title),
	}
	if n.Length > 0 {
		m["mpris:length"] = dbus.MakeVariant(us(n.Length))
	}
	if n.Artist != "" {
		m["xesam:artist"] = dbus.MakeVariant([]string{n.Artist})
	}
	if n.AlbumArtist != "" {
		m["xesam:albumArtist"] = dbus.MakeVariant([]string{n.AlbumArtist})
	}
	if n.Album != "" {
		m["xesam:album"] = dbus.MakeVariant(n.Album)
	}
	if n.TrackNumber > 0 {
		m["xesam:trackNumber"] = dbus.MakeVariant(int32(n.TrackNumber))
	}
	if s.artFile != "" && s.art == n.CoverID {
		m["mpris:artUrl"] = dbus.MakeVariant("file://" + filepath.ToSlash(s.artFile))
	}
	return m
}

func (s *Server) playerPropsLocked(n Now) map[string]dbus.Variant {
	status := n.Status
	if status == "" || !n.HasTrack {
		status = "Stopped"
	}
	loop := n.Loop
	if loop == "" {
		loop = "None"
	}
	rate := n.Rate
	if rate <= 0 {
		rate = 1
	}
	return map[string]dbus.Variant{
		"PlaybackStatus": dbus.MakeVariant(status),
		"LoopStatus":     dbus.MakeVariant(loop),
		"Rate":           dbus.MakeVariant(rate),
		"Shuffle":        dbus.MakeVariant(n.Shuffle),
		"Metadata":       dbus.MakeVariant(s.metadataLocked(n)),
		"Volume":         dbus.MakeVariant(n.Volume),
		"Position":       dbus.MakeVariant(us(n.PositionNow(time.Now()))),
		"MinimumRate":    dbus.MakeVariant(rate),
		"MaximumRate":    dbus.MakeVariant(rate),
		"CanGoNext":      dbus.MakeVariant(n.HasTrack && n.CanNext),
		"CanGoPrevious":  dbus.MakeVariant(n.HasTrack && n.CanPrev),
		"CanPlay":        dbus.MakeVariant(n.HasTrack),
		"CanPause":       dbus.MakeVariant(n.HasTrack),
		"CanSeek":        dbus.MakeVariant(n.HasTrack && n.Length > 0),
		"CanControl":     dbus.MakeVariant(true),
	}
}

func (s *Server) rootProps() map[string]dbus.Variant {
	m := map[string]dbus.Variant{
		"CanQuit":             dbus.MakeVariant(true),
		"CanRaise":            dbus.MakeVariant(true),
		"CanSetFullscreen":    dbus.MakeVariant(false),
		"Fullscreen":          dbus.MakeVariant(false),
		"HasTrackList":        dbus.MakeVariant(false),
		"Identity":            dbus.MakeVariant(s.o.Identity),
		"SupportedUriSchemes": dbus.MakeVariant([]string{}),
		"SupportedMimeTypes":  dbus.MakeVariant([]string{}),
	}
	if s.o.DesktopEntry != "" {
		m["DesktopEntry"] = dbus.MakeVariant(s.o.DesktopEntry)
	}
	return m
}

func (s *Server) props(iface string) (map[string]dbus.Variant, *dbus.Error) {
	switch iface {
	case rootIface:
		return s.rootProps(), nil
	case playerIfce:
		n := s.p.Now()
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.playerPropsLocked(n), nil
	}
	return nil, dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", []any{"No such interface: " + iface})
}

// --- the exported objects ---

type root struct{ s *Server }

func (r root) Raise() *dbus.Error { r.s.p.Raise(); return nil }
func (r root) Quit() *dbus.Error  { go r.s.p.Quit(); return nil }

type player struct{ s *Server }

func (p player) Play() *dbus.Error      { p.s.p.Play(); return nil }
func (p player) Pause() *dbus.Error     { p.s.p.Pause(); return nil }
func (p player) PlayPause() *dbus.Error { p.s.p.PlayPause(); return nil }
func (p player) Stop() *dbus.Error      { p.s.p.Stop(); return nil }
func (p player) Next() *dbus.Error      { p.s.p.Next(); return nil }
func (p player) Previous() *dbus.Error  { p.s.p.Previous(); return nil }

// SeekBy is the D-Bus method Seek (named so as not to look like io.Seeker): it moves by offset microseconds; past
// the end it goes to the next song, before the start to the start.
func (p player) SeekBy(offset int64) *dbus.Error {
	n := p.s.p.Now()
	if !n.HasTrack || n.Length <= 0 {
		return nil
	}
	to := n.PositionNow(time.Now()) + float64(offset)/1e6
	if to >= n.Length {
		if n.CanNext {
			p.s.p.Next()
		}
		return nil
	}
	p.s.p.Seek(math.Max(to, 0))
	return nil
}

// SetPosition goes to position microseconds, if trackID is still the song playing.
func (p player) SetPosition(track dbus.ObjectPath, position int64) *dbus.Error {
	n := p.s.p.Now()
	if !n.HasTrack || track != trackID(n.TrackUID) || position < 0 || float64(position)/1e6 > n.Length {
		return nil
	}
	p.s.p.Seek(float64(position) / 1e6)
	return nil
}

func (p player) OpenUri(string) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.NotSupported", []any{"GoobMusic doesn't open addresses"})
}

type props struct{ s *Server }

func (p props) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	all, err := p.s.props(iface)
	if err != nil {
		return dbus.Variant{}, err
	}
	v, ok := all[name]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{"No such property: " + name})
	}
	return v, nil
}

func (p props) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) { return p.s.props(iface) }

func (p props) Set(iface, name string, v dbus.Variant) *dbus.Error {
	bad := dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{fmt.Sprintf("%s can't be set to that", name)})
	if iface != playerIfce {
		if iface == rootIface && name == "Fullscreen" {
			return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{"Fullscreen is read-only"})
		}
		return bad
	}
	switch name {
	case "Volume":
		f, ok := v.Value().(float64)
		if !ok {
			return bad
		}
		p.s.p.SetVolume(math.Min(math.Max(f, 0), 1))
	case "Shuffle":
		b, ok := v.Value().(bool)
		if !ok {
			return bad
		}
		p.s.p.SetShuffle(b)
	case "LoopStatus":
		l, ok := v.Value().(string)
		if !ok || l != "None" && l != "Track" && l != "Playlist" {
			return bad
		}
		p.s.p.SetLoop(l)
	case "Rate":
		// one speed only (MinimumRate = MaximumRate): accepted and ignored, as the specification allows
		if _, ok := v.Value().(float64); !ok {
			return bad
		}
	default:
		return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name + " is read-only"})
	}
	return nil
}

const introspection = `<node>
 <interface name="org.freedesktop.DBus.Introspectable">
  <method name="Introspect"><arg name="data" type="s" direction="out"/></method>
 </interface>
 <interface name="org.freedesktop.DBus.Properties">
  <method name="Get"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method>
  <method name="GetAll"><arg name="interface" type="s" direction="in"/><arg name="props" type="a{sv}" direction="out"/></method>
  <method name="Set"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="in"/></method>
  <signal name="PropertiesChanged"><arg name="interface" type="s"/><arg name="changed" type="a{sv}"/><arg name="invalidated" type="as"/></signal>
 </interface>
 <interface name="org.mpris.MediaPlayer2">
  <method name="Raise"/>
  <method name="Quit"/>
  <property name="CanQuit" type="b" access="read"/>
  <property name="CanRaise" type="b" access="read"/>
  <property name="CanSetFullscreen" type="b" access="read"/>
  <property name="Fullscreen" type="b" access="readwrite"/>
  <property name="HasTrackList" type="b" access="read"/>
  <property name="Identity" type="s" access="read"/>
  <property name="DesktopEntry" type="s" access="read"/>
  <property name="SupportedUriSchemes" type="as" access="read"/>
  <property name="SupportedMimeTypes" type="as" access="read"/>
 </interface>
 <interface name="org.mpris.MediaPlayer2.Player">
  <method name="Next"/>
  <method name="Previous"/>
  <method name="Pause"/>
  <method name="PlayPause"/>
  <method name="Stop"/>
  <method name="Play"/>
  <method name="Seek"><arg name="Offset" type="x" direction="in"/></method>
  <method name="SetPosition"><arg name="TrackId" type="o" direction="in"/><arg name="Position" type="x" direction="in"/></method>
  <method name="OpenUri"><arg name="Uri" type="s" direction="in"/></method>
  <signal name="Seeked"><arg name="Position" type="x"/></signal>
  <property name="PlaybackStatus" type="s" access="read"/>
  <property name="LoopStatus" type="s" access="readwrite"/>
  <property name="Rate" type="d" access="readwrite"/>
  <property name="Shuffle" type="b" access="readwrite"/>
  <property name="Metadata" type="a{sv}" access="read"/>
  <property name="Volume" type="d" access="readwrite"/>
  <property name="Position" type="x" access="read"/>
  <property name="MinimumRate" type="d" access="read"/>
  <property name="MaximumRate" type="d" access="read"/>
  <property name="CanGoNext" type="b" access="read"/>
  <property name="CanGoPrevious" type="b" access="read"/>
  <property name="CanPlay" type="b" access="read"/>
  <property name="CanPause" type="b" access="read"/>
  <property name="CanSeek" type="b" access="read"/>
  <property name="CanControl" type="b" access="read"/>
 </interface>
</node>`
