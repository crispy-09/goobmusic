package player

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestOpenAtHeard: a song opened at a position (as a hand-over does) must sound from exactly that position, not
// only report it, or synced lyrics would be off for the rest of the song. The file's samples count their own
// frame number (left: the low 16 bits, right: the high), so the first frame mpv writes to its PCM output says
// where the audio really starts. FLAC with a seek table and FastSeek (ffmpeg's fastseek through the table), FLAC
// without a seek table (FastSeek falls back to the binary search), and WAV (no FastSeek), all streamed over HTTP.
func TestOpenAtHeard(t *testing.T) {
	if testing.Short() {
		t.Skip("writes a 200 s file")
	}
	ffmpeg, err1 := exec.LookPath("ffmpeg")
	metaflac, err2 := exec.LookPath("metaflac")
	if err1 != nil || err2 != nil {
		t.Skip("needs ffmpeg and metaflac")
	}
	dir := t.TempDir()
	const secs, start = 200, 150.0
	wav := filepath.Join(dir, "count.wav")
	writeCounterWAV(t, wav, secs*rate)
	seek := filepath.Join(dir, "seek.flac")
	noSeek := filepath.Join(dir, "noseek.flac")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-i", wav, "-c:a", "flac", seek).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	if out, err := exec.Command(metaflac, "--add-seekpoint=10s", seek).CombinedOutput(); err != nil {
		t.Fatalf("metaflac: %v %s", err, out)
	}
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-i", wav, "-c:a", "flac", noSeek).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	if out, err := exec.Command(metaflac, "--remove", "--block-type=SEEKTABLE", noSeek).CombinedOutput(); err != nil {
		t.Fatalf("metaflac: %v %s", err, out)
	}
	cases := []struct {
		name, file string
		fast       bool
	}{{"flac-seektable-fastseek", seek, true}, {"flac-no-seektable-fastseek", noSeek, true}, {"flac-seektable", seek, false}, {"wav", wav, false}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, c.file) }))
			defer srv.Close()
			out := filepath.Join(t.TempDir(), "out.wav")
			r := newRecorder()
			p, err := New(Options{AudioOutput: "pcm", PCMFile: out, Volume: 1, Gapless: true,
				Extra: map[string]string{"audio-format": "s16", "audio-samplerate": "44100", "audio-channels": "stereo"}}, r.on)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Load(Entry{UID: 1, URL: srv.URL + "/x" + filepath.Ext(c.file), FastSeek: c.fast}, nil, start, false); err != nil {
				t.Fatal(err)
			}
			r.wait(t, Opened, 1, 15*time.Second)
			time.Sleep(400 * time.Millisecond) // ao=pcm isn't paced: the rest of the file is written by then
			p.Close()
			b, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			data := dataChunk(t, b)
			if len(data) < 4 {
				t.Fatal("nothing was played")
			}
			first := int(binary.LittleEndian.Uint16(data[0:])) | int(binary.LittleEndian.Uint16(data[2:]))<<16
			heard := float64(first) / rate
			t.Logf("opened at %.0f s: first frame heard is frame %d (%.4f s)", start, first, heard)
			// within a millisecond (mpv's exact seek starts on the frame at or just before the time); what mpv
			// reports after such an open is checked in TestFastSeekFLAC
			if d := heard - start; d < -0.001 || d > 0.001 {
				t.Errorf("heard from %.4f s, asked for %.0f s (off by %.1f ms)", heard, start, d*1000)
			}
		})
	}
}

// writeCounterWAV writes n stereo 16-bit frames whose samples are their own frame number (left: low 16 bits,
// right: high 16 bits).
func writeCounterWAV(t *testing.T, path string, n int) {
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
		binary.LittleEndian.PutUint16(data[44+i*4:], uint16(i))
		binary.LittleEndian.PutUint16(data[46+i*4:], uint16(i>>16))
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
