//go:build goobdev

package core

import (
	"context"
	"encoding/base64"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/offline"
	"goobmusic/internal/subsonic"
)

// restartable is a mock server that can be stopped and started again at the same address.
type restartable struct {
	t    *testing.T
	mock *mocksubsonic.Server
	addr string
	srv  *httptest.Server
}

func newRestartable(t *testing.T) *restartable {
	m, err := mocksubsonic.New(mockDir)
	if err != nil {
		t.Fatal(err)
	}
	r := &restartable{t: t, mock: m}
	r.start()
	r.addr = r.srv.Listener.Addr().String()
	t.Cleanup(func() { r.stop() })
	return r
}

func (r *restartable) start() {
	r.srv = httptest.NewUnstartedServer(r.mock.Handler())
	if r.addr != "" {
		l, err := net.Listen("tcp", r.addr)
		if err != nil {
			r.t.Fatal(err)
		}
		r.srv.Listener = l
	}
	r.srv.Start()
}

func (r *restartable) stop() {
	if r.srv != nil {
		r.srv.CloseClientConnections()
		r.srv.Close()
		r.srv = nil
	}
}

func (r *restartable) url() string { return "http://" + r.addr }

// newOfflineCore makes a core with downloads in folder and the queue kept in queueFile.
func newOfflineCore(t *testing.T, kc *memKeychain, folder, queueFile string) (*Core, *offline.Manager) {
	t.Helper()
	var ref atomic.Pointer[Core]
	m := offline.New(offline.Options{Settings: offline.Settings{Folder: folder},
		Client: func() *subsonic.Client {
			if c := ref.Load(); c != nil {
				return c.Client()
			}
			return nil
		},
		Online: func() bool { c := ref.Load(); return c != nil && c.Online() }, Logf: t.Logf})
	c, err := New(Options{AudioOutput: "null", Volume: 0, Gapless: true, Scrobble: true, Keychain: kc, Seed: 9,
		QueueFile: queueFile, RememberQueue: true, Offline: m, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ref.Store(c)
	t.Cleanup(func() { c.Close(); m.Close() })
	return c, m
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Downloaded songs play from their files: with the server stopped the app starts, the kept queue comes back,
// plays, shows lyrics and gives consumers the artwork; when the server is back, the connection says so.
func TestOfflineStartPlaysDownloads(t *testing.T) {
	srv := newRestartable(t)
	folder := t.TempDir()
	queueFile := filepath.Join(t.TempDir(), "queue.json")
	kc := &memKeychain{m: map[string][]byte{}}
	a, ma := newOfflineCore(t, kc, folder, queueFile)
	if err := a.SignIn(context.Background(), srv.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	if err := ma.Add(context.Background(), offline.KindAlbum, "al-1", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the album", 20*time.Second, func() bool { c := ma.Kept(offline.KindAlbum, "al-1"); return c != nil && c.Done == c.Total })
	_, songs, _ := a.Client().Album(context.Background(), "al-1")
	streams := srv.mock.Requests("stream")
	if err := a.PlaySongsFrom(songs, 1, &Origin{View: "album", ID: "al-1"}); err != nil {
		t.Fatal(err)
	}
	waitNP(t, a, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" })
	time.Sleep(300 * time.Millisecond)
	if n := srv.mock.Requests("stream") - streams; n != 0 {
		t.Errorf("downloaded songs were streamed (%d requests)", n)
	}
	a.Close()
	ma.Close()

	srv.stop()
	b, mb := newOfflineCore(t, kc, folder, queueFile)
	waitFor(t, "the core to see the server is gone", 15*time.Second, func() bool { return !b.Connection().Online })
	q := b.Queue()
	if len(q.Items) != len(songs) || q.Items[q.Index].Song.ID != songs[1].ID || q.Origin == nil {
		t.Fatalf("restored queue: %d items at %d, origin %v", len(q.Items), q.Index, q.Origin)
	}
	b.Play()
	waitNP(t, b, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" && np.Position > 0.3 })
	if np := b.NowPlaying(); np.Problem != "" {
		t.Errorf("problem offline: %q", np.Problem)
	}
	// the next song is reached too (from its file)
	b.Next()
	waitNP(t, b, 5*time.Second, func(np NowPlaying) bool {
		return np.Playback == "playing" && np.Song != nil && np.Song.ID == songs[2].ID
	})
	// lyrics kept with the download
	withLyrics := ""
	for _, s := range songs {
		if l, ok := mb.Lyrics(s.ID); ok && l != nil && len(l.Lines) > 0 {
			withLyrics = s.ID
			break
		}
	}
	if withLyrics == "" {
		t.Fatal("no song of the album has lyrics kept")
	}
	for _, it := range b.Queue().Items {
		if it.Song.ID == withLyrics {
			b.JumpTo(it.UID)
		}
	}
	waitFor(t, "lyrics offline", 5*time.Second, func() bool { l := b.Lyrics(); return l.Lyrics != nil && len(l.Lyrics.Lines) > 0 })
	// the media source's artwork offline
	dir, _ := os.MkdirTemp("/tmp", "gm")
	os.Chmod(dir, 0o700)
	defer os.RemoveAll(dir)
	if err := b.StartSource(SourceOptions{Folder: dir, Checker: ms.SameUserOnly()}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cons, _, err := ms.Dial(ctx, dir, SourceID, ms.SameUserOnly(), nil, ms.ConsumerInfo{ID: "dev.goob.bar", Name: "GoobBar"})
	if err != nil {
		t.Fatal(err)
	}
	defer cons.Close()
	r, err := cons.Request(ctx, map[string]any{"type": "getArtwork", "artworkId": songs[0].CoverArt, "maxSize": 300})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := base64.StdEncoding.DecodeString(r["data"].(string)); r["type"] != "artwork" || len(data) == 0 {
		t.Errorf("artwork offline: %v", r["type"])
	}
	// a song that isn't downloaded can't play offline: a calm problem, not a hang
	if err := b.PlaySongs([]subsonic.Song{{ID: "tr-0100", Title: "x", Duration: 10}}, 0); err != nil {
		t.Fatal(err)
	}
	waitNP(t, b, 10*time.Second, func(np NowPlaying) bool { return np.Problem != "" })
	if p := b.NowPlaying().Problem; !strings.Contains(p, "aren't downloaded") {
		t.Errorf("problem: %q", p)
	}
	// the server comes back
	srv.start()
	if !b.CheckServer() || !b.Connection().Online {
		t.Error("the server is back but the core doesn't know")
	}
}

// A hand-over finds downloaded songs without asking the server.
func TestHandOverPrefersDownloads(t *testing.T) {
	srv := newRestartable(t)
	kc := &memKeychain{m: map[string][]byte{}}
	a, ma := newOfflineCore(t, kc, t.TempDir(), filepath.Join(t.TempDir(), "queue.json"))
	if err := a.SignIn(context.Background(), srv.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	if err := ma.Add(context.Background(), offline.KindAlbum, "al-1", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the album", 20*time.Second, func() bool { c := ma.Kept(offline.KindAlbum, "al-1"); return c != nil && c.Done == c.Total })
	_, songs, _ := a.Client().Album(context.Background(), "al-1")
	searches := srv.mock.Requests("search3")
	var items []ms.PlayItem
	for _, s := range songs[:3] {
		items = append(items, ms.PlayItem{Title: s.Title, Artist: s.Artist})
	}
	r, err := a.PlayItems(context.Background(), ms.PlayItems{Items: items, Paused: true})
	if err != nil || r.Started != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	waitFor(t, "the rest", 5*time.Second, func() bool { return len(a.Queue().Items) == 3 })
	if n := srv.mock.Requests("search3") - searches; n != 0 {
		t.Errorf("the server was searched %d times for downloaded songs", n)
	}
}
