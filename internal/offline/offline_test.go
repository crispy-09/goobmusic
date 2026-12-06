package offline

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/subsonic"
)

var mockDir string

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "goobmusic-offline-test")
	mockDir = filepath.Join(dir, "lib")
	if _, err := mocksubsonic.New(mockDir); err != nil { // generates the files once
		panic(err)
	}
	retryBase = 300 * time.Millisecond
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// env is one test's server, client and manager.
type env struct {
	t      *testing.T
	mock   *mocksubsonic.Server
	srv    *httptest.Server
	cl     *subsonic.Client
	m      *Manager
	folder string
	online atomic.Bool
	free   atomic.Int64
}

func newEnv(t *testing.T, s Settings) *env {
	t.Helper()
	e := &env{t: t}
	var err error
	if e.mock, err = mocksubsonic.New(mockDir); err != nil { // its own server: tests change what it holds
		t.Fatal(err)
	}
	e.srv = httptest.NewServer(e.mock.Handler())
	t.Cleanup(e.srv.Close)
	auth, _ := subsonic.NewAuth(e.srv.URL, mocksubsonic.User, mocksubsonic.Password)
	e.cl = subsonic.New(auth)
	if s.Folder == "" {
		s.Folder = t.TempDir()
	}
	e.folder = s.Folder
	e.online.Store(true)
	e.free.Store(1 << 50)
	e.m = e.manager(s)
	return e
}

func (e *env) manager(s Settings) *Manager {
	m := New(Options{Settings: s, Client: func() *subsonic.Client { return e.cl }, Online: e.online.Load,
		FreeSpace: func(string) (int64, error) { return e.free.Load(), nil }, Logf: e.t.Logf})
	m.SetAccount(e.cl.Auth().Server, e.cl.Auth().User)
	e.t.Cleanup(m.Close)
	return m
}

// wait waits until cond holds (checked every 20 ms) or fails after d.
func (e *env) wait(what string, d time.Duration, cond func() bool) {
	e.t.Helper()
	end := time.Now().Add(d)
	for !cond() {
		if time.Now().After(end) {
			e.t.Fatalf("timed out waiting for %s; status %+v", what, e.m.Status())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (e *env) add(kind, id string, keep bool) {
	e.t.Helper()
	if err := e.m.Add(context.Background(), kind, id, keep); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) allDone(kind, id string) func() bool {
	return func() bool {
		c := e.m.Kept(kind, id)
		return c != nil && c.Done == c.Total && len(e.m.Status().Active) == 0
	}
}

func sameFile(t *testing.T, a, b string) {
	t.Helper()
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	if err1 != nil || err2 != nil || !bytes.Equal(x, y) {
		t.Fatalf("%s differs from %s (%v %v, %d vs %d bytes)", a, b, err1, err2, len(x), len(y))
	}
}

func sha(path string) string {
	data, _ := os.ReadFile(path)
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func albumSongs(t *testing.T, cl *subsonic.Client, id string) []subsonic.Song {
	_, songs, err := cl.Album(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return songs
}

func TestDownloadAlbum(t *testing.T) {
	e := newEnv(t, Settings{})
	songs := albumSongs(t, e.cl, "al-1")
	before := e.mock.Requests("download")
	e.add(KindAlbum, "al-1", true)
	e.wait("the album", 20*time.Second, e.allDone(KindAlbum, "al-1"))
	if n := e.mock.Requests("download") - before; n != len(songs) {
		t.Errorf("%d downloads for %d songs", n, len(songs))
	}
	lyrics := 0
	for _, s := range songs {
		f := e.m.File(s.ID)
		if f == "" {
			t.Fatalf("%s not downloaded", s.ID)
		}
		sameFile(t, f, e.mock.SongFile(s.ID))
		if l, ok := e.m.Lyrics(s.ID); ok && l != nil {
			lyrics++
		}
	}
	if lyrics == 0 {
		t.Error("no lyrics kept")
	}
	e.wait("the cover", 5*time.Second, func() bool { _, ok := e.m.Cover(songs[0].CoverArt); return ok })
	// the downloaded library
	al, offSongs, ok := e.m.Album("al-1")
	if !ok || len(offSongs) != len(songs) || al.SongCount != len(songs) || al.Name == "" {
		t.Errorf("offline album: %v %d songs, %+v", ok, len(offSongs), al)
	}
	st := e.m.Status()
	if st.Songs != len(songs) || st.Used <= 0 || st.Waiting != 0 {
		t.Errorf("status %+v", st)
	}
	// downloading it again (or a song of it) fetches nothing
	e.add(KindAlbum, "al-1", true)
	e.add(KindSong, songs[0].ID, false)
	time.Sleep(300 * time.Millisecond)
	if n := e.mock.Requests("download") - before; n != len(songs) {
		t.Errorf("downloaded again: %d requests", n)
	}
	// removing the album keeps the song downloaded on its own
	e.m.Remove(KindAlbum, "al-1")
	if e.m.File(songs[0].ID) == "" || e.m.File(songs[1].ID) != "" {
		t.Error("remove: wrong songs kept")
	}
	if _, err := os.Stat(filepath.Join(e.m.dir, songPath(songs[1].ID, songs[1].Suffix))); !os.IsNotExist(err) {
		t.Error("removed song's file is still there")
	}
}

func TestInterruptedDownloadResumes(t *testing.T) {
	e := newEnv(t, Settings{})
	id := albumSongs(t, e.cl, "al-1")[1].ID
	orig := e.mock.SongFile(id)
	fi, _ := os.Stat(orig)
	cut := fi.Size() / 3
	e.mock.CutDownloads(cut)
	defer e.mock.CutDownloads(0)
	retryBase = time.Hour // no retry until asked
	defer func() { retryBase = 300 * time.Millisecond }()
	e.add(KindSong, id, false)
	part := filepath.Join(e.m.dir, songPath(id, "flac")) + ".part"
	if s := e.m.ix.Songs[id]; s != nil {
		part = filepath.Join(e.m.dir, songPath(id, s.Meta.Suffix)) + ".part"
	}
	e.wait("the cut", 10*time.Second, func() bool {
		p, err := os.Stat(part)
		return err == nil && p.Size() == cut && len(e.m.Status().Active) == 0
	})
	e.mock.CutDownloads(0)
	e.m.Retry("")
	e.wait("the rest", 10*time.Second, func() bool { return e.m.File(id) != "" })
	if r := e.mock.LastStream().Get("_range"); r == "" {
		t.Error("the second request didn't resume (no Range)")
	} else {
		t.Logf("resumed with %s", r)
	}
	sameFile(t, e.m.File(id), orig)
	if got := e.m.ix.Songs[id].SHA256; got != sha(orig) {
		t.Error("checksum differs")
	}
}

// A crash mid-file: the folder as it was at that moment (part written, index maybe not) is opened again.
func TestCrashMidFile(t *testing.T) {
	e := newEnv(t, Settings{})
	songs := albumSongs(t, e.cl, "al-1")
	id := songs[0].ID
	e.mock.SetDownloadRate(200 << 10)
	e.add(KindSong, id, false)
	part := filepath.Join(e.m.dir, songPath(id, songs[0].Suffix)) + ".part"
	e.wait("some bytes", 10*time.Second, func() bool { p, err := os.Stat(part); return err == nil && p.Size() > 100<<10 })
	e.m.saveNow()
	// copy the folder now: that is what a crash leaves
	crashed := t.TempDir()
	if _, err := copyTree(e.folder, crashed); err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.mock.SetDownloadRate(0)
	m2 := e.manager(Settings{Folder: crashed})
	e.m = m2
	e.wait("the download after the crash", 10*time.Second, func() bool { return m2.File(id) != "" })
	sameFile(t, m2.File(id), e.mock.SongFile(id))
	if r := e.mock.LastStream().Get("_range"); r == "" {
		t.Error("restarted from the beginning instead of resuming")
	}
	// no stray parts left
	filepath.WalkDir(crashed, func(p string, d os.DirEntry, err error) error {
		if filepath.Ext(p) == ".part" {
			t.Errorf("stray part %s", p)
		}
		return nil
	})
}

func TestPauseKeepsThePart(t *testing.T) {
	e := newEnv(t, Settings{})
	songs := albumSongs(t, e.cl, "al-1")
	id := songs[2].ID
	e.mock.SetDownloadRate(200 << 10)
	defer e.mock.SetDownloadRate(0)
	e.add(KindSong, id, false)
	part := filepath.Join(e.m.dir, songPath(id, songs[2].Suffix)) + ".part"
	e.wait("some bytes", 10*time.Second, func() bool { p, err := os.Stat(part); return err == nil && p.Size() > 50<<10 })
	e.m.Pause("", true)
	e.wait("the pause", 5*time.Second, func() bool { return len(e.m.Status().Active) == 0 })
	p, _ := os.Stat(part)
	if p == nil || p.Size() == 0 {
		t.Fatal("pause dropped the part")
	}
	time.Sleep(200 * time.Millisecond)
	if e.m.File(id) != "" || len(e.m.Status().Active) != 0 {
		t.Fatal("downloaded while paused")
	}
	e.mock.SetDownloadRate(0)
	e.m.Pause("", false)
	e.wait("the resume", 10*time.Second, func() bool { return e.m.File(id) != "" })
	sameFile(t, e.m.File(id), e.mock.SongFile(id))
}

func TestChangedFileOnServer(t *testing.T) {
	e := newEnv(t, Settings{})
	id := albumSongs(t, e.cl, "al-3")[0].ID
	e.add(KindAlbum, "al-3", true)
	e.wait("the album", 20*time.Second, e.allDone(KindAlbum, "al-3"))
	old := sha(e.m.File(id))
	if err := e.mock.ReplaceSongFile(id, bytes.Repeat([]byte{0}, 4096)); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.m.File(id) == "" {
		t.Fatal("the old copy should play until the new one is there")
	}
	e.wait("the new file", 10*time.Second, func() bool {
		s := e.m.SongStates()[id]
		return s == "done" && sha(e.m.File(id)) != old
	})
	sameFile(t, e.m.File(id), e.mock.SongFile(id))
}

func TestKeptPlaylistFollowsTheServer(t *testing.T) {
	e := newEnv(t, Settings{})
	ctx := context.Background()
	pl, err := e.cl.CreatePlaylist(ctx, "Offline test", "tr-0001", "tr-0002", "tr-0003")
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := e.cl.CreatePlaylist(ctx, "Offline frozen", "tr-0004", "tr-0005")
	if err != nil {
		t.Fatal(err)
	}
	e.add(KindPlaylist, pl.ID, true)
	e.add(KindPlaylist, frozen.ID, false)
	e.wait("the playlists", 20*time.Second, func() bool { return e.allDone(KindPlaylist, pl.ID)() && e.allDone(KindPlaylist, frozen.ID)() })
	// on the server: tr-0002 leaves the kept playlist, tr-0006 joins; tr-0005 leaves the frozen one
	edit := func(id string, v url.Values) {
		u := e.cl.URL("updatePlaylist", v)
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	edit(pl.ID, url.Values{"playlistId": {pl.ID}, "songIndexToRemove": {"1"}, "songIdToAdd": {"tr-0006"}})
	edit(frozen.ID, url.Values{"playlistId": {frozen.ID}, "songIndexToRemove": {"1"}})
	if err := e.m.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	e.wait("the new song", 10*time.Second, func() bool { return e.m.File("tr-0006") != "" })
	if e.m.File("tr-0002") != "" {
		t.Error("a song removed on the server is still kept")
	}
	if e.m.File("tr-0005") == "" {
		t.Error("a playlist not kept in step lost a song")
	}
	_, songs, _ := e.m.Playlist(pl.ID)
	if len(songs) != 3 || songs[2].ID != "tr-0006" {
		t.Errorf("offline playlist order: %v", songs)
	}
}

func TestRemovedSong(t *testing.T) {
	e := newEnv(t, Settings{})
	e.add(KindSong, "tr-0030", true)
	e.add(KindSong, "tr-0031", false)
	e.wait("the songs", 10*time.Second, func() bool { return e.m.File("tr-0030") != "" && e.m.File("tr-0031") != "" })
	e.mock.RemoveSong("tr-0030")
	e.mock.RemoveSong("tr-0031")
	goneAfter = 0
	defer func() { goneAfter = 12 * time.Hour }()
	for i := 0; i < goneChecks; i++ {
		if i > 0 && e.m.File("tr-0030") == "" {
			t.Fatalf("dropped after %d answers", i)
		}
		if err := e.m.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if e.m.File("tr-0030") != "" {
		t.Error("a song gone from the server is still kept (kept in step)")
	}
	if e.m.File("tr-0031") == "" {
		t.Error("a song not kept in step was dropped")
	}
	// a song the server no longer has can't be downloaded: it fails, it isn't retried forever
	e.add(KindAlbum, "al-4", false)
	e.m.mu.Lock()
	e.m.ix.Collections["album:al-4"].SongIDs = append(e.m.ix.Collections["album:al-4"].SongIDs, "tr-0030")
	e.m.ix.Songs["tr-0030"] = &Song{Meta: subsonic.Song{ID: "tr-0030", Suffix: "flac"}}
	e.m.mu.Unlock()
	e.m.kick()
	e.wait("the album", 20*time.Second, func() bool {
		c := e.m.Kept(KindAlbum, "al-4")
		return c != nil && c.Failed == 1 && c.Done == c.Total-1
	})
}

func TestDiskLimit(t *testing.T) {
	e := newEnv(t, Settings{})
	songs := albumSongs(t, e.cl, "al-5")
	var two int64
	for _, s := range songs[:2] {
		two += s.Size
	}
	e.m.Configure(Settings{Folder: e.folder, Limit: two + two/4})
	e.add(KindAlbum, "al-5", true)
	e.wait("the limit", 20*time.Second, func() bool { st := e.m.Status(); return st.Problem == "limit" && len(st.Active) == 0 })
	st := e.m.Status()
	if st.Used > two+two/4 || st.Songs < 1 {
		t.Errorf("used %d of a %d limit, %d songs", st.Used, two+two/4, st.Songs)
	}
	t.Logf("limit %d: %d songs, %d bytes", two+two/4, st.Songs, st.Used)
	// raising the limit goes on
	e.m.Configure(Settings{Folder: e.folder})
	e.wait("the rest", 20*time.Second, e.allDone(KindAlbum, "al-5"))
	// the disk's reserve: nothing starts when the disk would have less than Reserve free
	e.free.Store(Reserve + 1000)
	e.add(KindAlbum, "al-6", true)
	e.wait("the disk check", 10*time.Second, func() bool { return e.m.Status().Problem == "disk" })
	if c := e.m.Kept(KindAlbum, "al-6"); c.Done != 0 {
		t.Errorf("downloaded %d songs past the disk's reserve", c.Done)
	}
	// no stray parts from the refused songs
	filepath.WalkDir(e.m.dir, func(p string, d os.DirEntry, err error) error {
		if fi, err := os.Stat(p); err == nil && filepath.Ext(p) == ".part" && fi.Size() > 0 {
			t.Errorf("part written past the limit: %s", p)
		}
		return nil
	})
}

func TestOfflineStart(t *testing.T) {
	e := newEnv(t, Settings{})
	e.add(KindAlbum, "al-1", true)
	e.add(KindPlaylist, "pl-1", true)
	e.add(KindLiked, "", true)
	e.wait("the downloads", 30*time.Second, func() bool {
		return e.allDone(KindAlbum, "al-1")() && e.allDone(KindPlaylist, "pl-1")() && e.allDone(KindLiked, "")()
	})
	time.Sleep(200 * time.Millisecond) // covers, lyrics
	e.m.Close()
	e.srv.Close()
	e.online.Store(false)
	m := e.manager(Settings{Folder: e.folder})
	e.m = m
	if _, songs, ok := m.Album("al-1"); !ok || len(songs) == 0 || m.File(songs[0].ID) == "" {
		t.Fatal("album not there offline")
	}
	if _, songs, ok := m.Playlist("pl-1"); !ok || len(songs) == 0 {
		t.Fatal("playlist not there offline")
	}
	if len(m.Liked().Songs) == 0 || len(m.Albums("")) == 0 || len(m.Artists()) == 0 || len(m.Songs()) == 0 || len(m.Playlists()) == 0 {
		t.Fatal("the downloaded library is incomplete offline")
	}
	if r := m.Search("bracket"); len(r.Songs) == 0 {
		t.Error("offline search found nothing")
	}
	lyrics := 0
	for _, s := range m.Songs() {
		if l, ok := m.Lyrics(s.ID); ok && l != nil {
			lyrics++
		}
		if _, ok := m.Cover(s.CoverArt); !ok {
			t.Errorf("no cover kept for %s", s.ID)
		}
	}
	if lyrics == 0 {
		t.Error("no lyrics offline")
	}
	if st := m.Status(); st.Problem != "offline" && st.Waiting != 0 {
		t.Errorf("status offline: %+v", st)
	}
}

func TestFilesCheckedAtStart(t *testing.T) {
	e := newEnv(t, Settings{})
	songs := albumSongs(t, e.cl, "al-1")
	e.add(KindAlbum, "al-1", true)
	e.wait("the album", 20*time.Second, e.allDone(KindAlbum, "al-1"))
	e.m.Close()
	// one file cut short, one removed, one with a byte changed, and a stray file
	f0 := filepath.Join(e.m.dir, songPath(songs[0].ID, songs[0].Suffix))
	f1 := filepath.Join(e.m.dir, songPath(songs[1].ID, songs[1].Suffix))
	f2 := filepath.Join(e.m.dir, songPath(songs[2].ID, songs[2].Suffix))
	os.Truncate(f0, 100)
	os.Remove(f1)
	data, _ := os.ReadFile(f2)
	data[len(data)/2] ^= 0xff
	os.WriteFile(f2, data, 0o600)
	stray := filepath.Join(e.m.dir, "songs", "zz", "stray.flac")
	os.MkdirAll(filepath.Dir(stray), 0o700)
	os.WriteFile(stray, []byte("x"), 0o600)
	m := e.manager(Settings{Folder: e.folder})
	e.m = m
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Error("stray file kept")
	}
	e.wait("the two refetched", 10*time.Second, func() bool { return m.File(songs[0].ID) != "" && m.File(songs[1].ID) != "" })
	if bad := m.Verify(context.Background()); bad != 1 {
		t.Errorf("Verify found %d bad files, want 1", bad)
	}
	e.wait("the changed one refetched", 10*time.Second, func() bool { return m.File(songs[2].ID) != "" })
	for _, s := range songs {
		sameFile(t, m.File(s.ID), e.mock.SongFile(s.ID))
	}
}

func TestTranscodedDownloads(t *testing.T) {
	e := newEnv(t, Settings{Format: "mp3", Bitrate: 128})
	e.add(KindSong, "tr-0040", false)
	e.wait("the song", 10*time.Second, func() bool { return e.m.File("tr-0040") != "" })
	q := e.mock.LastStream()
	if q.Get("_endpoint") != "stream" || q.Get("format") != "mp3" || q.Get("maxBitRate") != "128" {
		t.Errorf("asked %v", q)
	}
	if filepath.Ext(e.m.File("tr-0040")) != ".mp3" || e.m.ix.Songs["tr-0040"].Format != "mp3@128" {
		t.Errorf("file %s, format %s", e.m.File("tr-0040"), e.m.ix.Songs["tr-0040"].Format)
	}
	// originals come from download
	e.m.Configure(Settings{Folder: e.folder})
	e.add(KindSong, "tr-0041", false)
	e.wait("the original", 10*time.Second, func() bool { return e.m.File("tr-0041") != "" })
	if q := e.mock.LastStream(); q.Get("_endpoint") != "download" || q.Get("format") != "" {
		t.Errorf("asked %v", q)
	}
}

func TestScrobblesKeptOffline(t *testing.T) {
	e := newEnv(t, Settings{})
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	e.m.QueueScrobble(e.cl.Auth(), "tr-0050", at)
	e.m.QueueScrobble(e.cl.Auth(), "tr-0051", at.Add(time.Minute))
	e.m.Close()
	m := e.manager(Settings{Folder: e.folder}) // kept across a restart
	e.m = m
	if m.PendingScrobbles() != 2 {
		t.Fatalf("%d pending", m.PendingScrobbles())
	}
	before := len(e.mock.Scrobbles())
	if n := m.FlushScrobbles(context.Background(), e.cl); n != 2 {
		t.Fatalf("sent %d", n)
	}
	got := e.mock.Scrobbles()[before:]
	if len(got) != 2 || got[0].ID != "tr-0050" || !got[0].Submission || got[0].Time != at.UnixMilli() {
		t.Errorf("scrobbles %+v", got)
	}
	if m.PendingScrobbles() != 0 {
		t.Error("still pending")
	}
}

func TestMoveFolder(t *testing.T) {
	e := newEnv(t, Settings{})
	e.add(KindSong, "tr-0060", false)
	e.wait("the song", 10*time.Second, func() bool { return e.m.File("tr-0060") != "" })
	to := filepath.Join(t.TempDir(), "elsewhere")
	e.m.Configure(Settings{Folder: to})
	e.wait("the move", 10*time.Second, func() bool {
		f := e.m.File("tr-0060")
		return f != "" && filepath.HasPrefix(f, to)
	})
	sameFile(t, e.m.File("tr-0060"), e.mock.SongFile("tr-0060"))
}

// A metered network holds downloads back (keeping the part) apart from the user's Pause, and they go on once the
// network is unmetered again.
func TestMeteredHoldsDownloads(t *testing.T) {
	e := newEnv(t, Settings{})
	songs := albumSongs(t, e.cl, "al-1")
	id := songs[3].ID
	e.mock.SetDownloadRate(200 << 10)
	defer e.mock.SetDownloadRate(0)
	e.add(KindSong, id, false)
	part := filepath.Join(e.m.dir, songPath(id, songs[3].Suffix)) + ".part"
	e.wait("some bytes", 10*time.Second, func() bool { p, err := os.Stat(part); return err == nil && p.Size() > 50<<10 })
	e.m.SetMetered(true)
	e.wait("the hold", 5*time.Second, func() bool { return len(e.m.Status().Active) == 0 })
	if st := e.m.Status(); !st.Metered || st.Paused || st.Waiting != 1 {
		t.Fatalf("status while metered: %+v", st)
	}
	if p, _ := os.Stat(part); p == nil || p.Size() == 0 {
		t.Fatal("the hold dropped the part")
	}
	// new downloads wait too, and the user's Pause all and Resume all don't undo the hold
	e.add(KindSong, songs[1].ID, false)
	e.m.Pause("", true)
	e.m.Pause("", false)
	time.Sleep(300 * time.Millisecond)
	if e.m.File(id) != "" || e.m.File(songs[1].ID) != "" || len(e.m.Status().Active) != 0 {
		t.Fatal("downloaded while metered")
	}
	// and lifting the hold doesn't undo the user's pause
	e.m.Pause("", true)
	e.m.SetMetered(false)
	time.Sleep(300 * time.Millisecond)
	if st := e.m.Status(); st.Metered || !st.Paused || len(st.Active) != 0 {
		t.Fatalf("status after the hold, paused by the user: %+v", st)
	}
	e.mock.SetDownloadRate(0)
	e.m.Pause("", false)
	e.wait("the resume", 10*time.Second, func() bool { return e.m.File(id) != "" && e.m.File(songs[1].ID) != "" })
	sameFile(t, e.m.File(id), e.mock.SongFile(id))
}
