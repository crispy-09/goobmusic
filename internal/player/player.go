package player

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options set up the player.
type Options struct {
	// AudioOutput is mpv's `ao`: "" for the system's default output, "null" for none (tests), "pcm" to write the
	// output to PCMFile (gapless measurements).
	AudioOutput string
	PCMFile     string
	Volume      float64 // 0 to 1
	Gapless     bool
	UserAgent   string
	// Extra are further mpv options (tests: a fixed output format).
	Extra map[string]string
}

// Entry is something to play: the queue item's uid and where to read it.
type Entry struct {
	UID uint64
	URL string
	// FastSeek: a FLAC stream, opened and sought with the file's seek table (one request to the server) instead of
	// ffmpeg's default binary search (several, each a new connection). Only for FLAC: for other formats ffmpeg's
	// fast seeking guesses and the position would be off.
	FastSeek bool
}

// fileOptions are an entry's per-file mpv options, with start when it is above 0.
func fileOptions(e Entry, start float64) string {
	var opts []string
	if start > 0 {
		opts = append(opts, "start="+strconv.FormatFloat(start, 'f', 3, 64))
	}
	if e.FastSeek {
		opts = append(opts, "demuxer-lavf-o=fflags=+fastseek")
	}
	return strings.Join(opts, ",")
}

// EventKind says what happened.
type EventKind int

const (
	// Started: an entry became the one playing (loaded, or reached gaplessly from the one before).
	Started EventKind = iota
	// Ended: an entry finished (Err set when it couldn't be played).
	Ended
	// Idle: nothing is loaded any more (the last entry ended).
	Idle
	// Changed: the status changed (pause, seek, buffering, duration, volume, rate, a corrected clock).
	Changed
	// Opened: the entry that Started is open and its audio is starting (mpv's first playback-restart for it).
	// Only from here is an entry known to be playable.
	Opened
)

// Event is sent to the owner, on the player's own goroutine. Don't block in the handler.
type Event struct {
	Kind EventKind
	UID  uint64
	EOF  bool
	Err  string
	// Pos is how far an Ended entry had played (seconds); with Duration, a stream cut short by the network shows as
	// an EOF well before the end.
	Pos      float64
	Duration float64
}

// Status is the player's state. Position was the position at PositionAt; while playing (not Paused, not
// Buffering) it moves on at Rate.
type Status struct {
	UID        uint64
	Loaded     bool
	Opening    bool // the file is still being opened: Position is where it will start
	Paused     bool
	Buffering  bool
	Position   float64
	PositionAt time.Time
	Duration   float64
	Rate       float64
	Volume     float64
}

// PositionNow is the position computed from the anchor.
func (s Status) PositionNow(now time.Time) float64 {
	p := s.Position
	if s.Loaded && !s.Paused && !s.Buffering {
		p += now.Sub(s.PositionAt).Seconds() * s.Rate
	}
	if s.Duration > 0 {
		p = math.Min(p, s.Duration)
	}
	return math.Max(0, p)
}

// Player is one mpv instance.
type Player struct {
	m       *mpv
	onEvent func(Event)

	mu       sync.Mutex
	st       Status
	entries  map[int64]uint64 // mpv playlist entry id → queue uid
	curEntry int64
	loading  bool              // between start-file and playback-restart
	opened   bool              // the current entry had its first playback-restart
	cacheW   bool              // paused-for-cache
	pending  *float64          // a seek asked for while the file was still opening (mpv drops those)
	starts   map[int64]float64 // where entries loaded with a start position begin
	quit     chan struct{}
	done     chan struct{}
	closing  bool           // guarded by mu: no new calls into mpv
	calls    sync.WaitGroup // calls into mpv from outside the event loop, which Close waits for
	resync   *time.Timer
	// Drift is the largest correction the clock check has made (seconds), for measurements.
	maxCorrection float64
	lv            levels
}

// New starts mpv with no video, no terminal, no scripts and no config files of the user's.
func New(o Options, onEvent func(Event)) (*Player, error) {
	m, err := newMPV()
	if err != nil {
		return nil, err
	}
	if o.UserAgent == "" {
		o.UserAgent = "GoobMusic/0.1"
	}
	gapless := "no"
	if o.Gapless {
		gapless = "yes"
	}
	opts := [][2]string{
		{"config", "no"}, {"load-scripts", "no"}, {"ytdl", "no"}, {"terminal", "no"}, {"msg-level", "all=no"},
		{"video", "no"}, {"audio-display", "no"}, {"input-default-bindings", "no"}, {"input-vo-keyboard", "no"},
		{"idle", "yes"}, {"keep-open", "no"}, {"gapless-audio", gapless}, {"prefetch-playlist", "yes"},
		{"cache", "yes"}, {"demuxer-max-bytes", "64MiB"}, {"audio-client-name", "GoobMusic"},
		{"user-agent", o.UserAgent}, {"volume", strconv.FormatFloat(clamp01(o.Volume)*100, 'f', 1, 64)},
		{"volume-max", "100"}, {"replaygain", "no"}, {"resume-playback", "no"}, {"save-position-on-quit", "no"},
		// mpv's built-in Lua scripts (console, stats, menus...) are for its own window: none of them is needed, and
		// LuaJIT's JIT is refused under macOS's hardened runtime (the process is killed). Older libmpv versions
		// lack some of these options; that is fine (see optional below).
		{"osc", "no"}, {"load-console", "no"}, {"load-osd-console", "no"}, {"load-stats-overlay", "no"},
		{"load-auto-profiles", "no"}, {"load-select", "no"}, {"load-commands", "no"}, {"load-positioning", "no"},
		{"load-context-menu", "no"},
	}
	optional := map[string]bool{"audio-client-name": true, "msg-level": true, "osc": true, "load-console": true,
		"load-osd-console": true, "load-stats-overlay": true, "load-auto-profiles": true, "load-select": true,
		"load-commands": true, "load-positioning": true, "load-context-menu": true}
	switch o.AudioOutput {
	case "":
	case "pcm":
		opts = append(opts, [2]string{"ao", "pcm"}, [2]string{"ao-pcm-file", o.PCMFile}, [2]string{"ao-pcm-waveheader", "yes"})
	default:
		opts = append(opts, [2]string{"ao", o.AudioOutput})
	}
	for k, v := range o.Extra {
		opts = append(opts, [2]string{k, v})
	}
	for _, kv := range opts {
		if err := m.setOption(kv[0], kv[1]); err != nil && !optional[kv[0]] {
			m.destroy()
			return nil, err
		}
	}
	if err := m.initialize(); err != nil {
		m.destroy()
		return nil, fmt.Errorf("mpv: %w", err)
	}
	p := &Player{m: m, onEvent: onEvent, entries: map[int64]uint64{}, starts: map[int64]float64{}, quit: make(chan struct{}), done: make(chan struct{}),
		st: Status{Rate: 1, Volume: clamp01(o.Volume), Paused: true, PositionAt: time.Now()}}
	m.observe(1, "pause", fmtFlag)
	m.observe(2, "paused-for-cache", fmtFlag)
	m.observe(3, "duration", fmtDouble)
	m.observe(4, "speed", fmtDouble)
	m.observe(5, "volume", fmtDouble)
	go p.loop()
	go p.clockCheck()
	return p, nil
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// begin starts a call into mpv from outside the event loop; false once the player is closing.
func (p *Player) begin() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closing {
		return false
	}
	p.calls.Add(1)
	return true
}

var errClosed = errors.New("the player is closed")

// with runs f (which calls into mpv) unless the player is closing.
func (p *Player) with(f func() error) error {
	if !p.begin() {
		return errClosed
	}
	defer p.calls.Done()
	return f()
}

// Close stops mpv and waits for its goroutines and for every call into it to finish.
func (p *Player) Close() {
	p.mu.Lock()
	if p.closing {
		p.mu.Unlock()
		return
	}
	p.closing = true
	if p.resync != nil {
		p.resync.Stop()
	}
	p.mu.Unlock()
	close(p.quit)
	p.calls.Wait()
	p.m.command("quit")
	p.m.wakeup()
	<-p.done
	p.m.destroy()
	p.closeLevels()
}

// Status is the current status.
func (p *Player) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.st
	s.Buffering = s.Loaded && (p.loading || p.cacheW)
	s.Opening = s.Loaded && p.loading
	return s
}

// MaxCorrection is the largest clock correction made since start (seconds).
func (p *Player) MaxCorrection() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.maxCorrection
}

// Load replaces what is loaded with cur (and next after it, for gapless), starting at start seconds.
// The player's lock is held from the command until the new entries are mapped to their uids, so the event loop
// (which takes the lock on start-file) never sees an entry it can't name.
func (p *Player) Load(cur Entry, next *Entry, start float64, paused bool) error {
	if !p.begin() {
		return errClosed
	}
	defer p.calls.Done()
	p.m.setFlag("pause", paused)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.st.Paused = paused
	args := []string{"loadfile", cur.URL, "replace"}
	if o := fileOptions(cur, start); o != "" {
		args = append(args, "-1", o)
	}
	if err := p.m.command(args...); err != nil {
		return err
	}
	p.pruneLocked()
	if err := p.registerLocked(cur.UID); err != nil {
		return err
	}
	if start > 0 {
		for id, uid := range p.entries {
			if uid == cur.UID && id > p.curEntry {
				p.starts[id] = start
			}
		}
	}
	return p.appendNextLocked(next)
}

// registerLocked maps the playlist's last entry to uid.
func (p *Player) registerLocked(uid uint64) error {
	n, err := p.m.getInt("playlist-count")
	if err != nil || n < 1 {
		return errors.New("mpv's playlist is empty")
	}
	id, err := p.m.getInt("playlist/" + strconv.FormatInt(n-1, 10) + "/id")
	if err != nil {
		return err
	}
	p.entries[id] = uid
	return nil
}

// pruneLocked forgets the mappings of entries no longer in mpv's playlist (removed ones never start). The entry
// being played or opened is always in the playlist, so its mapping stays even if its start-file isn't handled yet.
func (p *Player) pruneLocked() {
	n, err := p.m.getInt("playlist-count")
	if err != nil {
		return
	}
	live := map[int64]bool{p.curEntry: true}
	for i := int64(0); i < n; i++ {
		if id, err := p.m.getInt("playlist/" + strconv.FormatInt(i, 10) + "/id"); err == nil {
			live[id] = true
		}
	}
	for id := range p.entries {
		if !live[id] {
			delete(p.entries, id)
		}
	}
	for id := range p.starts {
		if !live[id] {
			delete(p.starts, id)
		}
	}
}

// Entries is how many playlist entries are mapped (for tests: it stays small however often SetNext runs).
func (p *Player) Entries() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries) + len(p.starts)
}

func (p *Player) appendNextLocked(next *Entry) error {
	if next == nil {
		return nil
	}
	args := []string{"loadfile", next.URL, "append"}
	if o := fileOptions(*next, 0); o != "" {
		args = append(args, "-1", o)
	}
	if err := p.m.command(args...); err != nil {
		return err
	}
	return p.registerLocked(next.UID)
}

// SetNext replaces what plays after the current entry (nil: nothing, playback stops at its end).
func (p *Player) SetNext(next *Entry) error {
	if !p.begin() {
		return errClosed
	}
	defer p.calls.Done()
	p.mu.Lock()
	defer p.mu.Unlock()
	// playlist-clear keeps the entry playing and removes the rest
	if err := p.m.command("playlist-clear"); err != nil {
		return err
	}
	p.pruneLocked()
	return p.appendNextLocked(next)
}

// Play resumes.
func (p *Player) Play() error { return p.with(func() error { return p.m.setFlag("pause", false) }) }

// Pause pauses.
func (p *Player) Pause() error { return p.with(func() error { return p.m.setFlag("pause", true) }) }

// Seek moves to pos seconds, exactly (not to the nearest key frame), so what plays matches the lyrics' times.
func (p *Player) Seek(pos float64) error {
	if !p.begin() {
		return errClosed
	}
	defer p.calls.Done()
	pos = math.Max(0, pos)
	p.mu.Lock()
	p.st.Position = pos // until mpv says where it landed
	p.st.PositionAt = time.Now()
	if p.loading {
		p.pending = &pos
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	return p.m.command("seek", strconv.FormatFloat(pos, 'f', 3, 64), "absolute+exact")
}

// SetVolume sets the volume, 0 to 1.
func (p *Player) SetVolume(v float64) error {
	return p.with(func() error { return p.m.setDouble("volume", clamp01(v)*100) })
}

// SetRate sets the speed (pitch kept).
func (p *Player) SetRate(r float64) error {
	return p.with(func() error { return p.m.setDouble("speed", math.Max(0.25, math.Min(4, r))) })
}

// Stop unloads everything. Entries mpv may still announce afterwards (one it had already moved on to) map to
// no uid, so the owner ignores them.
func (p *Player) Stop() error {
	return p.with(func() error {
		p.mu.Lock()
		defer p.mu.Unlock()
		err := p.m.command("stop")
		clear(p.entries)
		clear(p.starts)
		return err
	})
}

// readPos reads mpv's position of what is heard (time-pos accounts for the audio still buffered in the output).
func (p *Player) readPos() (float64, bool) {
	v, err := p.m.getDouble("time-pos")
	if err != nil || math.IsNaN(v) {
		return 0, false
	}
	return math.Max(0, v), true
}

// anchor takes the position from mpv now.
func (p *Player) anchor() {
	pos, ok := p.readPos()
	p.mu.Lock()
	defer p.mu.Unlock()
	if ok {
		p.st.Position = pos
	}
	p.st.PositionAt = time.Now()
}

// preciseOffset samples time-pos a few times: mpv updates it in steps, so a single read can be a step behind. The
// largest (position − rate × wall clock) seen is the freshest.
func (p *Player) preciseOffset(rate float64) (float64, bool) {
	best, ok := math.Inf(-1), false
	for i := 0; i < 8; i++ {
		t0 := time.Now()
		pos, good := p.readPos()
		if good {
			off := pos - rate*float64(t0.UnixNano())/1e9
			if off > best {
				best, ok = off, true
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	return best, ok
}

// PreciseOffset is mpv's position minus rate × the wall clock (seconds), from several readings (for
// measurements): mpv's position at time t is offset + rate × t.
func (p *Player) PreciseOffset() (float64, bool) {
	if !p.begin() {
		return 0, false
	}
	defer p.calls.Done()
	return p.preciseOffset(p.Status().Rate)
}

// refine re-anchors from a precise reading (while playing) and reports whether it moved more than tolerance.
func (p *Player) refine(tolerance float64) bool {
	if !p.begin() {
		return false
	}
	defer p.calls.Done()
	s := p.Status()
	if !s.Loaded || s.Paused || s.Buffering || s.Rate <= 0 {
		return false
	}
	off, ok := p.preciseOffset(s.Rate)
	if !ok {
		return false
	}
	now := time.Now()
	measured := off + s.Rate*float64(now.UnixNano())/1e9
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st.UID != s.UID || p.st.Paused || p.loading || p.cacheW || p.st.Rate != s.Rate {
		return false
	}
	// On the wall clock, as consumers run it (position + positionAt in Unix ms): Go's monotonic clock doesn't
	// count the time the computer slept, so after a sleep mid-song it would agree with mpv while every consumer
	// ran ahead by the whole sleep.
	predicted := p.st.Position + now.Round(0).Sub(p.st.PositionAt.Round(0)).Seconds()*p.st.Rate
	diff := measured - predicted
	if math.Abs(diff) <= tolerance {
		return false
	}
	p.maxCorrection = math.Max(p.maxCorrection, math.Abs(diff))
	p.st.Position = measured
	p.st.PositionAt = now
	return true
}

// clockCheck compares the clock with mpv's every 3 s while playing, and right after something moved it.
func (p *Player) clockCheck() {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-p.quit:
			return
		case <-t.C:
			if p.refine(0.04) {
				p.emit(Event{Kind: Changed})
			}
		}
	}
}

// soon refines the clock shortly after a jump (seek, start, resume), when mpv's first reading may be early.
func (p *Player) soon() {
	p.mu.Lock()
	if p.resync != nil {
		p.resync.Stop()
	}
	p.resync = time.AfterFunc(300*time.Millisecond, func() {
		if p.refine(0.02) {
			p.emit(Event{Kind: Changed})
		}
	})
	p.mu.Unlock()
}

func (p *Player) emit(e Event) {
	if p.onEvent != nil {
		p.onEvent(e)
	}
}

func (p *Player) loop() {
	defer close(p.done)
	for {
		e := p.m.wait(-1)
		switch e.id {
		case evShutdown:
			return
		case evStart:
			p.mu.Lock()
			uid := p.entries[e.entry]
			p.curEntry = e.entry
			p.loading = true
			p.opened = false
			p.pending = nil
			p.st.UID = uid
			p.st.Loaded = true
			p.st.Position = p.starts[e.entry] // 0 unless loaded with a start position
			delete(p.starts, e.entry)
			p.st.PositionAt = time.Now()
			p.st.Duration = 0
			p.mu.Unlock()
			p.emit(Event{Kind: Started, UID: uid})
		case evLoaded, evRestart:
			p.mu.Lock()
			p.loading = false
			pending := p.pending
			p.pending = nil
			first := e.id == evRestart && !p.opened && p.st.Loaded
			if first {
				p.opened = true
			}
			uid := p.st.UID
			p.mu.Unlock()
			if pending != nil {
				p.m.command("seek", strconv.FormatFloat(*pending, 'f', 3, 64), "absolute+exact")
			}
			p.anchor()
			p.soon()
			if first {
				p.emit(Event{Kind: Opened, UID: uid})
			}
			p.emit(Event{Kind: Changed})
		case evEnd:
			p.mu.Lock()
			uid := p.entries[e.entry]
			delete(p.entries, e.entry)
			delete(p.starts, e.entry)
			var pos, dur float64
			if e.entry == p.curEntry {
				pos, dur = p.st.Position, p.st.Duration
				if !p.st.Paused && !p.loading && !p.cacheW {
					pos += time.Since(p.st.PositionAt).Seconds() * p.st.Rate
				}
			}
			p.mu.Unlock()
			if e.reason == endEOF || e.reason == endError {
				if e.reason == endError && e.err == "" {
					e.err = "error"
				}
				p.emit(Event{Kind: Ended, UID: uid, EOF: e.reason == endEOF, Err: e.err, Pos: pos, Duration: dur})
			}
		case evIdle:
			p.mu.Lock()
			p.st.Loaded = false
			p.st.UID = 0
			p.loading = false
			p.mu.Unlock()
			p.emit(Event{Kind: Idle})
		case evProp:
			p.prop(e)
		}
	}
}

func (p *Player) prop(e event) {
	changed := true
	switch e.prop {
	case "pause":
		if e.flag != nil {
			p.anchor()
			p.mu.Lock()
			p.st.Paused = *e.flag
			p.mu.Unlock()
			if !*e.flag {
				p.soon()
			}
		}
	case "paused-for-cache":
		if e.flag != nil {
			p.anchor()
			p.mu.Lock()
			p.cacheW = *e.flag
			p.mu.Unlock()
		}
	case "duration":
		p.mu.Lock()
		if e.double != nil {
			p.st.Duration = *e.double
		}
		p.mu.Unlock()
	case "speed":
		if e.double != nil {
			p.anchor()
			p.mu.Lock()
			p.st.Rate = *e.double
			p.mu.Unlock()
		}
	case "volume":
		if e.double != nil {
			p.mu.Lock()
			p.st.Volume = clamp01(*e.double / 100)
			p.mu.Unlock()
		}
	default:
		changed = false
	}
	if changed {
		p.emit(Event{Kind: Changed})
	}
}
