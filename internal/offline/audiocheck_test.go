package offline

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Every kind of file a server sends is recognised, and a conversion cut short (anywhere, even mid-frame) is
// caught by its container or its length.
func TestInspectAudio(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	cases := []struct {
		name, kind string
		args       []string
	}{
		{"x.mp3", kindMP3, []string{"-c:a", "libmp3lame", "-b:a", "128k"}},
		{"x.opus", kindOgg, []string{"-c:a", "libopus", "-b:a", "96k", "-f", "ogg"}},
		{"x.ogg", kindOgg, []string{"-c:a", "libvorbis", "-f", "ogg"}},
		{"x.aac", kindADTS, []string{"-c:a", "aac", "-f", "adts"}},
		{"x.m4a", kindMP4, []string{"-c:a", "aac", "-f", "ipod"}},
		{"x.flac", kindFLAC, []string{"-c:a", "flac"}},
		{"x.wav", kindWAV, []string{"-c:a", "pcm_s16le"}},
	}
	for _, c := range cases {
		path := filepath.Join(dir, c.name)
		args := append([]string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=20", "-ac", "2"}, c.args...)
		if out, err := exec.Command(ffmpeg, append(args, path)...).CombinedOutput(); err != nil {
			t.Logf("%s: this ffmpeg can't make it: %v %.80s", c.name, err, out)
			continue
		}
		info, err := inspectAudio(path, true)
		if err != nil || info.kind != c.kind {
			t.Errorf("%s: %+v %v", c.name, info, err)
			continue
		}
		if info.duration >= 0 && !lengthMatches(info.duration, 20) {
			t.Errorf("%s lasts %.2f s, not 20", c.name, info.duration)
		}
		t.Logf("%s: %s, %.2f s", c.name, info.kind, info.duration)
		data, _ := os.ReadFile(path)
		for _, cut := range []int{len(data) / 2, len(data) - 3} {
			cutPath := filepath.Join(dir, "cut-"+strconv.Itoa(cut)+c.name)
			os.WriteFile(cutPath, data[:cut], 0o600)
			info, err := inspectAudio(cutPath, true)
			whole := err == nil && (info.duration < 0 && c.kind != kindMP3 && c.kind != kindADTS && c.kind != kindOgg || lengthMatches(info.duration, 20))
			if whole && c.kind != kindFLAC { // FLAC is only ever an original: its size is checked instead
				t.Errorf("%s cut to %d of %d bytes passed: %+v", c.name, cut, len(data), info)
			}
		}
	}
	// not audio
	html := filepath.Join(dir, "page.flac")
	os.WriteFile(html, []byte("<!doctype html><html><body>Sign in to the Wi-Fi</body></html>"), 0o600)
	if _, err := inspectAudio(html, false); err == nil {
		t.Error("an HTML page passed as audio")
	}
}

// What a server sends that isn't the song is never kept: an HTML page (with a length, as a captive portal sends),
// HTML labelled as audio, an original of another size than the server lists, a conversion cut short.
func TestOnlyAudioIsKept(t *testing.T) {
	e := newEnv(t, Settings{})
	id := albumSongs(t, e.cl, "al-1")[0].ID
	page := []byte("<!doctype html><html><head><title>Sign in</title></head><body>Please sign in to continue.</body></html>")
	serve := func(ct string, body []byte, length bool) {
		e.mock.SetStreamHook(func(w http.ResponseWriter, r *http.Request) bool {
			w.Header().Set("Content-Type", ct)
			if length {
				w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			}
			w.WriteHeader(http.StatusOK)
			w.Write(body)
			return true
		})
	}
	try := func(what string) {
		t.Helper()
		e.m.Retry("")
		e.add(KindSong, id, false)
		e.wait(what+" refused", 10*time.Second, func() bool {
			e.m.mu.Lock()
			defer e.m.mu.Unlock()
			return e.m.tries[id] > 0 || e.m.failed[id] != ""
		})
		if f := e.m.File(id); f != "" {
			t.Errorf("%s was kept as the song", what)
		}
		filepath.WalkDir(e.m.dir, func(p string, d os.DirEntry, err error) error {
			if d != nil && !d.IsDir() && filepath.Dir(filepath.Dir(p)) == filepath.Join(e.m.dir, "songs") {
				t.Errorf("%s left %s", what, p)
			}
			return nil
		})
		e.m.Remove(KindSong, id)
	}
	serve("text/html; charset=utf-8", page, true)
	try("an HTML page")
	serve("audio/flac", page, true)
	try("HTML labelled as FLAC")
	orig, _ := os.ReadFile(e.mock.SongFile(id))
	serve("audio/flac", orig[:len(orig)-1000], false)
	try("an original shorter than the server lists")

	// conversions: one cut short (no length given, the answer ends cleanly) is refused; whole ones are kept
	e.mock.SetStreamHook(nil)
	e.m.Configure(Settings{Folder: e.folder, Format: "mp3", Bitrate: 128})
	e.add(KindSong, id, false)
	e.wait("the conversion", 10*time.Second, func() bool { return e.m.File(id) != "" })
	conv, _ := os.ReadFile(e.m.File(id))
	if filepath.Ext(e.m.File(id)) != ".mp3" {
		t.Fatalf("converted to %s", e.m.File(id))
	}
	e.m.Remove(KindSong, id)
	serve("audio/mpeg", conv[:len(conv)*2/3], false)
	try("a conversion cut short")
	e.mock.SetStreamHook(nil)
	for _, f := range []string{"opus", "aac"} {
		e.m.Configure(Settings{Folder: e.folder, Format: f, Bitrate: 96})
		e.add(KindSong, id, false)
		e.wait(f, 10*time.Second, func() bool { return e.m.File(id) != "" })
		if want := map[string]string{"opus": ".opus", "aac": ".aac"}[f]; filepath.Ext(e.m.File(id)) != want {
			t.Errorf("%s kept as %s", f, e.m.File(id))
		}
		e.m.Remove(KindSong, id)
	}
}
