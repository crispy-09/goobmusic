package offline

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
