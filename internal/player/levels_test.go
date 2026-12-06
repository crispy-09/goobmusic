package player

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// writeSweep writes a stereo 16-bit WAV of an exponential sine sweep from f0 to f1 Hz over secs seconds.
func writeSweep(t *testing.T, path string, f0, f1, secs float64) {
	t.Helper()
	n := int(secs * rate)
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
	k := math.Log(f1 / f0)
	for i := 0; i < n; i++ {
		tt := float64(i) / rate
		ph := 2 * math.Pi * f0 * secs / k * (math.Exp(k*tt/secs) - 1)
		v := uint16(int16(0.05 * 32767 * math.Sin(ph))) // quiet enough that no band reaches the top of the scale
		binary.LittleEndian.PutUint16(data[44+i*4:], v)
		binary.LittleEndian.PutUint16(data[46+i*4:], v)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// sweepFreq is the sweep's frequency at time tt.
func sweepFreq(f0, f1, secs, tt float64) float64 { return f0 * math.Pow(f1/f0, tt/secs) }

// nearestBand is the band whose centre is nearest to f (on a log scale).
func nearestBand(f float64) int {
	best, bd := 0, math.Inf(1)
	for i, c := range LevelFreqs {
		if d := math.Abs(math.Log(f / c)); d < bd {
			best, bd = i, d
		}
	}
	return best
}

func argmax(b []float64) int {
	k := 0
	for i, v := range b {
		if v > b[k] {
			k = i
		}
	}
	return k
}

// TestLevelsSweep plays a sine sweep (40 Hz to 16 kHz over 8 s) in real time, with a seek back from 5 s to 2 s, and reads the levels at the
// position being heard, 30 times a second: the loudest band must be the one the sweep is in at that moment (one
// band of slack either way), and it must move from the lowest to the highest band.
func TestLevelsSweep(t *testing.T) {
	if !LevelsSupported {
		t.Skip("no levels here")
	}
	const f0, f1, secs = 40.0, 16000.0, 8.0
	dir := t.TempDir()
	f := filepath.Join(dir, "sweep.wav")
	writeSweep(t, f, f0, f1, secs)
	r := newRecorder()
	p, err := New(Options{AudioOutput: "null", Gapless: true}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.SetLevels(true); err != nil {
		t.Fatal(err)
	}
	p.Load(Entry{UID: 1, URL: f}, nil, 0, false)
	r.wait(t, Opened, 1, 5*time.Second)
	samples, misses, off, worstLag := 0, 0, 0, 0.0
	first, last := -1, -1
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	seeked := false
	for range tick.C {
		s := p.Status()
		if !s.Loaded {
			break
		}
		pos := s.PositionNow(time.Now())
		if pos > secs-0.2 {
			break
		}
		if pos > 5 && !seeked { // back to 2 s: the frames from before the seek must not be shown again
			seeked = true
			p.Seek(2)
			continue
		}
		if s.Buffering {
			continue
		}
		bands, pts, ok := p.Levels(pos)
		if !ok {
			misses++
			continue
		}
		samples++
		worstLag = math.Max(worstLag, pos-pts)
		want := nearestBand(sweepFreq(f0, f1, secs, pos)) // what is heard now
		got := argmax(bands)
		if got < want-1 || got > want+1 {
			off++
			if off <= 5 {
				t.Logf("at %.3f s: loudest band %d (%.0f Hz), the sweep is at %.0f Hz (band %d)", pts, got, LevelFreqs[got], sweepFreq(f0, f1, secs, pts), want)
			}
		}
		if first < 0 {
			first = got
		}
		last = got
	}
	t.Logf("%d readings (%d without a frame), %d off by more than a band; loudest band %d first, %d last; frame at most %.0f ms behind the position", samples, misses, off, first, last, worstLag*1000)
	if samples < 250 {
		t.Errorf("only %d readings in %.0f s", samples, secs)
	}
	if off > samples/50 {
		t.Errorf("%d of %d readings had the loudest band away from the sweep", off, samples)
	}
	if first > 1 || last < LevelBands-3 {
		t.Errorf("the loudest band went from %d to %d, not low to high", first, last)
	}
	if misses > 5 {
		t.Errorf("%d readings found no frame", misses)
	}
}

// TestLevelsCPU (GOOBMUSIC_MEASURE=1) plays 12 s of a 44.1 kHz file with mpv's null output with the analysis off,
// then 12 s with it on, and reports the process's CPU time for each.
func TestLevelsCPU(t *testing.T) {
	if os.Getenv("GOOBMUSIC_MEASURE") == "" || !LevelsSupported {
		t.Skip("a measurement: GOOBMUSIC_MEASURE=1")
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "sweep.wav")
	writeSweep(t, f, 40, 16000, 30)
	r := newRecorder()
	p, err := New(Options{AudioOutput: "null", Gapless: true}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Load(Entry{UID: 1, URL: f}, nil, 0, false)
	r.wait(t, Opened, 1, 5*time.Second)
	time.Sleep(time.Second)
	cpu := func() time.Duration {
		var ru syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	measure := func() float64 {
		c0, w0 := cpu(), time.Now()
		time.Sleep(12 * time.Second)
		return float64(cpu()-c0) / float64(time.Since(w0)) * 100
	}
	off := measure()
	p.SetLevels(true)
	time.Sleep(500 * time.Millisecond)
	on := measure()
	t.Logf("CPU while playing (%% of one core): analysis off %.2f %%, on %.2f %%", off, on)
}
