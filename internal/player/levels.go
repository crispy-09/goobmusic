package player

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Sound levels for visualisers (the media source's `levels`).
//
// While levels are on, mpv's audio filter chain holds one lavfi graph (label @goobviz): `asplit` hands the audio on
// untouched (the same frames, no conversion) and a side branch, which has its own `aresample` so it can't change
// the main branch's format, mixes down to mono float and splits into two groups of bands: the low bands (up to
// about 3.4 kHz) at 11,025 Hz and the high ones at the file's rate (44.1 or 48 kHz), so most of the work is done on
// a quarter of the samples. Each group cuts its audio into frames of about 33 ms, runs one band-pass biquad per
// band, measures each band's RMS level with `astats`, and prints them with the frame's timestamp through
// `ametadata` (direct, unbuffered) into a pipe of its own that this process reads. The branch runs ahead of what is
// heard by mpv's output buffer, so frames are kept by timestamp and picked by the position the clock says is being
// heard (Levels). Without levels the filter isn't in the chain at all: no cost.

// LevelBands is the number of bands, and LevelFreqs their centre frequencies (Hz), log-spaced from low to high.
const LevelBands = 24

var LevelFreqs = func() []float64 {
	f := make([]float64, LevelBands)
	lo, hi := 40.0, 16000.0
	for i := range f {
		f[i] = lo * math.Pow(hi/lo, float64(i)/float64(LevelBands-1))
	}
	return f
}()

// The scale: a band's RMS level in dBFS, tilted by levelTilt dB per octave around 1 kHz (music has much more
// energy low than high; without the tilt the top bands of a bar barely move), from levelFloor (0) to levelCeil (1).
const levelTilt = 3.0

var levelOffset = func() []float64 {
	o := make([]float64, LevelBands)
	for i, f := range LevelFreqs {
		o[i] = levelTilt * math.Log2(f/1000)
	}
	return o
}()

const (
	levelFloor = -66.0
	levelCeil  = -12.0
	frameSecs  = 1.0 / 30 // an analysed frame
	bandWidth  = 0.5      // octaves (the bands are 0.38 octaves apart, so neighbours overlap a little)
)

// levelGroup is a set of neighbouring bands analysed at one sample rate.
type levelGroup struct {
	rates string // aformat's sample_rates
	rate  int    // the rate frames are sized for
	first int    // its bands: first … first+count−1
	count int
}

// The low group's rate is a quarter of 44.1 kHz; a band belongs to it while its upper edge stays below 90 % of
// that rate's Nyquist frequency.
var levelGroups = func() []levelGroup {
	const lowRate = 11025
	n := 0
	for n < LevelBands && LevelFreqs[n]*math.Pow(2, bandWidth/2) < 0.9*lowRate/2 {
		n++
	}
	return []levelGroup{{rates: "11025", rate: lowRate, first: 0, count: n},
		{rates: "44100|48000", rate: 44100, first: n, count: LevelBands - n}}
}()

// levelGraph is the lavfi graph, group g printing to file descriptor fds[g].
func levelGraph(fds []uintptr) string {
	var b strings.Builder
	fmt.Fprintf(&b, "asplit=2[o][b];[b]aresample,aformat=sample_fmts=flt:channel_layouts=mono,asplit=%d", len(levelGroups))
	for g := range levelGroups {
		fmt.Fprintf(&b, "[g%d]", g)
	}
	for g, gr := range levelGroups {
		fmt.Fprintf(&b, ";[g%d]aresample,aformat=sample_fmts=flt:channel_layouts=mono:sample_rates=%s,", g, gr.rates)
		fmt.Fprintf(&b, "asetnsamples=n=%d:p=0,asplit=%d", int(math.Round(float64(gr.rate)*frameSecs)), gr.count)
		for i := gr.first; i < gr.first+gr.count; i++ {
			fmt.Fprintf(&b, "[x%d]", i)
		}
		for i := gr.first; i < gr.first+gr.count; i++ {
			fmt.Fprintf(&b, ";[x%d]bandpass=f=%.1f:width_type=o:w=%.2f[y%d]", i, LevelFreqs[i], bandWidth, i)
		}
		b.WriteString(";")
		for i := gr.first; i < gr.first+gr.count; i++ {
			fmt.Fprintf(&b, "[y%d]", i)
		}
		// length=0: no noise-floor window, which astats otherwise keeps for every sample
		fmt.Fprintf(&b, "amerge=inputs=%d,astats=metadata=1:reset=1:length=0:measure_perchannel=RMS_level:measure_overall=none,", gr.count)
		fmt.Fprintf(&b, "ametadata=mode=print:direct=1:file='pipe\\:%d',anullsink", fds[g])
	}
	b.WriteString(";[o]anull")
	return b.String()
}

// levelFrame is one analysed frame of a group: its timestamp (the file's position, seconds) and its bands' levels
// (0–1).
type levelFrame struct {
	pts   float64
	seg   uint64 // frames of one run of the graph (a seek or a new file starts another)
	bands []float64
}

// groupFrames is what one group's reader keeps.
type groupFrames struct {
	frames []levelFrame // in arrival order, the last few seconds
	seg    uint64
	lastPt float64
}

type levels struct {
	setMu  sync.Mutex // SetLevels one at a time; never held by the readers
	mu     sync.Mutex // the fields below; held only briefly (the readers must keep draining the pipes, or mpv's audio stalls)
	on     bool
	w      []*os.File // write ends, one per group (kept open for the player's life)
	groups []groupFrames
}

// LevelsSupported: the graph writes to pipes by their file descriptors (ffmpeg's `pipe:N`), which Windows doesn't
// have in this form.
const LevelsSupported = runtime.GOOS != "windows"

// SetLevels turns the analysis on or off.
func (p *Player) SetLevels(on bool) error {
	if !LevelsSupported {
		return errors.New("levels aren't available on this system")
	}
	if !p.begin() {
		return errClosed
	}
	defer p.calls.Done()
	lv := &p.lv
	lv.setMu.Lock()
	defer lv.setMu.Unlock()
	lv.mu.Lock()
	was, ws := lv.on, lv.w
	lv.mu.Unlock()
	if on == was {
		return nil
	}
	if !on {
		lv.mu.Lock()
		lv.on, lv.groups = false, nil
		lv.mu.Unlock()
		return p.m.command("af", "remove", "@goobviz")
	}
	if ws == nil {
		for g := range levelGroups {
			r, w, err := os.Pipe()
			if err != nil {
				for _, w := range ws {
					w.Close()
				}
				return err
			}
			ws = append(ws, w)
			go p.readLevels(g, r)
		}
		lv.mu.Lock()
		lv.w = ws
		lv.mu.Unlock()
	}
	fds := make([]uintptr, len(ws))
	for i, w := range ws {
		fds[i] = w.Fd()
	}
	lv.mu.Lock()
	lv.on, lv.groups = true, make([]groupFrames, len(levelGroups)) // before the filter, so its first frames are kept
	lv.mu.Unlock()
	g := levelGraph(fds)
	if err := p.m.command("af", "add", fmt.Sprintf("@goobviz:lavfi=graph=%%%d%%%s", len(g), g)); err != nil {
		lv.mu.Lock()
		lv.on, lv.groups = false, nil
		lv.mu.Unlock()
		return err
	}
	return nil
}

// LevelsOn says whether the analysis is on.
func (p *Player) LevelsOn() bool {
	p.lv.mu.Lock()
	defer p.lv.mu.Unlock()
	return p.lv.on
}

// readLevels parses ametadata's print-out for group g: "frame:N pts:P pts_time:T" and then
// "lavfi.astats.K.RMS_level=V" for each of the group's bands K (1-based within the group).
func (p *Player) readLevels(g int, r io.ReadCloser) {
	defer r.Close()
	gr := levelGroups[g]
	sc := bufio.NewScanner(r)
	var cur *levelFrame
	restart := false // frame 0: the graph was made again
	flush := func() {
		if cur == nil {
			return
		}
		lv := &p.lv
		lv.mu.Lock()
		if lv.on && g < len(lv.groups) {
			gf := &lv.groups[g]
			// a new run of the graph: its frame numbers start again, or the time jumps
			if restart || cur.pts < gf.lastPt-0.05 || cur.pts > gf.lastPt+1 {
				gf.seg++
			}
			gf.lastPt = cur.pts
			cur.seg = gf.seg
			gf.frames = append(gf.frames, *cur)
			if n := len(gf.frames); n > 300 { // about 10 s
				gf.frames = append(gf.frames[:0], gf.frames[n-200:]...)
			}
		}
		lv.mu.Unlock()
		cur, restart = nil, false
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "frame:") {
			flush()
			i := strings.Index(line, "pts_time:")
			if i < 0 {
				continue
			}
			t, err := strconv.ParseFloat(strings.TrimSpace(line[i+9:]), 64)
			if err != nil {
				continue
			}
			cur = &levelFrame{pts: t, bands: make([]float64, gr.count)}
			restart = strings.HasPrefix(line, "frame:0 ")
			continue
		}
		if cur == nil || !strings.HasPrefix(line, "lavfi.astats.") {
			continue
		}
		rest := line[len("lavfi.astats."):]
		dot := strings.IndexByte(rest, '.')
		eq := strings.IndexByte(rest, '=')
		if dot < 0 || eq < 0 {
			continue
		}
		k, err := strconv.Atoi(rest[:dot])
		if err != nil || k < 1 || k > gr.count {
			continue
		}
		db, err := strconv.ParseFloat(rest[eq+1:], 64)
		if err != nil || math.IsNaN(db) {
			db = math.Inf(-1)
		}
		band := gr.first + k - 1
		cur.bands[k-1] = math.Max(0, math.Min(1, (db+levelOffset[band]-levelFloor)/(levelCeil-levelFloor)))
	}
	flush()
}

// Levels are the band levels of what is heard at position pos (seconds into the playing entry), and the earliest
// timestamp of the frames they come from. In each group the frame is taken from the newest run of the graph that
// has reached pos (after a seek or at a gapless join, older frames with the same times may still be kept), within
// 0.1 s; ok is false when a group has none near (just after a seek or a start, before the branch has caught up).
func (p *Player) Levels(pos float64) (bands []float64, pts float64, ok bool) {
	lv := &p.lv
	lv.mu.Lock()
	defer lv.mu.Unlock()
	if !lv.on || len(lv.groups) != len(levelGroups) {
		return nil, 0, false
	}
	bands = make([]float64, LevelBands)
	pts = math.Inf(1)
	for g, gr := range levelGroups {
		f, found := lv.groups[g].at(pos)
		if !found {
			return nil, 0, false
		}
		copy(bands[gr.first:], f.bands)
		pts = math.Min(pts, f.pts)
	}
	return bands, pts, true
}

// at is the frame for position pos: runs from the newest back; in each, the latest frame that has started by pos.
func (gf *groupFrames) at(pos float64) (levelFrame, bool) {
	fr := gf.frames
	for i := len(fr) - 1; i >= 0; {
		seg, best := fr[i].seg, -1
		for ; i >= 0 && fr[i].seg == seg; i-- {
			if fr[i].pts <= pos+0.002 && (best < 0 || fr[i].pts > fr[best].pts) {
				best = i
			}
		}
		if best >= 0 && pos-fr[best].pts < 0.1 {
			return fr[best], true
		}
	}
	return levelFrame{}, false
}

// closeLevels releases the pipes (after mpv is gone); their readers then end.
func (p *Player) closeLevels() {
	p.lv.mu.Lock()
	defer p.lv.mu.Unlock()
	for _, w := range p.lv.w {
		w.Close()
	}
	p.lv.w = nil
}
