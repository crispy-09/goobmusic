package offline

import (
	"context"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/subsonic"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("%s is gone: %v", path, err)
	}
}

// Changing the downloads folder moves GoobMusic's own account folders only: a folder of the user's with a
// 16-character name (as "Audio Music Apps"), a hex-named folder without the marker, and whatever a link in an
// account folder points to all stay, both when the folder is renamed and when it is copied (across disks).
func TestMoveOnlyOwnFolders(t *testing.T) {
	for _, viaCopy := range []bool{false, true} {
		name := "rename"
		if viaCopy {
			name = "copy"
		}
		t.Run(name, func(t *testing.T) {
			if viaCopy {
				renameDir = func(string, string) error { return os.ErrPermission }
				defer func() { renameDir = os.Rename }()
			}
			e := newEnv(t, Settings{})
			e.add(KindSong, "tr-0060", false)
			e.wait("the song", 10*time.Second, func() bool { return e.m.File("tr-0060") != "" })
			outside := filepath.Join(t.TempDir(), "precious.txt")
			writeFile(t, outside, "the user's")
			userDir := filepath.Join(e.folder, "Audio Music Apps")
			writeFile(t, filepath.Join(userDir, "Sampler", "piano.wav"), "the user's")
			hexDir := filepath.Join(e.folder, "0123456789abcdef")
			writeFile(t, filepath.Join(hexDir, "notes.txt"), "the user's")
			link := filepath.Join(e.m.dir, "songs", "zz", "link.flac")
			os.MkdirAll(filepath.Dir(link), 0o700)
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			acct := filepath.Base(e.m.dir)
			to := filepath.Join(t.TempDir(), "elsewhere")
			e.m.Configure(Settings{Folder: to})
			e.wait("the move", 10*time.Second, func() bool {
				f := e.m.File("tr-0060")
				return f != "" && filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(f)))) == to
			})
			sameFile(t, e.m.File("tr-0060"), e.mock.SongFile("tr-0060"))
			mustExist(t, filepath.Join(userDir, "Sampler", "piano.wav"))
			mustExist(t, filepath.Join(hexDir, "notes.txt"))
			mustExist(t, outside)
			for _, n := range []string{"Audio Music Apps", "0123456789abcdef"} {
				if _, err := os.Lstat(filepath.Join(to, n)); err == nil {
					t.Errorf("%s was moved", n)
				}
			}
			if data, _ := os.ReadFile(outside); string(data) != "the user's" {
				t.Error("the link's target changed")
			}
			if viaCopy {
				// the link wasn't copied (nor followed) and stays in the old folder, the only thing left there
				mustExist(t, filepath.Join(e.folder, acct, "songs", "zz", "link.flac"))
			}
		})
	}
}

// The start's check of the files never deletes through a link, nor anything outside the account folder.
func TestStrayCleanupStaysInside(t *testing.T) {
	e := newEnv(t, Settings{})
	e.add(KindSong, "tr-0061", false)
	e.wait("the song", 10*time.Second, func() bool { return e.m.File("tr-0061") != "" })
	e.m.Close()
	ext := t.TempDir()
	writeFile(t, filepath.Join(ext, "a.flac"), "the user's")
	writeFile(t, filepath.Join(ext, "b.json"), "the user's")
	os.Symlink(filepath.Join(ext, "a.flac"), filepath.Join(e.m.dir, "songs", "zz-link.flac"))
	os.Symlink(ext, filepath.Join(e.m.dir, "songs", "linked-dir"))
	os.RemoveAll(filepath.Join(e.m.dir, "lyrics"))
	os.Symlink(ext, filepath.Join(e.m.dir, "lyrics"))
	stray := filepath.Join(e.m.dir, "songs", "zz", "stray.flac")
	writeFile(t, stray, "x")
	m := e.manager(Settings{Folder: e.folder})
	e.m = m
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Error("a stray file of GoobMusic's own was kept")
	}
	mustExist(t, filepath.Join(ext, "a.flac"))
	mustExist(t, filepath.Join(ext, "b.json"))
	if m.File("tr-0061") == "" {
		t.Error("the song was lost")
	}
}

// An index listing a path outside the account folder never makes GoobMusic delete it.
func TestIndexPathsOutsideAreNotDeleted(t *testing.T) {
	e := newEnv(t, Settings{})
	outside := filepath.Join(e.folder, "precious.txt")
	writeFile(t, outside, "the user's")
	e.m.mu.Lock()
	e.m.ix.Songs["evil"] = &Song{File: "../precious.txt", LyricsFile: "../../precious.txt"}
	e.m.collectLocked()
	e.m.mu.Unlock()
	mustExist(t, outside)
}

func TestPrepareFolder(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty")
	os.Mkdir(empty, 0o700)
	writeFile(t, filepath.Join(empty, ".DS_Store"), "")
	if got, err := PrepareFolder(empty); err != nil || got != empty {
		t.Errorf("an empty folder: %q %v", got, err)
	}
	if got, err := PrepareFolder(filepath.Join(root, "new")); err != nil || got != filepath.Join(root, "new") {
		t.Errorf("a new folder: %q %v", got, err)
	}
	music := filepath.Join(root, "Music")
	writeFile(t, filepath.Join(music, "Audio Music Apps", "x.wav"), "x")
	if got, err := PrepareFolder(music); err != nil || got != filepath.Join(music, DownloadsSubfolder) {
		t.Errorf("a folder holding other files: %q %v", got, err)
	}
	writeFile(t, filepath.Join(music, DownloadsSubfolder, "mine.txt"), "x")
	if _, err := PrepareFolder(music); err == nil {
		t.Error("a subfolder holding other files was accepted")
	}
	// a folder holding only GoobMusic's account folders is used as it is
	ours := filepath.Join(root, "ours")
	writeFile(t, filepath.Join(ours, "0123456789abcdef", markerName), markerText)
	if got, err := PrepareFolder(ours); err != nil || got != ours {
		t.Errorf("a downloads folder: %q %v", got, err)
	}
}

// When downloads get no answer while the core still thinks the server answers, the scheduler holds back: over
// 5 s only a handful of attempts, each told to the core's reachability.
func TestBackOffWhenTheServerDoesNotAnswer(t *testing.T) {
	cases := map[string]func(e *env){
		"port closed": func(e *env) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().String()
			ln.Close() // nothing listens there now
			auth, _ := subsonic.NewAuth("http://"+addr, mocksubsonic.User, mocksubsonic.Password)
			e.cl = subsonic.New(auth)
		},
		"503 on downloads": func(e *env) {
			e.mock.SetStreamHook(func(w http.ResponseWriter, r *http.Request) bool {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return true
			})
		},
		"500 on downloads": func(e *env) {
			e.mock.SetStreamHook(func(w http.ResponseWriter, r *http.Request) bool {
				http.Error(w, "broken", http.StatusInternalServerError)
				return true
			})
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, Settings{})
			var reported, attempts atomic.Int32
			e.m.Close()
			var mu sync.Mutex
			cl := e.cl
			e.m = New(Options{Settings: Settings{Folder: e.folder},
				Client:    func() *subsonic.Client { mu.Lock(); defer mu.Unlock(); return cl },
				Online:    func() bool { return true },
				NetResult: func(err error) { reported.Add(1) },
				FreeSpace: func(string) (int64, error) { return 1 << 50, nil },
				Logf: func(f string, a ...any) {
					if strings.Contains(f, "didn't answer") || strings.Contains(f, "download failed") {
						attempts.Add(1)
					}
				}})
			t.Cleanup(e.m.Close)
			e.m.SetAccount(e.cl.Auth().Server, e.cl.Auth().User)
			e.m.Pause("", true)
			e.add(KindAlbum, "al-2", true) // the album's details come first, then the server breaks
			breakIt(e)
			mu.Lock()
			cl = e.cl
			mu.Unlock()
			before := e.mock.Requests("download")
			e.m.Pause("", false)
			time.Sleep(5 * time.Second)
			n := int(attempts.Load())
			t.Logf("%d attempts in 5 s (%d reached the server), %d told to the core", n, e.mock.Requests("download")-before, reported.Load())
			if n == 0 || n > 8 {
				t.Errorf("%d attempts in 5 s", n)
			}
			if name != "500 on downloads" && reported.Load() == 0 {
				t.Error("the core wasn't told")
			}
			if st := e.m.Status(); st.Problem != "offline" || st.Failed != 0 {
				t.Errorf("status %+v", st)
			}
			if name == "503 on downloads" { // the server answers again: Try again goes on at once
				e.mock.SetStreamHook(nil)
				e.m.Retry("")
				e.wait("the album", 10*time.Second, e.allDone(KindAlbum, "al-2"))
			}
		})
	}
}

// snapshot is every file under dir with its contents' hash.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, p)
			out[rel] = sha(p)
		}
		return nil
	})
	return out
}

func downloadedAlbum(t *testing.T) (*env, []string) {
	e := newEnv(t, Settings{})
	e.add(KindAlbum, "al-1", true)
	e.wait("the album", 20*time.Second, e.allDone(KindAlbum, "al-1"))
	time.Sleep(300 * time.Millisecond) // covers, lyrics
	var ids []string
	for _, s := range albumSongs(t, e.cl, "al-1") {
		ids = append(ids, s.ID)
	}
	e.m.Close()
	return e, ids
}

// An index written by a newer GoobMusic: everything is left as it is and downloads say why they can't be used.
func TestNewerIndexLeftAlone(t *testing.T) {
	e, ids := downloadedAlbum(t)
	path := filepath.Join(e.m.dir, "index.json")
	data, _ := os.ReadFile(path)
	newer := strings.Replace(string(data), `"version":1`, `"version":2`, 1)
	os.WriteFile(path, []byte(newer), 0o600)
	writeFile(t, filepath.Join(e.m.dir, "songs", "zz", "from-the-future.flac"), "x")
	before := snapshot(t, e.folder)
	m := e.manager(Settings{Folder: e.folder})
	e.m = m
	if st := m.Status(); st.Problem != "newer" {
		t.Errorf("status %+v", st)
	}
	if m.File(ids[0]) != "" {
		t.Error("a newer index was used")
	}
	if err := m.Add(context.Background(), KindSong, ids[0], false); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("Add: %v", err)
	}
	m.RemoveAll()
	m.Close()
	if after := snapshot(t, e.folder); !maps.Equal(before, after) {
		t.Errorf("files changed: %d before, %d after", len(before), len(after))
	}
}

// An index that can't be read: kept aside, nothing deleted, the last good copy used when there is one, else the
// songs found again from their files (and named by the server at the next sync).
func TestUnreadableIndex(t *testing.T) {
	for _, withBackup := range []bool{true, false} {
		t.Run(map[bool]string{true: "backup", false: "no backup"}[withBackup], func(t *testing.T) {
			e, ids := downloadedAlbum(t)
			path := filepath.Join(e.m.dir, "index.json")
			e.manager(Settings{Folder: e.folder}).Close() // a start keeps a copy of a good index
			if !withBackup {
				os.Remove(path + ".bak")
			} else if _, err := os.Stat(path + ".bak"); err != nil {
				t.Fatal("no backup of the index was kept")
			}
			data, _ := os.ReadFile(path)
			os.WriteFile(path, data[:len(data)/2], 0o600) // cut short
			writeFile(t, filepath.Join(e.m.dir, "songs", "zz", "unknown.flac"), "x")
			before := snapshot(t, e.m.dir)
			m := e.manager(Settings{Folder: e.folder})
			e.m = m
			for _, id := range ids {
				if m.File(id) == "" {
					t.Errorf("%s lost", id)
				}
			}
			after := snapshot(t, m.dir)
			for rel := range before {
				if _, ok := after[rel]; !ok && rel != "index.json" {
					t.Errorf("%s was deleted", rel)
				}
			}
			aside, _ := filepath.Glob(path + ".unreadable-*")
			if len(aside) != 1 {
				t.Errorf("the unreadable index wasn't kept aside: %v", aside)
			}
			if withBackup {
				if c := m.Kept(KindAlbum, "al-1"); c == nil || c.Done != len(ids) {
					t.Errorf("the backup wasn't used: %+v", c)
				}
				return
			}
			if err := m.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
			if c := m.Kept(KindSong, ids[0]); c == nil || c.Name == "" || c.Done != 1 {
				t.Errorf("recovered song: %+v", c)
			}
			if m.Status().Waiting != 0 {
				t.Errorf("recovered songs fetched again: %+v", m.Status())
			}
		})
	}
}

// The folder gone (a disk unplugged), at start or while open: nothing in the index changes, nothing is deleted,
// nothing is made in its place, and everything comes back when it returns.
func TestFolderGone(t *testing.T) {
	scanEvery = 100 * time.Millisecond
	defer func() { scanEvery = 10 * time.Second }()
	disk := t.TempDir()
	folder := filepath.Join(disk, "Disk", "GoobMusic")
	os.MkdirAll(folder, 0o700)
	e := newEnv(t, Settings{Folder: folder})
	e.add(KindAlbum, "al-1", true)
	e.wait("the album", 20*time.Second, e.allDone(KindAlbum, "al-1"))
	time.Sleep(300 * time.Millisecond)
	id := albumSongs(t, e.cl, "al-1")[0].ID
	e.m.Close()
	before := snapshot(t, folder)
	unplug := func() {
		if err := os.Rename(filepath.Join(disk, "Disk"), filepath.Join(disk, "Away")); err != nil {
			t.Fatal(err)
		}
	}
	plug := func() {
		if err := os.Rename(filepath.Join(disk, "Away"), filepath.Join(disk, "Disk")); err != nil {
			t.Fatal(err)
		}
	}
	// at start
	unplug()
	m := e.manager(Settings{Folder: folder})
	e.m = m
	if st := m.Status(); st.Problem != "unavailable" || m.File(id) != "" {
		t.Errorf("status with the disk away: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(disk, "Disk")); err == nil {
		t.Error("a folder was made where the disk was")
	}
	plug()
	e.wait("the folder back", 5*time.Second, func() bool { return m.File(id) != "" })
	// while open, and during a check of the files
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	unplug()
	if bad := m.Verify(ctx); bad != 0 {
		t.Errorf("Verify found %d bad files on a missing disk", bad)
	}
	e.wait("the folder noticed gone", 5*time.Second, func() bool { return m.Status().Problem == "unavailable" })
	m.Sync(context.Background())
	time.Sleep(300 * time.Millisecond)
	plug()
	e.wait("the folder back", 5*time.Second, func() bool { return m.File(id) != "" })
	m.Close()
	after := snapshot(t, folder)
	delete(before, "index.json")
	delete(before, "index.json.bak")
	for rel, sum := range before {
		if after[rel] != sum {
			t.Errorf("%s changed or went", rel)
		}
	}
}

// Signing out or turning downloads off during "Check files" stops the check; it can be cancelled too.
func TestVerifyStopsWhenTheAccountGoes(t *testing.T) {
	e, _ := downloadedAlbum(t)
	m := e.manager(Settings{Folder: e.folder})
	e.m = m
	for i := 0; i < 20; i++ {
		done := make(chan int)
		go func() { done <- m.Verify(context.Background()) }()
		if i%2 == 0 {
			m.SetAccount("", "")
		} else {
			m.CancelVerify()
		}
		if bad := <-done; bad != 0 {
			t.Fatalf("%d bad files", bad)
		}
		m.SetAccount(e.cl.Auth().Server, e.cl.Auth().User)
	}
}

// One "not found" or one empty answer never removes files: only the same answer at later checks, over time; a
// large removal waits for the user (Remove / Keep); a few songs taken out go at once.
func TestServerRemovalsAreConfirmed(t *testing.T) {
	e := newEnv(t, Settings{})
	ctx := context.Background()
	ids := []string{"tr-0001", "tr-0002", "tr-0003", "tr-0004", "tr-0005", "tr-0006", "tr-0007", "tr-0008", "tr-0009", "tr-0010"}
	pl, err := e.cl.CreatePlaylist(ctx, "Removal test", ids...)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.cl.Star(ctx, true, ids[:5]...); err != nil {
		t.Fatal(err)
	}
	if err := e.cl.Star(ctx, false, ids[5:]...); err != nil { // the mock likes some songs from the start
		t.Fatal(err)
	}
	e.add(KindPlaylist, pl.ID, true)
	e.add(KindLiked, "", true)
	e.wait("the downloads", 30*time.Second, func() bool { return e.allDone(KindPlaylist, pl.ID)() && e.allDone(KindLiked, "")() })
	allThere := func(when string) {
		t.Helper()
		for _, id := range ids {
			if e.m.File(id) == "" {
				t.Fatalf("%s: %s was removed", when, id)
			}
		}
	}
	// the playlist "not found" and Liked answered empty, once: nothing changes; then they are back
	e.mock.SetPlaylistGone(pl.ID, true)
	e.cl.Star(ctx, false, ids[:5]...)
	e.m.Sync(ctx)
	allThere("one empty answer")
	e.mock.SetPlaylistGone(pl.ID, false)
	e.cl.Star(ctx, true, ids[:5]...)
	e.m.Sync(ctx)
	if c := e.m.Kept(KindPlaylist, pl.ID); c.Pending != 0 || c.Total != 10 {
		t.Errorf("after the playlist came back: %+v", c)
	}
	// gone at three checks, but within moments: still kept (the answers must span goneAfter)
	e.mock.SetPlaylistGone(pl.ID, true)
	for i := 0; i < goneChecks+1; i++ {
		e.m.Sync(ctx)
	}
	allThere("repeated answers within moments")
	// gone over time: held for the user, who keeps it (it stops following the server)
	e.m.mu.Lock()
	e.m.ix.Collections["playlist:"+pl.ID].GoneSince = time.Now().Add(-goneAfter - time.Minute)
	e.m.mu.Unlock()
	e.m.Sync(ctx)
	c := e.m.Kept(KindPlaylist, pl.ID)
	if c == nil || !c.PendingWhole || c.Pending != 10 {
		t.Fatalf("a gone playlist isn't held for the user: %+v", c)
	}
	allThere("held for the user")
	e.m.ResolvePending(c.Key, false)
	if c := e.m.Kept(KindPlaylist, pl.ID); c == nil || c.Keep || c.Pending != 0 {
		t.Errorf("kept: %+v", c)
	}
	allThere("the user kept it")
	e.mock.SetPlaylistGone(pl.ID, false)
	e.m.SetKeep(KindPlaylist, pl.ID, true)

	// six of ten songs taken out on the server: held; Remove drops them
	edit := func(v url.Values) {
		resp, err := http.Get(e.cl.URL("updatePlaylist", v))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	edit(url.Values{"playlistId": {pl.ID}, "songIndexToRemove": {"0", "1", "2", "3", "4", "5"}})
	e.m.Sync(ctx)
	c = e.m.Kept(KindPlaylist, pl.ID)
	if c.Pending != 6 || c.PendingWhole {
		t.Fatalf("six removals: %+v", c)
	}
	allThere("six removals held")
	e.m.ResolvePending(c.Key, true)
	for i, id := range ids {
		kept := e.m.File(id) != ""
		if want := i >= 6 || i < 5; kept != want { // the first five are still liked
			t.Errorf("%s kept %v", id, kept)
		}
	}
	// one more taken out: goes at once
	edit(url.Values{"playlistId": {pl.ID}, "songIndexToRemove": {"0"}})
	e.m.Sync(ctx)
	if c := e.m.Kept(KindPlaylist, pl.ID); c.Pending != 0 || c.Total != 3 || e.m.File("tr-0007") != "" {
		t.Errorf("a single removal: %+v", c)
	}
}

// Queued plays are dropped only when sent or when the server says the item is invalid; a refused login, a 5xx, a
// proxy's page or no answer keep them. One flush at a time, and only to the account they were made under.
func TestQueuedPlaysKept(t *testing.T) {
	e := newEnv(t, Settings{})
	var mode atomic.Value
	mode.Store("")
	var slow atomic.Bool
	inner := e.mock.Handler()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "scrobble") {
			if slow.Load() {
				time.Sleep(50 * time.Millisecond)
			}
			id := r.URL.Query().Get("id")
			if id == "" {
				r.ParseForm()
				id = r.Form.Get("id")
			}
			switch m := mode.Load().(string); {
			case m == "auth":
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"subsonic-response":{"status":"failed","version":"1.16.1","error":{"code":40,"message":"Wrong username or password"}}}`))
				return
			case m == "500":
				http.Error(w, "oops", http.StatusInternalServerError)
				return
			case m == "502":
				http.Error(w, "bad gateway", http.StatusBadGateway)
				return
			case m == "html":
				w.Header().Set("Content-Type", "text/html")
				w.Write([]byte("<html>Sign in to the network</html>"))
				return
			case m == "missing" && id == "tr-0070":
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"subsonic-response":{"status":"failed","version":"1.16.1","error":{"code":70,"message":"Song not found"}}}`))
				return
			}
		}
		inner.ServeHTTP(w, r)
	}))
	defer front.Close()
	auth, _ := subsonic.NewAuth(front.URL, mocksubsonic.User, mocksubsonic.Password)
	cl := subsonic.New(auth)
	e.m.SetAccount(auth.Server, auth.User)
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	e.m.QueueScrobble(e.cl.Auth(), "tr-0069", at) // made under another account: not kept here
	for i, id := range []string{"tr-0070", "tr-0071", "tr-0072"} {
		e.m.QueueScrobble(auth, id, at.Add(time.Duration(i)*time.Minute))
	}
	ctx := context.Background()
	for _, m := range []string{"auth", "500", "502", "html"} {
		mode.Store(m)
		if n := e.m.FlushScrobbles(ctx, cl); n != 0 || e.m.PendingScrobbles() != 3 {
			t.Errorf("%s: sent %d, %d still pending", m, n, e.m.PendingScrobbles())
		}
	}
	// another account gets nothing
	other, _ := subsonic.NewAuth(front.URL, "someone-else", "x")
	mode.Store("")
	if n := e.m.FlushScrobbles(ctx, subsonic.New(other)); n != 0 || e.m.PendingScrobbles() != 3 {
		t.Errorf("another account: sent %d", n)
	}
	// two flushes at once send each play once; one the server says is invalid is dropped
	mode.Store("missing")
	slow.Store(true)
	before := len(e.mock.Scrobbles())
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); e.m.FlushScrobbles(ctx, cl) }()
	}
	wg.Wait()
	e.m.FlushScrobbles(ctx, cl)
	got := e.mock.Scrobbles()[before:]
	if len(got) != 2 || got[0].ID != "tr-0071" || got[1].ID != "tr-0072" || e.m.PendingScrobbles() != 0 {
		t.Errorf("sent %+v, %d pending", got, e.m.PendingScrobbles())
	}
}

// Two quick folder changes move the downloads once after the other, ending in the last folder; a move that fails
// leaves them where they are and puts the setting back.
func TestFolderMovesInTurn(t *testing.T) {
	e := newEnv(t, Settings{})
	e.add(KindSong, "tr-0062", false)
	e.wait("the song", 10*time.Second, func() bool { return e.m.File("tr-0062") != "" })
	var back atomic.Value
	back.Store("")
	e.m.o.FolderBack = func(f string) { back.Store(f) }
	b, c := filepath.Join(t.TempDir(), "b"), filepath.Join(t.TempDir(), "c")
	e.m.Configure(Settings{Folder: b})
	e.m.Configure(Settings{Folder: c})
	e.wait("the moves", 10*time.Second, func() bool {
		f := e.m.File("tr-0062")
		return f != "" && strings.HasPrefix(f, c+string(filepath.Separator)) && !e.m.Status().Moving
	})
	sameFile(t, e.m.File("tr-0062"), e.mock.SongFile("tr-0062"))
	for _, dir := range []string{e.folder, b} {
		if own, _ := filepath.Glob(filepath.Join(dir, "*", markerName)); len(own) != 0 {
			t.Errorf("downloads left in %s: %v", dir, own)
		}
	}
	// a folder that can't be made: they stay in c, and the setting goes back to c
	blocker := filepath.Join(t.TempDir(), "a-file")
	writeFile(t, blocker, "x")
	e.m.Configure(Settings{Folder: filepath.Join(blocker, "sub")})
	e.wait("the failed move", 10*time.Second, func() bool { return back.Load().(string) == c })
	e.wait("the downloads back", 10*time.Second, func() bool { return strings.HasPrefix(e.m.File("tr-0062"), c) })
	if st := e.m.Status(); st.Folder != c || st.Problem != "move" {
		t.Errorf("after a failed move: %+v", st)
	}
}

// A song whose suffix from the server isn't a plain name never makes GoobMusic delete a path built from it.
func TestServerSuffixNotUsedInPaths(t *testing.T) {
	e := newEnv(t, Settings{})
	victim := filepath.Join(e.m.dir, "songs", "victim.part")
	writeFile(t, victim, "not GoobMusic's to delete by this name")
	e.m.mu.Lock()
	e.m.ix.Songs["zz-01"] = &Song{Meta: subsonic.Song{ID: "zz-01", Suffix: "x/../../victim"}}
	e.m.collectLocked()
	e.m.mu.Unlock()
	mustExist(t, victim)
	if got := partExts("x/../../victim"); slices.Contains(got, "x/../../victim") {
		t.Errorf("an unsafe suffix is used: %v", got)
	}
}

// Removing a song's own download leaves it downloaded while an album holds it (what the window then says).
func TestRemoveSongKeptByAlbum(t *testing.T) {
	e := newEnv(t, Settings{})
	id := albumSongs(t, e.cl, "al-3")[0].ID
	e.add(KindAlbum, "al-3", false)
	e.add(KindSong, id, false)
	e.wait("the album", 20*time.Second, e.allDone(KindAlbum, "al-3"))
	e.m.Remove(KindSong, id)
	if e.m.Kept(KindSong, id) != nil || e.m.File(id) == "" || e.m.SongStates()[id] != "done" {
		t.Error("the album's song went with its own download")
	}
	e.m.Remove(KindAlbum, "al-3")
	if e.m.File(id) != "" || e.m.SongStates()[id] != "" {
		t.Error("the song stayed after the album went")
	}
}
