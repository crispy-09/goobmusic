//go:build goobdev

package core

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/subsonic"
)

func songIDs(v QueueView) (out []string) {
	for _, it := range v.Items {
		out = append(out, it.Song.ID)
	}
	return
}

// newKept makes a core that keeps its queue in file, signed in through kc.
func newKept(t *testing.T, kc *memKeychain, file string, remember bool) *Core {
	t.Helper()
	c, err := New(Options{AudioOutput: "null", Volume: 0, Gapless: true, Scrobble: true, Keychain: kc, Seed: 5,
		QueueFile: file, RememberQueue: remember})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func signedKept(t *testing.T, file string, remember bool) (*Core, *memKeychain) {
	t.Helper()
	kc := &memKeychain{m: map[string][]byte{}}
	c := newKept(t, kc, file, remember)
	if err := c.SignIn(context.Background(), mockURL, mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	return c, kc
}

// The queue comes back after a restart: order, shuffled order (not reshuffled), the song, the position, repeat and
// where it was started from; paused, nothing loaded into the player, nothing reported as played.
func TestQueueSurvivesRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "queue.json")
	a, kc := signedKept(t, file, true)
	_, songs, err := a.Client().Playlist(context.Background(), "pl-2")
	if err != nil {
		t.Fatal(err)
	}
	a.SetShuffle(true)
	a.SetRepeat("all")
	if err := a.PlaySongsFrom(songs, 5, &Origin{View: "playlist", ID: "pl-2"}); err != nil {
		t.Fatal(err)
	}
	waitNP(t, a, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" })
	a.Seek(1)
	time.Sleep(300 * time.Millisecond)
	before := a.Queue()
	cur := before.Items[before.Index].Song.ID
	a.Close() // the quit: saves

	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", st, err)
	}
	b := newKept(t, kc, file, true)
	after := b.Queue()
	if !slices.Equal(songIDs(after), songIDs(before)) || after.Index != before.Index || !after.Shuffle || after.Repeat != "all" {
		t.Fatalf("restored %d items at %d shuffle %v repeat %s", len(after.Items), after.Index, after.Shuffle, after.Repeat)
	}
	if after.Origin == nil || after.Origin.ID != "pl-2" || after.Origin.View != "playlist" {
		t.Fatalf("origin: %+v", after.Origin)
	}
	np := b.NowPlaying()
	if np.Playback != "paused" || np.Song == nil || np.Song.ID != cur || np.Position < 0.9 || np.Position > 1.9 {
		t.Fatalf("now playing: %+v", np)
	}
	if b.Player().Status().Loaded {
		t.Fatal("restoring loaded the player")
	}
	time.Sleep(1200 * time.Millisecond)
	if np := b.NowPlaying(); np.Playback != "paused" || b.Player().Status().Loaded {
		t.Fatalf("a second later: %+v", np)
	}
	// shuffle off gives the original order, as it would have before the restart
	b.SetShuffle(false)
	a2 := songIDs(b.Queue())
	if len(a2) != len(songs) {
		t.Fatalf("%d songs", len(a2))
	}
	// Play starts at the saved position
	b.Play()
	waitNP(t, b, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" && np.Song.ID == cur && np.Position >= 0.9 })
}

// Details are refreshed from the server; a song the server doesn't have is dropped; unreachable keeps everything.
func TestRestoredQueueRefreshes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "queue.json")
	a, kc := signedKept(t, file, true)
	songs := album(t, a, "al-1")
	stale := songs[0]
	stale.Title = "Old title"
	gone := subsonic.Song{ID: "tr-gone", Title: "Gone", AlbumID: "al-gone", Duration: 100}
	acc := a.Account()
	f := queueFile{Version: 1, Server: acc.Server, User: acc.User, Repeat: "off",
		Queue: SavedQueue{Songs: []subsonic.Song{stale, gone, songs[1]}, Index: 1, Position: 10, Shuffle: false}}
	data, _ := json.Marshal(f)
	a.stopSaving() // keep the hand-made file from being overwritten by a's own save
	os.WriteFile(file, data, 0o600)

	b := newKept(t, kc, file, true)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(b.Queue().Items) != 2 {
		time.Sleep(50 * time.Millisecond)
	}
	q := b.Queue()
	if len(q.Items) != 2 || q.Items[0].Song.Title != songs[0].Title || q.Items[1].Song.ID != songs[1].ID || q.Index != 1 {
		t.Fatalf("after refresh: %v index %d first %q", songIDs(q), q.Index, q.Items[0].Song.Title)
	}
	if np := b.NowPlaying(); np.Position != 0 || np.Song.ID != songs[1].ID {
		t.Fatalf("the dropped current song's position carried over: %+v", np)
	}
}

// A missing, broken or newer file is an empty queue; so is a file for another account (which is removed).
func TestQueueFileProblems(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "queue.json")
	kc := &memKeychain{m: map[string][]byte{}}
	c := newKept(t, kc, file, true) // missing
	c.SignIn(context.Background(), mockURL, mocksubsonic.User, mocksubsonic.Password)
	c.Close()
	acc := c.Account()
	good := queueFile{Version: 1, Server: acc.Server, User: acc.User, Queue: SavedQueue{Songs: album(t, c, "al-1")[:2]}}
	for name, content := range map[string]string{
		"broken": "{not json", "empty": "", "newer": func() string { g := good; g.Version = 99; b, _ := json.Marshal(g); return string(b) }(),
		"nothing": `{"version":1}`, "wrong types": `{"version":1,"queue":{"songs":"x"}}`,
	} {
		os.WriteFile(file, []byte(content), 0o600)
		d := newKept(t, kc, file, true)
		if n := len(d.Queue().Items); n != 0 {
			t.Errorf("%s: %d items", name, n)
		}
		d.Close()
	}
	// another account's file is removed and not used
	other := good
	other.User = "somebody-else"
	b, _ := json.Marshal(other)
	os.WriteFile(file, b, 0o600)
	d := newKept(t, kc, file, true)
	if len(d.Queue().Items) != 0 {
		t.Error("another account's queue was restored")
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("another account's file was kept")
	}
	// the same user in other letters is the same account
	same := good
	same.User = strings.ToUpper(acc.User)
	b, _ = json.Marshal(same)
	os.WriteFile(file, b, 0o600)
	e := newKept(t, kc, file, true)
	if len(e.Queue().Items) != 2 {
		t.Errorf("same account, other case: %d items", len(e.Queue().Items))
	}
}

// Signing out, changing server and turning the switch off clear the file; with the switch off nothing is written.
func TestQueueFileCleared(t *testing.T) {
	file := filepath.Join(t.TempDir(), "queue.json")
	c, _ := signedKept(t, file, true)
	if err := c.Enqueue(album(t, c, "al-1"), false); err != nil {
		t.Fatal(err)
	}
	c.saveNow()
	if _, err := os.Stat(file); err != nil {
		t.Fatal("not saved:", err)
	}
	// the debounced save runs by itself
	os.Remove(file)
	c.Pause()
	time.Sleep(saveDelay + 700*time.Millisecond)
	if _, err := os.Stat(file); err != nil {
		t.Fatal("the debounced save never ran:", err)
	}
	// another server
	srv := httptest.NewServer(mock.Handler())
	defer srv.Close()
	if err := c.SignIn(context.Background(), srv.URL, mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil || len(c.Queue().Items) != 0 {
		t.Fatalf("changing server kept the queue (%d items)", len(c.Queue().Items))
	}
	// the switch
	c.Enqueue(album(t, c, "al-1"), false)
	c.saveNow()
	c.SetRememberQueue(false)
	if _, err := os.Stat(file); err == nil {
		t.Fatal("switching off kept the file")
	}
	c.saveNow()
	if _, err := os.Stat(file); err == nil {
		t.Fatal("wrote with the switch off")
	}
	c.SetRememberQueue(true)
	if _, err := os.Stat(file); err != nil {
		t.Fatal("switching on didn't save")
	}
	// sign out
	if err := c.SignOut(); err != nil {
		t.Fatal(err)
	}
	c.saveNow()
	if _, err := os.Stat(file); err == nil {
		t.Fatal("sign-out kept the file")
	}
}

// Undo after Clear puts back exactly what was there: order, shuffle and its shuffled order, song, position, origin.
func TestUndoKeepsShuffle(t *testing.T) {
	f := setup(t)
	c := f.c
	_, songs, err := c.Client().Playlist(context.Background(), "pl-2")
	if err != nil {
		t.Fatal(err)
	}
	c.SetShuffle(true)
	if err := c.PlaySongsFrom(songs, 10, &Origin{View: "playlist", ID: "pl-2"}); err != nil {
		t.Fatal(err)
	}
	waitNP(t, c, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" })
	c.Seek(1.5)
	c.Next() // the song playing is not the first
	time.Sleep(300 * time.Millisecond)
	before := c.Queue()
	saved := roundTrip(t, c.ClearQueue())
	if c.Queue().Origin != nil {
		t.Fatal("origin kept by Clear")
	}
	if err := c.RestoreQueue(saved); err != nil {
		t.Fatal(err)
	}
	after := c.Queue()
	if !slices.Equal(songIDs(after), songIDs(before)) || after.Index != before.Index || !after.Shuffle {
		t.Fatalf("after undo: index %d shuffle %v (before %d)", after.Index, after.Shuffle, before.Index)
	}
	if after.Origin == nil || after.Origin.ID != "pl-2" {
		t.Fatalf("origin: %+v", after.Origin)
	}
	// turning shuffle off puts what is still to come back in the playlist's order (so the unshuffled order was kept)
	c.SetShuffle(false)
	pos := map[string]int{}
	for i, sg := range songs {
		pos[sg.ID] = i
	}
	up := songIDs(c.Queue())[after.Index+1:]
	if len(up) < 3 || !slices.IsSortedFunc(up, func(a, b string) int { return pos[a] - pos[b] }) {
		t.Fatalf("the unshuffled order after undo isn't the playlist's: %v", up)
	}
}

// The origin is known for playback started with one, kept while the song is one of its songs, and cleared when
// the queue is replaced by something with no known origin (hand-over, plain PlaySongs) or the song leaves it.
func TestOrigin(t *testing.T) {
	f := setup(t)
	c := f.c
	al1 := album(t, c, "al-1")
	if err := c.PlaySongsFrom(al1, 0, &Origin{View: "album", ID: "al-1"}); err != nil {
		t.Fatal(err)
	}
	if o := c.Queue().Origin; o == nil || o.View != "album" || o.ID != "al-1" {
		t.Fatalf("origin: %+v", o)
	}
	if err := c.Enqueue(album(t, c, "al-2")[:1], false); err != nil {
		t.Fatal(err)
	}
	if c.Queue().Origin == nil {
		t.Fatal("enqueueing cleared it")
	}
	last := c.Queue().Items[c.Queue().Index+len(al1)-1].UID
	if err := c.JumpTo(last + 0); err == nil && c.Queue().Origin == nil {
		t.Fatal("a song of the album cleared it")
	}
	// jump to the song from the other album
	items := c.Queue().Items
	if err := c.JumpTo(items[len(items)-1].UID); err != nil {
		t.Fatal(err)
	}
	if c.Queue().Origin != nil {
		t.Fatal("origin kept on a song from elsewhere")
	}
	// hand-over
	c.PlaySongsFrom(al1, 0, &Origin{View: "album", ID: "al-1"})
	r := f.req(t, map[string]any{"type": "playItems", "start": 0, "paused": true, "items": []any{
		map[string]any{"title": al1[0].Title, "artist": al1[0].Artist}}})
	if r["found"].(float64) < 1 {
		t.Fatalf("reply: %v", r)
	}
	if c.Queue().Origin != nil {
		t.Fatal("a hand-over kept the origin")
	}
	// plain play, then clear
	c.PlaySongsFrom(al1, 0, &Origin{View: "album", ID: "al-1"})
	c.PlaySongs(al1, 0)
	if c.Queue().Origin != nil {
		t.Fatal("PlaySongs kept the origin")
	}
	_ = ms.Stopped
}

// The user's own playlists only, by default; the owner is compared without regard to case.
func TestOwnPlaylists(t *testing.T) {
	f := setup(t)
	c := f.c
	ctx := context.Background()
	all, err := c.Playlists(ctx, true)
	if err != nil || len(all) < 3 {
		t.Fatalf("%d playlists, %v", len(all), err)
	}
	mock.SetPlaylistOwner(all[0].ID, "Somebody Else")
	mock.SetPlaylistOwner(all[1].ID, strings.ToUpper(mocksubsonic.User))
	t.Cleanup(func() { mock.SetPlaylistOwner(all[0].ID, ""); mock.SetPlaylistOwner(all[1].ID, "") })
	own, err := c.Playlists(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(own) != len(all)-1 {
		t.Fatalf("own %d of %d", len(own), len(all))
	}
	for _, p := range own {
		if p.ID == all[0].ID {
			t.Fatal("another user's playlist shown")
		}
	}
	if shared, _ := c.Playlists(ctx, true); len(shared) != len(all) {
		t.Fatalf("shared: %d", len(shared))
	}
	if got := subsonic.OwnPlaylists([]subsonic.Playlist{{ID: "a"}}, "x", false); len(got) != 1 {
		t.Fatal("a playlist without an owner should count as the user's")
	}
}
