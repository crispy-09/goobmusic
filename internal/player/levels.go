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
// the main branch's format, mixes down to mono float, cuts the audio into frames of 1024 samples, runs one
// band-pass biquad per band, measures each band's RMS level with `astats`, and prints it with the frame's
// timestamp through `ametadata` (direct, unbuffered) into a pipe that this process reads. The branch runs ahead of
// what is heard by mpv's output buffer, so frames are kept by timestamp and picked by the position the clock says
// is being heard (Levels). Without levels the filter isn't in the chain at all: no cost.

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

// The scale: a band's RMS level in dBFS from levelFloor (0) to levelCeil (1).
const (
	levelFloor = -66.0
	levelCeil  = -12.0
	frameLen   = 1024 // samples per analysed frame (23 ms at 44.1 kHz, 21 ms at 48 kHz)
)

// levelGraph is the lavfi graph for writing to file descriptor fd.
func levelGraph(fd uintptr) string {
	var b strings.Builder
	b.WriteString("asplit=2[o][b];[b]aresample,aformat=sample_fmts=flt:channel_layouts=mono:sample_rates=44100|48000,")
	fmt.Fprintf(&b, "asetnsamples=n=%d:p=0,asplit=%d", frameLen, LevelBands)
	for i := 0; i < LevelBands; i++ {
		fmt.Fprintf(&b, "[x%d]", i)
	}
	// each band about half an octave wide (the bands are 0.38 octaves apart, so neighbours overlap a little)
	for i, f := range LevelFreqs {
		fmt.Fprintf(&b, ";[x%d]bandpass=f=%.1f:width_type=o:w=0.5[y%d]", i, f, i)
	}
	b.WriteString(";")
	for i := 0; i < LevelBands; i++ {
		fmt.Fprintf(&b, "[y%d]", i)
	}
	fmt.Fprintf(&b, "amerge=inputs=%d,astats=metadata=1:reset=1:measure_perchannel=RMS_level:measure_overall=none,", LevelBands)
	fmt.Fprintf(&b, "ametadata=mode=print:direct=1:file='pipe\\:%d',anullsink;[o]anull", fd)
	return b.String()
}

// levelFrame is one analysed frame: its timestamp (the file's position, seconds) and band levels (0–1).
type levelFrame struct {
	pts   float64
	seg   uint64 // frames of one run of the graph (a seek or a new file starts another)
	bands [LevelBands]float64
}

type levels struct {
	setMu  sync.Mutex // SetLevels one at a time; never held by the reader
	mu     sync.Mutex // the fields below; held only briefly (the reader must keep draining the pipe, or mpv's audio stalls)
	on     bool
	r, w   *os.File
	frames []levelFrame // in arrival order, the last few seconds
	seg    uint64
	lastPt float64
}

// LevelsSupported: the graph writes to a pipe by its file descriptor (ffmpeg's `pipe:N`), which Windows doesn't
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
	was, w := lv.on, lv.w
	lv.mu.Unlock()
	if on == was {
		return nil
	}
	if !on {
		lv.mu.Lock()
		lv.on, lv.frames = false, nil
		lv.mu.Unlock()
		return p.m.command("af", "remove", "@goobviz")
	}
	if w == nil {
		r, nw, err := os.Pipe()
		if err != nil {
			return err
		}
		w = nw
		lv.mu.Lock()
		lv.r, lv.w = r, nw
		lv.mu.Unlock()
		go p.readLevels(r)
	}
	lv.mu.Lock()
	lv.on = true // before the filter, so its first frames are kept
	lv.mu.Unlock()
	g := levelGraph(w.Fd())
	if err := p.m.command("af", "add", fmt.Sprintf("@goobviz:lavfi=graph=%%%d%%%s", len(g), g)); err != nil {
		lv.mu.Lock()
		lv.on = false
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

// readLevels parses ametadata's print-out: "frame:N pts:P pts_time:T" and then "lavfi.astats.K.RMS_level=V" for
// each band K (1-based).
func (p *Player) readLevels(r io.ReadCloser) {
	defer r.Close()
	sc := bufio.NewScanner(r)
	var cur *levelFrame
	flush := func() {
		if cur == nil {
			return
		}
		lv := &p.lv
		lv.mu.Lock()
		if lv.on {
			// a new run of the graph: its frame numbers start again, or the time jumps back
			if cur.pts < lv.lastPt-0.05 || cur.pts > lv.lastPt+1 {
				lv.seg++
			}
			lv.lastPt = cur.pts
			cur.seg = lv.seg
			lv.frames = append(lv.frames, *cur)
			if n := len(lv.frames); n > 400 { // about 9 s
				lv.frames = append(lv.frames[:0], lv.frames[n-300:]...)
			}
		}
		lv.mu.Unlock()
		cur = nil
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
			cur = &levelFrame{pts: t}
			if strings.HasPrefix(line, "frame:0 ") {
				p.lv.mu.Lock()
				p.lv.lastPt = math.Inf(-1) // the graph started again
				p.lv.mu.Unlock()
			}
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
		if err != nil || k < 1 || k > LevelBands {
			continue
		}
		db, err := strconv.ParseFloat(rest[eq+1:], 64)
		if err != nil || math.IsNaN(db) {
			db = math.Inf(-1)
		}
		cur.bands[k-1] = math.Max(0, math.Min(1, (db-levelFloor)/(levelCeil-levelFloor)))
	}
	flush()
}

// Levels are the band levels of what is heard at position pos (seconds into the playing entry), and the timestamp
// of the frame they come from. The frame is taken from the newest run of the graph that has reached pos (after a
// seek or at a gapless join, older frames with the same times may still be kept), within 0.1 s; ok is false when
// none is near (just after a seek or a start, before the branch has caught up).
func (p *Player) Levels(pos float64) (bands []float64, pts float64, ok bool) {
	lv := &p.lv
	lv.mu.Lock()
	defer lv.mu.Unlock()
	if !lv.on {
		return nil, 0, false
	}
	// runs from the newest back; in each, the latest frame that has started by pos
	for i := len(lv.frames) - 1; i >= 0; {
		seg, best := lv.frames[i].seg, -1
		for ; i >= 0 && lv.frames[i].seg == seg; i-- {
			if f := lv.frames[i]; f.pts <= pos+0.002 && (best < 0 || f.pts > lv.frames[best].pts) {
				best = i
			}
		}
		if best >= 0 && pos-lv.frames[best].pts < 0.1 {
			f := lv.frames[best]
			return append([]float64(nil), f.bands[:]...), f.pts, true
		}
	}
	return nil, 0, false
}

// closeLevels releases the pipe (after mpv is gone).
func (p *Player) closeLevels() {
	p.lv.mu.Lock()
	defer p.lv.mu.Unlock()
	if p.lv.w != nil {
		p.lv.w.Close()
		p.lv.w = nil
	}
}
