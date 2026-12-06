package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"goobmusic/internal/queue"
	"goobmusic/internal/subsonic"
)

// Origin is the album, playlist or artist the queue was started from: View is "album", "playlist" or "artist".
// It is known only for playback started in the window, and only while the song playing is one of that list's
// songs; the core clears it as soon as it isn't, and when the queue is replaced by something with no known origin.
type Origin struct {
	View string `json:"view"`
	ID   string `json:"id"`
}

// SavedQueue is a queue to put back: the window's undo after Clear, and (inside the queue file) what is kept
// across restarts. It holds the order, shuffle with its shuffled order, the song playing, the position in it and
// where the queue was started from.
type SavedQueue struct {
	Songs       []subsonic.Song `json:"songs"`
	Index       int             `json:"index"`
	Position    float64         `json:"position"`
	Shuffle     bool            `json:"shuffle"`
	Original    []int           `json:"original"`
	Origin      *Origin         `json:"origin"`
	OriginSongs []string        `json:"originSongs"` // ids of the origin's songs (when to stop showing the origin)
}

func (s SavedQueue) snapshot() queue.Snapshot {
	return queue.Snapshot{Songs: s.Songs, Index: s.Index, Shuffle: s.Shuffle, Original: s.Original}
}

// --- where the queue came from ---

// setOriginLocked records where the queue was started from (nil: unknown) and the ids of that list's songs.
func (c *Core) setOriginLocked(o *Origin, songs []subsonic.Song) {
	c.origin, c.originIDs = nil, nil
	if o == nil || o.View == "" || o.ID == "" || len(songs) == 0 {
		return
	}
	c.origin = &Origin{View: o.View, ID: o.ID}
	c.originIDs = make(map[string]bool, len(songs))
	for _, s := range songs {
		c.originIDs[s.ID] = true
	}
}

// checkOrigin drops the origin once the song playing isn't one of its songs (or there is none).
func (c *Core) checkOrigin() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.origin == nil {
		return
	}
	if it, ok := c.q.Current(); !ok || !c.originIDs[it.Song.ID] {
		c.origin, c.originIDs = nil, nil
	}
}

// --- the position, and the queue as a SavedQueue ---

// positionLocked is where the song playing is now (or, with nothing loaded, where Play will start it).
func (c *Core) positionLocked() float64 {
	it, ok := c.q.Current()
	if !ok {
		return 0
	}
	s := c.p.Status()
	pos := c.resumeAt
	switch {
	case s.Loaded && s.UID == it.UID:
		pos = s.PositionNow(time.Now())
	case c.loadedUID == it.UID:
		pos = c.loadStart
	}
	if d := it.Song.Duration; d > 0 && pos > d {
		pos = d
	}
	return max(0, pos)
}

func (c *Core) savedLocked() SavedQueue {
	snap := c.q.Snapshot()
	sq := SavedQueue{Songs: snap.Songs, Index: snap.Index, Shuffle: snap.Shuffle, Original: snap.Original, Position: c.positionLocked()}
	if c.origin != nil {
		o := *c.origin
		sq.Origin = &o
		for id := range c.originIDs {
			sq.OriginSongs = append(sq.OriginSongs, id)
		}
	}
	return sq
}

// --- the queue file ---

const queueFileVersion = 1

// queueFile is what is kept in the user's settings folder. It holds song titles, so it lives with the user's
// settings and is never logged.
type queueFile struct {
	Version int        `json:"version"`
	Server  string     `json:"server"`
	User    string     `json:"user"`
	Repeat  string     `json:"repeat"`
	Queue   SavedQueue `json:"queue"`
}

const saveDelay = 2 * time.Second

// rememberState is the part of the core that keeps the queue between runs.
type rememberState struct {
	file     string // empty: not kept
	remember bool
	fileMu   sync.Mutex // one read, write or removal of the file at a time
	timerMu  sync.Mutex
	timer    *time.Timer
	closed   bool
}

func (c *Core) remembering() bool { return c.rem.file != "" && c.rem.remember }

// scheduleSave writes the queue a moment after the last change.
func (c *Core) scheduleSave() {
	r := &c.rem
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	if r.closed || r.file == "" {
		return
	}
	if r.timer != nil {
		r.timer.Reset(saveDelay)
		return
	}
	r.timer = time.AfterFunc(saveDelay, c.saveNow)
}

// saveNow writes the queue (atomically, owner-only), or removes the file when there is nothing to keep. Signed
// out, it does nothing: SignOut has removed the file.
func (c *Core) saveNow() {
	r := &c.rem
	r.fileMu.Lock()
	defer r.fileMu.Unlock()
	c.mu.Lock()
	if r.file == "" || !r.remember || c.client == nil {
		c.mu.Unlock()
		return
	}
	a := c.client.Auth()
	var f *queueFile
	if c.q.Len() > 0 {
		f = &queueFile{Version: queueFileVersion, Server: a.Server, User: a.User, Repeat: c.q.Repeat(), Queue: c.savedLocked()}
	}
	c.mu.Unlock()
	if f == nil {
		os.Remove(r.file)
		return
	}
	data, err := json.Marshal(f)
	if err == nil {
		err = writeFileAtomic(r.file, data)
	}
	if err != nil {
		c.opts.Logf("couldn't keep the queue: %v", err) // never the file's content
	}
}

// forgetFile removes the file (and stops a save waiting to run).
func (c *Core) forgetFile() {
	r := &c.rem
	if r.file == "" {
		return
	}
	r.fileMu.Lock()
	defer r.fileMu.Unlock()
	os.Remove(r.file)
}

func (c *Core) stopSaving() {
	r := &c.rem
	r.timerMu.Lock()
	r.closed = true
	if r.timer != nil {
		r.timer.Stop()
	}
	r.timerMu.Unlock()
}

// SetRememberQueue turns keeping the queue between runs on or off. Off removes the file.
func (c *Core) SetRememberQueue(on bool) {
	c.mu.Lock()
	c.rem.remember = on
	c.mu.Unlock()
	if on {
		c.saveNow()
	} else {
		c.forgetFile()
	}
}

// readQueueFile reads the file; nil when it is missing, broken or from a newer version (the queue then starts
// empty; a newer file is left alone until the queue is next saved).
func readQueueFile(path string) *queueFile {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f queueFile
	if json.Unmarshal(data, &f) != nil || f.Version != queueFileVersion || len(f.Queue.Songs) == 0 {
		return nil
	}
	return &f
}

func sameAccount(a, b subsonic.Auth) bool {
	return a.Server == b.Server && strings.EqualFold(a.User, b.User)
}

// restoreSaved puts the kept queue back, paused at its position, when the signed-in account is the one it was
// kept for (another account's file is removed). Nothing is loaded into the player, so nothing sounds, nothing is
// reported as played and an unreachable server causes no error: Play loads the song at the saved position. The
// songs' details are refreshed from the server in the background.
func (c *Core) restoreSaved() {
	r := &c.rem
	if !c.remembering() {
		return
	}
	r.fileMu.Lock()
	f := readQueueFile(r.file)
	r.fileMu.Unlock()
	if f == nil {
		return
	}
	c.mu.Lock()
	if c.client == nil || c.q.Len() > 0 {
		c.mu.Unlock()
		return
	}
	if a := c.client.Auth(); f.Server != a.Server || !strings.EqualFold(f.User, a.User) {
		c.mu.Unlock()
		c.forgetFile()
		return
	}
	c.q.Restore(f.Queue.snapshot())
	c.q.SetRepeat(f.Repeat)
	c.queueGen++
	gen := c.queueGen
	c.freshLocked()
	c.loadedUID, c.nextUID = 0, 0
	c.resumeAt = 0
	if it, ok := c.q.Current(); ok {
		pos := f.Queue.Position
		if d := it.Song.Duration; pos < 0 || (d > 0 && pos >= d) || pos != pos {
			pos = 0
		}
		c.resumeAt = pos
	}
	var origin []subsonic.Song
	for _, id := range f.Queue.OriginSongs {
		origin = append(origin, subsonic.Song{ID: id})
	}
	c.setOriginLocked(f.Queue.Origin, origin)
	cl := c.client
	c.mu.Unlock()
	c.checkOrigin()
	c.trackChanged()
	go c.refreshQueue(cl, gen)
}

// refreshQueue brings the restored songs' details up to date from the server and drops the songs it no longer
// has. Only an answer of "not found" drops a song: if the server can't be reached, the queue stays as kept.
func (c *Core) refreshQueue(cl *subsonic.Client, gen uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c.mu.Lock()
	items := c.q.Items()
	c.mu.Unlock()
	albums := map[string]bool{}
	ids := map[string]bool{}
	for _, it := range items {
		ids[it.Song.ID] = true
		if it.Song.AlbumID != "" {
			albums[it.Song.AlbumID] = true
		}
	}
	var mu sync.Mutex
	details := map[string]subsonic.Song{}
	missing := map[string]bool{}
	failed := false
	pool := func(keys map[string]bool, do func(string) error) {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for k := range keys {
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				if err := do(k); err != nil {
					mu.Lock()
					failed = true
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}
	pool(albums, func(id string) error {
		_, songs, err := cl.Album(ctx, id)
		c.NetResult(err)
		switch {
		case err == nil:
			mu.Lock()
			for _, s := range songs {
				details[s.ID] = s
			}
			mu.Unlock()
		case !subsonic.IsNotFound(err):
			return err
		}
		return nil
	})
	if failed {
		c.opts.Logf("couldn't refresh the kept queue")
		return
	}
	rest := map[string]bool{}
	for id := range ids {
		if _, ok := details[id]; !ok {
			rest[id] = true
		}
	}
	pool(rest, func(id string) error {
		s, err := cl.Song(ctx, id)
		c.NetResult(err)
		switch {
		case err == nil:
			mu.Lock()
			details[id] = s
			mu.Unlock()
		case subsonic.IsNotFound(err):
			mu.Lock()
			missing[id] = true
			mu.Unlock()
		default:
			return err
		}
		return nil
	})
	if failed {
		c.opts.Logf("couldn't refresh the kept queue")
		return
	}
	c.applyRefresh(gen, details, missing)
}

func (c *Core) applyRefresh(gen uint64, details map[string]subsonic.Song, missing map[string]bool) {
	c.mu.Lock()
	if c.queueGen != gen {
		c.mu.Unlock()
		return // the queue was replaced meanwhile
	}
	for i, it := range c.q.Items() {
		if s, ok := details[it.Song.ID]; ok {
			c.q.UpdateSong(i, s)
		}
	}
	curChanged := false
	for i := c.q.Len() - 1; i >= 0; i-- {
		if it, _ := c.q.At(i); missing[it.Song.ID] {
			changed, _ := c.q.Remove(i)
			curChanged = changed || curChanged
		}
	}
	if curChanged {
		if c.loadedUID != 0 {
			c.loadLocked(0, c.p.Status().Paused)
		} else {
			c.resumeAt = 0
		}
	} else {
		c.followLocked()
	}
	c.mu.Unlock()
	c.checkOrigin()
	c.queueChanged()
	c.trackChanged()
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".queue-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
