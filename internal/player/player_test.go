package player

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const rate = 44100

// writeWAV writes frames [from, from+n) of a continuous signal: a sawtooth counting the frame number (period 1000)
// in both channels, so the frame each output sample came from can be read back.
func writeWAV(t *testing.T, path string, from, n int) {
	t.Helper()
	data := make([]byte, 44+n*4)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(36+n*4))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 2)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], rate*4)
	binary.LittleEndian.PutUint16(data[32:], 4)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(n*4))
	for i := 0; i < n; i++ {
		v := int16(((from+i)%1000 - 500) * 20)
		binary.LittleEndian.PutUint16(data[44+i*4:], uint16(v))
		binary.LittleEndian.PutUint16(data[46+i*4:], uint16(v))
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

type recorder struct {
	mu     sync.Mutex
	events []Event
	ch     chan Event
}

func newRecorder() *recorder { return &recorder{ch: make(chan Event, 1000)} }

func (r *recorder) on(e Event) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
	select {
	case r.ch <- e:
	default:
	}
}

func (r *recorder) wait(t *testing.T, kind EventKind, uid uint64, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case e := <-r.ch:
			if e.Kind == kind && (uid == 0 || e.UID == uid) {
				return
			}
		case <-deadline:
			t.Fatalf("no event %d for %d", kind, uid)
		}
	}
}

// TestPlaybackNull: load, gapless advance, seek, pause and the clock, with mpv's null output (no sound).
func TestPlaybackNull(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.wav"), filepath.Join(dir, "b.wav")
	writeWAV(t, a, 0, 3*rate)
	writeWAV(t, b, 3*rate, 3*rate)
	r := newRecorder()
	p, err := New(Options{AudioOutput: "null", Volume: 0, Gapless: true}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.Load(Entry{UID: 1, URL: a}, &Entry{UID: 2, URL: b}, 0, false); err != nil {
		t.Fatal(err)
	}
	r.wait(t, Started, 1, 5*time.Second)
	time.Sleep(1200 * time.Millisecond)
	s := p.Status()
	if s.UID != 1 || s.Paused || math.Abs(s.Duration-3) > 0.01 {
		t.Fatalf("status: %+v", s)
	}
	// the clock against mpv's own reading
	off, _ := p.preciseOffset(1)
	now := time.Now()
	mpvPos := off + float64(now.UnixNano())/1e9
	if d := math.Abs(p.Status().PositionNow(now) - mpvPos); d > 0.05 {
		t.Errorf("clock is %.3f s from mpv's position", d)
	}
	// gapless to the next entry
	r.wait(t, Started, 2, 5*time.Second)
	if s := p.Status(); s.UID != 2 {
		t.Errorf("after the first: %+v", s)
	}
	// seek, exact
	p.Seek(1.5)
	time.Sleep(400 * time.Millisecond)
	if pos := p.Status().PositionNow(time.Now()); pos < 1.5 || pos > 2.1 {
		t.Errorf("after seeking to 1.5: %.3f", pos)
	}
	p.Pause()
	time.Sleep(300 * time.Millisecond)
	s1 := p.Status()
	time.Sleep(300 * time.Millisecond)
	if s2 := p.Status(); !s2.Paused || s2.PositionNow(time.Now()) != s1.PositionNow(time.Now()) {
		t.Errorf("paused clock moved: %+v", s2)
	}
	p.Play()
	r.wait(t, Idle, 0, 6*time.Second)
}

// dataChunk finds the samples in a WAV file (mpv's header isn't the plain 44 bytes).
func dataChunk(t *testing.T, b []byte) []byte {
	t.Helper()
	for i := 12; i+8 <= len(b); {
		id, size := string(b[i:i+4]), int(binary.LittleEndian.Uint32(b[i+4:]))
		if id == "data" {
			end := i + 8 + size
			if size == 0 || size == -1 || end > len(b) || end < i { // streamed output may leave the size unset
				end = len(b)
			}
			return b[i+8 : end]
		}
		i += 8 + size + size%2
	}
	t.Fatal("no data chunk")
	return nil
}

// TestGaplessPCM plays three files of one continuous signal into mpv's PCM output and checks that the output
// continues across the boundaries: no frame missing, none added.
func TestGaplessPCM(t *testing.T) {
	for _, lv := range levelModes {
		t.Run(lv, func(t *testing.T) { gaplessPCM(t, lv) })
	}
}

func gaplessPCM(t *testing.T, levels string) {
	dir := t.TempDir()
	n := rate // one second each
	files := []string{filepath.Join(dir, "1.wav"), filepath.Join(dir, "2.wav"), filepath.Join(dir, "3.wav")}
	for i, f := range files {
		writeWAV(t, f, i*n, n)
	}
	out := filepath.Join(dir, "out.wav")
	r := newRecorder()
	p, err := New(Options{AudioOutput: "pcm", PCMFile: out, Volume: 1, Gapless: true,
		Extra: map[string]string{"audio-format": "s16", "audio-samplerate": "44100", "audio-channels": "stereo"}}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	levelsAt(t, p, levels, 0)
	if err := p.Load(Entry{UID: 1, URL: files[0]}, &Entry{UID: 2, URL: files[1]}, 0, false); err != nil {
		t.Fatal(err)
	}
	r.wait(t, Started, 2, 10*time.Second)
	levelsAt(t, p, levels, 2)
	p.SetNext(&Entry{UID: 3, URL: files[2]})
	r.wait(t, Started, 3, 10*time.Second)
	levelsAt(t, p, levels, 4)
	r.wait(t, Idle, 0, 10*time.Second)
	p.Close()
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	samples := dataChunk(t, data)
	frames := len(samples) / 4
	gaps, extra := 0, 0
	first := -1
	prev := 0
	for i := 0; i < frames; i++ {
		v := int(int16(binary.LittleEndian.Uint16(samples[i*4:])))
		k := v/20 + 500 // the frame number mod 1000
		if first < 0 {
			if v == 0 && i == 0 {
				continue
			}
			first, prev = i, k
			continue
		}
		want := (prev + 1) % 1000
		if k != want {
			if v == 0 {
				extra++ // silence inserted
				continue
			}
			gaps++
			t.Logf("frame %d: %d after %d (value %d)", i, k, prev, v)
		}
		prev = k
	}
	t.Logf("output: %d frames (%.3f s) for %d in; %d discontinuities, %d silent frames inserted", frames, float64(frames)/rate, 3*n, gaps, extra)
	if gaps != 0 || extra != 0 {
		t.Errorf("not gapless: %d discontinuities, %d silent frames", gaps, extra)
	}
	if frames < 3*n || frames > 3*n+rate/10 {
		t.Errorf("output length %d frames, input %d", frames, 3*n)
	}
}

// The entry maps stay small however often the next entry is replaced.
func TestEntriesPruned(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.wav")
	writeWAV(t, f, 0, 10*rate)
	r := newRecorder()
	p, err := New(Options{AudioOutput: "null", Gapless: true}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Load(Entry{UID: 1, URL: f}, &Entry{UID: 2, URL: f}, 0, false)
	r.wait(t, Started, 1, 5*time.Second)
	for i := 0; i < 200; i++ {
		p.SetNext(&Entry{UID: uint64(10 + i), URL: f})
	}
	if n := p.Entries(); n > 3 {
		t.Errorf("%d entries mapped after 200 SetNext calls", n)
	}
}

// The clock is refined at any rate, not only at 1.
func TestClockAtRate(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.wav")
	writeWAV(t, f, 0, 20*rate)
	r := newRecorder()
	p, err := New(Options{AudioOutput: "null", Gapless: true}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Load(Entry{UID: 1, URL: f}, nil, 0, false)
	r.wait(t, Started, 1, 5*time.Second)
	p.SetRate(1.5)
	time.Sleep(1500 * time.Millisecond)
	worst := 0.0
	for i := 0; i < 5; i++ {
		time.Sleep(700 * time.Millisecond)
		s := p.Status()
		off, ok := p.PreciseOffset()
		if !ok {
			continue
		}
		now := time.Now()
		mpv := off + 1.5*float64(now.UnixNano())/1e9
		worst = math.Max(worst, math.Abs(s.PositionNow(now)-mpv))
	}
	t.Logf("rate 1.5: worst clock difference %.1f ms", worst*1000)
	if worst > 0.05 {
		t.Errorf("clock off by %.3f s at rate 1.5", worst)
	}
}
