package player

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// TestFastSeekFLAC opens a FLAC stream (with a seek table, as encoders write by default) 150 s in, paused: with
// FastSeek it takes two requests (the start, then the seek point), without it ffmpeg's binary search takes six,
// and the position is exact either way. Each request is slowed to 100 ms, as a server across the internet is.
func TestFastSeekFLAC(t *testing.T) {
	ffmpeg, err1 := exec.LookPath("ffmpeg")
	metaflac, err2 := exec.LookPath("metaflac")
	if err1 != nil || err2 != nil {
		t.Skip("needs ffmpeg and metaflac")
	}
	file := filepath.Join(t.TempDir(), "noise.flac")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "anoisesrc=d=240:c=pink",
		"-ac", "2", "-ar", "44100", "-sample_fmt", "s16", file).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	if out, err := exec.Command(metaflac, "--add-seekpoint=10s", file).CombinedOutput(); err != nil {
		t.Fatalf("metaflac: %v %s", err, out)
	}
	for _, fast := range []bool{false, true} {
		var n atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			time.Sleep(100 * time.Millisecond)
			http.ServeFile(w, r, file)
		}))
		opened := make(chan struct{}, 1)
		p, err := New(Options{AudioOutput: "null", Gapless: true}, func(e Event) {
			if e.Kind == Opened {
				select {
				case opened <- struct{}{}:
				default:
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		t0 := time.Now()
		if err := p.Load(Entry{UID: 1, URL: srv.URL + "/x.flac", FastSeek: fast}, nil, 150, true); err != nil {
			t.Fatal(err)
		}
		select {
		case <-opened:
		case <-time.After(15 * time.Second):
			t.Fatal("never opened")
		}
		took, reqs := time.Since(t0), n.Load()
		time.Sleep(200 * time.Millisecond)
		pos, _ := p.m.getDouble("time-pos")
		t.Logf("fast seek %v: opened in %v with %d requests, at %.3f s", fast, took.Round(time.Millisecond), reqs, pos)
		if pos < 149.95 || pos > 150.05 {
			t.Errorf("fast seek %v: at %.3f s, not 150", fast, pos)
		}
		if fast && reqs > 2 {
			t.Errorf("fast seek took %d requests", reqs)
		}
		p.Close()
		srv.Close()
	}
}
