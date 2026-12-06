package player

import (
	"encoding/binary"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/subsonic"
)

// TestGaplessFLACStream plays five 2-second FLAC tracks of the mock server's Gapless Suite (one continuous
// signal cut in pieces) from its stream URLs, records mpv's output and compares every frame with the signal.
func TestGaplessFLACStream(t *testing.T) {
	gaplessRun(t, func(cl *subsonic.Client, mock *mocksubsonic.Server, i int, id string) string { return cl.StreamURL(id) })
}

// TestGaplessLocalAndStream: downloaded files (played from disk) and streamed songs, alternating, join the same
// way (offline playback mixes them).
func TestGaplessLocalAndStream(t *testing.T) {
	gaplessRun(t, func(cl *subsonic.Client, mock *mocksubsonic.Server, i int, id string) string {
		if i%2 == 0 {
			return mock.SongFile(id)
		}
		return cl.StreamURL(id)
	})
}

func gaplessRun(t *testing.T, urlFor func(cl *subsonic.Client, mock *mocksubsonic.Server, i int, id string) string) {
	if testing.Short() {
		t.Skip("generates the mock library")
	}
	dir := t.TempDir()
	mock, err := mocksubsonic.New(filepath.Join(dir, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mock.Handler())
	defer srv.Close()
	auth, _ := subsonic.NewAuth(srv.URL, mocksubsonic.User, mocksubsonic.Password)
	cl := subsonic.New(auth)
	_, ids := mock.GaplessAlbum()
	const tracks = 5
	out := filepath.Join(dir, "out.wav")
	r := newRecorder()
	p, err := New(Options{AudioOutput: "pcm", PCMFile: out, Volume: 1, Gapless: true,
		Extra: map[string]string{"audio-format": "s16", "audio-samplerate": "44100", "audio-channels": "stereo"}}, r.on)
	if err != nil {
		t.Fatal(err)
	}
	e := func(i int) *Entry { return &Entry{UID: uint64(i + 1), URL: urlFor(cl, mock, i, ids[i])} }
	if err := p.Load(*e(0), e(1), 0, false); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < tracks; i++ {
		r.wait(t, Started, uint64(i+1), 15*time.Second)
		if i+1 < tracks {
			p.SetNext(e(i + 1))
		} else {
			p.SetNext(nil)
		}
	}
	r.wait(t, Idle, 0, 15*time.Second)
	p.Close()
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	s := dataChunk(t, data)
	frames := len(s) / 4
	want := func(g int) (int, int) {
		l := 0.2 * math.Sin(2*math.Pi*float64(g%100)/100)
		rr := (float64(g%4410)*2/4410 - 1) * 0.2
		return int(math.Round(l * 32767)), int(math.Round(rr * 32767))
	}
	at := func(i int) (int, int) {
		return int(int16(binary.LittleEndian.Uint16(s[i*4:]))), int(int16(binary.LittleEndian.Uint16(s[i*4+2:])))
	}
	// where the signal starts in the output (leading silence, if any)
	start := -1
	for i := 0; i < min(frames, 4410); i++ {
		l, rr := at(i)
		wl, wr := want(0)
		if abs(l-wl) <= 2 && abs(rr-wr) <= 2 {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("the signal's first frame isn't in the output (amplitude in the mock differs?)")
	}
	bad, worst := 0, 0
	n := tracks * mocksubsonic.GaplessFrames
	for g := 0; g < n && start+g < frames; g++ {
		l, rr := at(start + g)
		wl, wr := want(g)
		d := max(abs(l-wl), abs(rr-wr))
		worst = max(worst, d)
		if d > 2 {
			if bad < 5 {
				t.Logf("frame %d (track %d, %d in): %d,%d want %d,%d", g, g/mocksubsonic.GaplessFrames+1,
					g%mocksubsonic.GaplessFrames, l, rr, wl, wr)
			}
			bad++
		}
	}
	got := frames - start
	t.Logf("%d tracks: %d frames in, %d out after %d leading silent frames; %d frames differ from the signal (largest difference %d)",
		tracks, n, got, start, bad, worst)
	if bad > 0 || got < n {
		t.Errorf("not gapless")
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
