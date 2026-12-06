package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"goobmusic/internal/subsonic"
)

// Settings are the user's choices for downloads.
type Settings struct {
	Folder  string // where downloads are kept
	Format  string // "" keeps the original files; else the server makes copies in this format ("mp3", "opus", "aac")
	Bitrate int    // kbps for Format
	Limit   int64  // bytes the downloads may take; 0 no limit (the disk's own reserve still holds)
}

// Reserve is what is always left free on the disk, whatever the limit.
const Reserve = 1 << 30

// Options set up a Manager.
type Options struct {
	Settings Settings
	// Client is the server client (nil when signed out); Online says whether the server answers. Both are called
	// without the manager's lock held, so they may take the owner's lock (the core holds its lock while it calls
	// File).
	Client func() *subsonic.Client
	Online func() bool
	// NetResult is told how each download's request to the server went (the core's reachability: a download that
	// gets no answer makes the core check the server). Called without the manager's lock, on its own goroutine.
	NetResult func(err error)
	// OnChange: "offline" when the kept songs changed, "downloads" when progress moved (at most a few times a
	// second).
	OnChange func(what string)
	Logf     func(format string, args ...any)
	// Workers is how many songs download at once (default 2).
	Workers int
	// FolderBack is told the folder the downloads stayed in when a move to the folder in the settings failed: the
	// owner puts its setting back, so the next start finds them.
	FolderBack func(folder string)
	// FreeSpace overrides the disk's free space (tests).
	FreeSpace func(dir string) (int64, error)
}

// Manager keeps the downloads of the signed-in account and fetches what is missing.
type Manager struct {
	o Options

	mu        sync.Mutex
	set       Settings
	dir       string // the account's folder; "" when signed out
	ix        *index
	active    map[string]*job
	tries     map[string]int       // failed attempts in a row, by song
	failed    map[string]string    // songs given up on until a retry, with why
	retryAt   map[string]time.Time // transient failures wait until then
	paused    bool
	metered   bool   // the network is metered and the user asked to wait for another (SetMetered)
	problem   string // why nothing downloads now ("", "offline", "limit", "disk", "folder", "move")
	problemAt time.Time
	moving    bool
	filesAt   string     // the folder the downloads are in now (set.Folder unless a move is due or running)
	moveMu    sync.Mutex // one move at a time
	server    string     // the account SetAccount was given
	user      string
	// trusted: the index was read as it was written (not recovered): only then are stray files removed
	trusted bool
	// verifyCancel stops the Verify calls running (the account or folder changed, or the user asked)
	verifyCancel []context.CancelFunc
	// holdUntil: the server didn't answer downloads (no answer, or 5xx): nothing starts before then. holdN counts
	// such failures in a row (the wait doubles each time, up to holdMax).
	holdUntil time.Time
	holdN     int
	holdT     *time.Timer
	retryT    *time.Timer // wakes the scheduler when a song waiting to be tried again may go
	syncing   bool
	gen       uint64 // bumped when the account or folder changes: jobs of an older generation are dropped

	saveMu   sync.Mutex // one write of the index at a time (taken before mu)
	flushMu  sync.Mutex // one FlushScrobbles at a time
	timerMu  sync.Mutex
	saveT    *time.Timer
	dirty    bool
	wake     chan struct{}
	quit     chan struct{}
	notifyMu sync.Mutex
	notified time.Time
	notifyT  *time.Timer
	wg       sync.WaitGroup
	once     sync.Once
}

type job struct {
	id       string
	cancel   context.CancelFunc
	done     int64
	total    int64
	gen      uint64
	started  time.Time
	paused   bool // cancelled by a pause (the part stays)
	removed  bool // cancelled because the song is no longer wanted
	reserved int64
}

// New starts a manager (signed out until SetAccount).
func New(o Options) *Manager {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.OnChange == nil {
		o.OnChange = func(string) {}
	}
	if o.Online == nil {
		o.Online = func() bool { return true }
	}
	if o.FolderBack == nil {
		o.FolderBack = func(string) {}
	}
	if o.NetResult == nil {
		o.NetResult = func(error) {}
	}
	if o.Workers <= 0 {
		o.Workers = 2
	}
	if o.FreeSpace == nil {
		o.FreeSpace = freeSpace
	}
	m := &Manager{o: o, set: o.Settings, filesAt: o.Settings.Folder, active: map[string]*job{}, tries: map[string]int{}, failed: map[string]string{},
		retryAt: map[string]time.Time{}, wake: make(chan struct{}, 1), quit: make(chan struct{})}
	m.wg.Add(1)
	go m.scheduler()
	return m
}

// Close stops the downloads (their parts stay for next time) and writes the index.
func (m *Manager) Close() {
	m.once.Do(func() {
		close(m.quit)
		m.mu.Lock()
		for _, j := range m.active {
			j.paused = true
			j.cancel()
		}
		m.mu.Unlock()
		m.wg.Wait()
		m.saveNow()
	})
}

// SetAccount opens the downloads of this server and user ("" signs out: nothing is shown or fetched). The files
// are checked: a song whose file is missing or has another size is fetched again; files nobody keeps are removed
// (only when the index was read as it was written: see openLocked).
func (m *Manager) SetAccount(server, user string) {
	m.stopAll()
	m.saveNow()
	m.mu.Lock()
	m.gen++
	m.server, m.user = server, user
	m.dir, m.ix, m.problem, m.trusted = "", nil, "", false
	m.tries, m.failed, m.retryAt = map[string]int{}, map[string]string{}, map[string]time.Time{}
	if server != "" && m.set.Folder != "" {
		m.openLocked()
	}
	m.mu.Unlock()
	m.changed("offline")
	m.changed("downloads")
	m.kick()
}

// openLocked opens the account's folder. When it can't be used, m.ix stays nil and m.problem says why:
// "unavailable" (the folder is gone, as on a disk that isn't plugged in: tried again every scanEvery),
// "folder" (it holds files GoobMusic didn't make), "newer" (a newer GoobMusic's index: left alone). An index that
// can't be read is kept aside, the last good copy (index.json.bak) is used, or else the songs are found again from
// the files; either way nothing is deleted until an index has been read as it was written.
func (m *Manager) openLocked() {
	if !folderAvailable(m.set.Folder) {
		m.o.Logf("offline: the downloads folder isn't there (a disk not plugged in?); waiting for it")
		m.problem = "unavailable"
		return
	}
	dir := filepath.Join(m.set.Folder, accountDir(m.server, m.user))
	if err := claimAccountDir(dir); err != nil {
		m.o.Logf("offline: the downloads folder can't be used: %v", err)
		if errors.Is(err, errNotOurs) {
			m.problem, m.problemAt = "folder", time.Now()
		} else {
			m.problem = "unavailable"
		}
		return
	}
	path := filepath.Join(dir, "index.json")
	ix, state := loadIndex(path)
	switch state {
	case indexNewer:
		m.o.Logf("offline: the downloads were written by a newer GoobMusic; leaving them alone")
		m.problem = "newer"
		return
	case indexUnreadable:
		aside := path + ".unreadable-" + time.Now().Format("20060102-150405")
		if data, err := os.ReadFile(path); err == nil {
			os.WriteFile(aside, data, 0o600)
		}
		m.o.Logf("offline: the downloads' index can't be read; kept aside, recovering")
	}
	if state == indexOK {
		m.trusted = true
		if _, err := os.Lstat(path + ".bak"); os.IsNotExist(err) { // a last good copy from the start
			if data, err := os.ReadFile(path); err == nil {
				writeFileAtomic(path+".bak", data)
			}
		}
	} else if bak, st := loadIndex(path + ".bak"); st == indexOK {
		m.o.Logf("offline: using the last good copy of the downloads' index")
		ix = bak
		m.dirty = true
	} else if st == indexNewer {
		m.problem = "newer"
		return
	} else {
		ix = recoverIndex(dir)
		if len(ix.Songs) > 0 {
			m.o.Logf("offline: found %d downloaded songs again from their files", len(ix.Songs))
			m.dirty = true
		}
		m.trusted = state == indexMissing && len(ix.Songs) == 0 // a new folder
	}
	ix.Server, ix.User = m.server, m.user
	m.dir, m.ix = dir, ix
	m.checkFilesLocked()
}

// folderAvailable says whether the downloads folder can be used, making it when it doesn't exist yet and the
// folder it goes in does (and isn't where disks appear: a missing disk is never made into a folder).
func folderAvailable(root string) bool {
	if fi, err := os.Stat(root); err == nil {
		return fi.IsDir()
	} else if !os.IsNotExist(err) {
		return false
	}
	parent := filepath.Dir(root)
	if fi, err := os.Stat(parent); err != nil || !fi.IsDir() || isVolumes(parent) {
		return false
	}
	return os.Mkdir(root, 0o700) == nil
}

// isVolumes: dir is where the system mounts disks (a folder made there would stand in for a missing disk).
func isVolumes(dir string) bool {
	switch filepath.Clean(dir) {
	case "/Volumes", "/media", "/mnt", "/run/media":
		return true
	}
	up := filepath.Dir(filepath.Clean(dir))
	return up == "/media" || up == "/run/media" || filepath.Dir(dir) == dir // a drive's root
}

// markerThere: the account folder is still there (its disk plugged in).
func markerThere(dir string) bool {
	fi, err := os.Lstat(filepath.Join(dir, markerName))
	return err == nil && fi.Mode().IsRegular()
}

// goneLocked: the folder went away while open (a disk unplugged): stop, change nothing, wait for it.
func (m *Manager) goneLocked() {
	if m.ix == nil {
		return
	}
	m.o.Logf("offline: the downloads folder went away; waiting for it")
	for _, j := range m.active {
		j.paused = true
		j.cancel()
	}
	m.gen++
	m.dir, m.ix, m.dirty, m.trusted = "", nil, false, false
	m.problem = "unavailable"
}

// recheck: while the folder is unavailable, open it once it is back; while open, notice when it goes.
func (m *Manager) recheck() {
	m.mu.Lock()
	switch {
	case m.ix != nil && m.dir != "" && !m.moving && !markerThere(m.dir):
		m.goneLocked()
		m.mu.Unlock()
		m.changed("offline")
		m.changed("downloads")
		return
	case m.ix == nil && m.problem == "unavailable" && m.server != "" && folderAvailable(m.set.Folder):
		server, user := m.server, m.user
		m.mu.Unlock()
		m.o.Logf("offline: the downloads folder is back")
		m.SetAccount(server, user)
		return
	}
	m.mu.Unlock()
}

// checkFilesLocked compares the index with the folder after a start (or a crash): missing or wrong-sized files
// are fetched again, stray files (no song keeps them; parts of songs nobody wants) go.
func (m *Manager) checkFilesLocked() {
	want := m.wantedLocked()
	keep := map[string]bool{}
	for id, s := range m.ix.Songs {
		if !want[id] {
			delete(m.ix.Songs, id)
			m.dirty = true
			continue
		}
		if s.File != "" {
			fi, err := os.Stat(filepath.Join(m.dir, s.File))
			if err != nil && !os.IsNotExist(err) {
				keep[s.File] = true // can't be read now: left as it is
			} else if err != nil || fi.Size() != s.Size {
				m.o.Logf("offline: a downloaded file is missing or changed; fetching it again")
				s.File, s.Done, s.SHA256 = "", time.Time{}, ""
				m.dirty = true
			} else {
				keep[s.File] = true
			}
		}
		if s.LyricsFile != "" {
			keep[s.LyricsFile] = true
		}
		if s.Meta.CoverArt != "" {
			keep[coverPath(s.Meta.CoverArt)] = true
		}
	}
	for _, c := range m.ix.Collections {
		if c.CoverArt != "" {
			keep[coverPath(c.CoverArt)] = true
		}
	}
	if !m.trusted {
		m.saveLaterLocked()
		return // a recovered index may not know every file: nothing is removed
	}
	for _, sub := range []string{"songs", "covers", "lyrics"} {
		filepath.WalkDir(filepath.Join(m.dir, sub), func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil // folders are walked; links (never followed) and anything else stay
			}
			rel, _ := filepath.Rel(m.dir, p)
			if keep[rel] {
				return nil
			}
			if strings.HasSuffix(rel, ".part") {
				base := strings.TrimSuffix(filepath.Base(rel), ".part")
				id := strings.TrimSuffix(base, filepath.Ext(base))
				if s := m.songByFileIDLocked(id); s != nil && (s.File == "" || s.Stale) {
					return nil // resumed later
				}
			}
			removeOwn(m.dir, rel)
			return nil
		})
	}
	m.saveLaterLocked()
}

func (m *Manager) songByFileIDLocked(fid string) *Song {
	for id, s := range m.ix.Songs {
		if fileID(id) == fid {
			return s
		}
	}
	return nil
}

// Configure applies new settings. Another folder moves the downloads there (in the background, one move at a
// time: a change made during a move moves them on from where they are once it ends).
func (m *Manager) Configure(s Settings) {
	m.mu.Lock()
	m.set = s
	switch m.problem {
	case "offline", "unavailable", "newer", "folder": // not about the settings: they stay until checked again
	default:
		m.problem = ""
	}
	move := s.Folder != "" && m.filesAt != "" && s.Folder != m.filesAt
	if m.filesAt == "" {
		m.filesAt = s.Folder
	}
	m.mu.Unlock()
	if move {
		go m.move()
		return
	}
	m.kick()
	m.changed("downloads")
}

// --- what is kept ---

func (m *Manager) wantedLocked() map[string]bool {
	want := map[string]bool{}
	for _, c := range m.ix.Collections {
		for _, id := range c.SongIDs {
			want[id] = true
		}
	}
	return want
}

// File is the path of a downloaded song's file, or "" when it isn't downloaded (or still downloading).
func (m *Manager) File(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil || m.moving {
		return ""
	}
	if s := m.ix.Songs[id]; s != nil && s.File != "" {
		return filepath.Join(m.dir, s.File)
	}
	return ""
}

// Lyrics are a downloaded song's lyrics: have is false when they weren't kept (ask the server); l is nil when the
// server had none.
func (m *Manager) Lyrics(id string) (l *subsonic.Lyrics, have bool) {
	m.mu.Lock()
	if m.ix == nil {
		m.mu.Unlock()
		return nil, false
	}
	s := m.ix.Songs[id]
	if s == nil || !s.Lyrics || s.File == "" {
		m.mu.Unlock()
		return nil, false
	}
	path := ""
	if s.LyricsFile != "" {
		path = filepath.Join(m.dir, s.LyricsFile)
	}
	m.mu.Unlock()
	if path == "" {
		return nil, true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var out subsonic.Lyrics
	if json.Unmarshal(data, &out) != nil {
		return nil, false
	}
	return &out, true
}

// Cover is a kept cover's picture (600 px), if there is one.
func (m *Manager) Cover(id string) ([]byte, bool) {
	m.mu.Lock()
	dir := m.dir
	m.mu.Unlock()
	if dir == "" || id == "" {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(dir, coverPath(id)))
	return data, err == nil
}

// Add downloads a collection: an album, a playlist, the liked songs (id "") or one song. keep: songs added to it on
// the server later are fetched too and removed ones dropped. It asks the server for the songs, so it needs it.
func (m *Manager) Add(ctx context.Context, kind, id string, keep bool) error {
	cl := m.o.Client()
	if cl == nil {
		return errors.New("Not signed in to a server")
	}
	c, songs, err := fetchCollection(ctx, cl, kind, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.ix == nil {
		err := m.unusableLocked()
		m.mu.Unlock()
		return err
	}
	c.Keep = keep
	c.Added, c.Synced = time.Now(), time.Now()
	if old := m.ix.Collections[c.Key()]; old != nil {
		c.Added, c.Paused = old.Added, old.Paused
		if kind == KindSong {
			c.Keep = old.Keep
		}
	} else {
		m.ix.Order = append(m.ix.Order, c.Key())
	}
	m.ix.Collections[c.Key()] = c
	m.mergeSongsLocked(songs)
	for _, sid := range c.SongIDs {
		delete(m.failed, sid)
		delete(m.tries, sid)
		delete(m.retryAt, sid)
	}
	m.saveLaterLocked()
	m.mu.Unlock()
	go m.fetchCover(c.CoverArt)
	m.changed("offline")
	m.kick()
	return nil
}

// unusableLocked says why nothing can be downloaded while no index is open.
func (m *Manager) unusableLocked() error {
	switch m.problem {
	case "unavailable":
		return errors.New("The downloads folder isn't there. If it is on a disk, plug the disk in.")
	case "newer":
		return errors.New("These downloads were made by a newer GoobMusic. Update GoobMusic to use them.")
	case "folder":
		return errors.New("The downloads folder holds files GoobMusic didn't make. Choose another folder in Settings > Downloads.")
	}
	return errors.New("Downloads are off")
}

// fetchCollection asks the server for a collection's details and songs.
func fetchCollection(ctx context.Context, cl *subsonic.Client, kind, id string) (*Collection, []subsonic.Song, error) {
	c := &Collection{Kind: kind, ID: id}
	var songs []subsonic.Song
	switch kind {
	case KindAlbum:
		a, s, err := cl.Album(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		c.Name, c.Artist, c.ArtistID, c.CoverArt, c.Year = a.Name, a.Artist, a.ArtistID, a.CoverArt, a.Year
		songs = s
	case KindPlaylist:
		p, s, err := cl.Playlist(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		c.Name, c.Owner, c.CoverArt = p.Name, p.Owner, p.CoverArt
		songs = s
	case KindLiked:
		c.ID = ""
		st, err := cl.Starred(ctx)
		if err != nil {
			return nil, nil, err
		}
		c.Name = "Liked songs"
		songs = st.Songs
	case KindSong:
		s, err := cl.Song(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		c.Name, c.Artist, c.CoverArt = s.Title, s.Artist, s.CoverArt
		songs = []subsonic.Song{s}
	default:
		return nil, nil, fmt.Errorf("unknown kind %q", kind)
	}
	c.SongIDs = make([]string, 0, len(songs))
	for _, s := range songs {
		c.SongIDs = append(c.SongIDs, s.ID)
	}
	return c, songs, nil
}

// mergeSongsLocked records songs' details; a song whose file changed on the server (another size, format or
// length) is marked stale and fetched again.
func (m *Manager) mergeSongsLocked(songs []subsonic.Song) {
	for _, s := range songs {
		old := m.ix.Songs[s.ID]
		if old == nil {
			m.ix.Songs[s.ID] = &Song{Meta: s}
			continue
		}
		if old.File != "" && old.Format == "" && changedOnServer(old.Meta, s) {
			old.Stale = true
		}
		old.Meta = s
	}
}

func changedOnServer(a, b subsonic.Song) bool {
	return (a.Size > 0 && b.Size > 0 && a.Size != b.Size) || !strings.EqualFold(a.Suffix, b.Suffix) ||
		(a.Duration > 0 && b.Duration > 0 && int(a.Duration) != int(b.Duration))
}

// Remove stops keeping a collection; its songs that nothing else keeps are deleted.
func (m *Manager) Remove(kind, id string) {
	m.mu.Lock()
	if m.ix == nil {
		m.mu.Unlock()
		return
	}
	key := kind + ":" + id
	delete(m.ix.Collections, key)
	m.ix.Order = slices.DeleteFunc(m.ix.Order, func(k string) bool { return k == key })
	m.collectLocked()
	if m.problem == "limit" || m.problem == "disk" {
		m.problem = ""
	}
	m.mu.Unlock()
	m.changed("offline")
	m.kick()
}

// RemoveAll deletes every download of the account.
func (m *Manager) RemoveAll() {
	m.mu.Lock()
	if m.ix == nil {
		m.mu.Unlock()
		return
	}
	m.ix.Collections = map[string]*Collection{}
	m.ix.Order = nil
	m.collectLocked()
	m.mu.Unlock()
	m.changed("offline")
}

// collectLocked deletes songs nothing keeps (stopping their downloads), and covers nothing uses.
func (m *Manager) collectLocked() {
	want := m.wantedLocked()
	covers := map[string]bool{}
	for _, c := range m.ix.Collections {
		covers[c.CoverArt] = true
	}
	for id, s := range m.ix.Songs {
		if want[id] {
			covers[s.Meta.CoverArt] = true
			continue
		}
		if j := m.active[id]; j != nil {
			j.removed = true
			j.cancel()
		}
		if s.File != "" {
			removeOwn(m.dir, s.File)
			removeOwn(m.dir, s.File+".part")
		}
		for _, ext := range partExts(s.Meta.Suffix) {
			removeOwn(m.dir, songPath(id, ext)+".part")
		}
		if s.LyricsFile != "" {
			removeOwn(m.dir, s.LyricsFile)
		}
		delete(m.ix.Songs, id)
		delete(m.failed, id)
		delete(m.tries, id)
		delete(m.retryAt, id)
	}
	entries, _ := os.ReadDir(filepath.Join(m.dir, "covers"))
	keep := map[string]bool{}
	for c := range covers {
		if c != "" {
			keep[filepath.Base(coverPath(c))] = true
		}
	}
	for _, e := range entries {
		if !keep[e.Name()] {
			removeOwn(m.dir, filepath.Join("covers", e.Name()))
		}
	}
	m.saveLaterLocked()
}

// partExts are the extensions a song's .part file can have: its own suffix (when it is a safe name, as fetchSong
// requires) and the formats it can be converted to.
func partExts(suffix string) []string {
	exts := []string{"mp3", "opus", "aac", "ogg", "m4a", "audio"}
	if s := strings.ToLower(suffix); safeID.MatchString(s) {
		exts = append(exts, s)
	}
	return exts
}

// SetKeep turns "keep downloaded" (follow the server's changes) on or off for a collection.
func (m *Manager) SetKeep(kind, id string, on bool) {
	m.mu.Lock()
	if m.ix != nil {
		if c := m.ix.Collections[kind+":"+id]; c != nil {
			c.Keep = on
			m.saveLaterLocked()
		}
	}
	m.mu.Unlock()
	m.changed("offline")
}

// Pause pauses or resumes one collection's downloads (key "" all of them). A paused download keeps what it has.
func (m *Manager) Pause(key string, on bool) {
	m.mu.Lock()
	if key == "" {
		m.paused = on
	} else if m.ix != nil {
		if c := m.ix.Collections[key]; c != nil {
			c.Paused = on
			m.saveLaterLocked()
		}
	}
	if on {
		for id, j := range m.active {
			if !m.wantedNowLocked(id) {
				j.paused = true
				j.cancel()
			}
		}
	}
	m.mu.Unlock()
	m.changed("downloads")
	m.kick()
}

// SetMetered holds downloads back (on) or lets them go on (off) because of the network: the owner calls it when
// the user asked to wait for an unmetered network and the network changes. It is a reason of its own, apart from
// the user's Pause, so neither undoes the other. A held download keeps what it has, as with a pause.
func (m *Manager) SetMetered(on bool) {
	m.mu.Lock()
	if m.metered == on {
		m.mu.Unlock()
		return
	}
	m.metered = on
	if on {
		for _, j := range m.active {
			j.paused = true
			j.cancel()
		}
	}
	m.mu.Unlock()
	m.changed("downloads")
	m.kick()
}

// Retry tries the songs that failed again (of one collection; key "" all).
func (m *Manager) Retry(key string) {
	m.mu.Lock()
	if m.ix != nil {
		var ids []string
		if c := m.ix.Collections[key]; c != nil {
			ids = c.SongIDs
		} else {
			for id := range m.failed {
				ids = append(ids, id)
			}
			for id := range m.retryAt {
				ids = append(ids, id)
			}
		}
		for _, id := range ids {
			delete(m.failed, id)
			delete(m.tries, id)
			delete(m.retryAt, id)
		}
	}
	m.problem = ""
	m.holdN, m.holdUntil = 0, time.Time{} // the user's Try again doesn't wait out a hold
	m.mu.Unlock()
	m.changed("downloads")
	m.kick()
}

// --- keeping collections in step with the server ---

// Sync brings every collection with "keep downloaded" up to date: new songs are fetched, removed ones dropped (and
// a collection the server no longer has is dropped). Every collection's songs are checked for files that changed
// on the server.
func (m *Manager) Sync(ctx context.Context) error {
	cl := m.o.Client()
	m.mu.Lock()
	if cl == nil || m.ix == nil || m.syncing {
		m.mu.Unlock()
		return nil
	}
	m.syncing = true
	var cols []Collection
	for _, k := range m.ix.Order {
		cols = append(cols, *m.ix.Collections[k])
	}
	gen := m.gen
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.syncing = false
		m.mu.Unlock()
	}()
	var firstErr error
	for _, old := range cols {
		fresh, songs, err := fetchCollection(ctx, cl, old.Kind, old.ID)
		gone := subsonic.IsNotFound(err)
		if err != nil && !gone {
			if firstErr == nil {
				firstErr = err
			}
			if subsonic.IsUnreachable(err) || ctx.Err() != nil {
				break
			}
			continue
		}
		m.mu.Lock()
		if m.gen != gen || m.ix == nil {
			m.mu.Unlock()
			return nil
		}
		c := m.ix.Collections[old.Key()]
		empty := c != nil && err == nil && len(fresh.SongIDs) == 0 && len(c.SongIDs) > 0
		switch {
		case c == nil:
		case (gone || empty) && c.Keep:
			// the server says it is gone, or answers it empty: believed only when it says so again at later
			// checks, and then a large collection waits for the user
			if c.GoneSeen == 0 {
				c.GoneSince = time.Now()
			}
			c.GoneSeen++
			if c.GoneSeen >= goneChecks && time.Since(c.GoneSince) >= goneAfter {
				if large(len(unique(c.SongIDs)), len(unique(c.SongIDs))) {
					c.Pending, c.PendingWhole = unique(c.SongIDs), true
				} else {
					delete(m.ix.Collections, c.Key())
					m.ix.Order = slices.DeleteFunc(m.ix.Order, func(k string) bool { return k == c.Key() })
				}
			}
			m.saveLaterLocked()
		case gone:
		case c.Keep:
			c.GoneSeen, c.GoneSince, c.PendingWhole = 0, time.Time{}, false
			ids := fresh.SongIDs
			in := map[string]bool{}
			for _, id := range ids {
				in[id] = true
			}
			var removed []string
			for _, id := range unique(c.SongIDs) {
				if !in[id] && !slices.Contains(c.Retain, id) {
					removed = append(removed, id)
				}
			}
			c.Pending = nil
			if large(len(removed), len(unique(c.SongIDs))) {
				c.Pending = removed // kept until the user says
				ids = append(slices.Clone(ids), removed...)
			}
			for _, id := range c.Retain {
				if !in[id] {
					ids = append(ids, id)
				}
			}
			c.SongIDs = ids
			c.Name, c.Artist, c.ArtistID, c.Owner, c.Year = fresh.Name, fresh.Artist, fresh.ArtistID, fresh.Owner, fresh.Year
			if fresh.CoverArt != c.CoverArt {
				c.CoverArt = fresh.CoverArt
				go m.fetchCover(c.CoverArt)
			}
			c.Synced = time.Now()
			m.mergeSongsLocked(songs)
		default:
			// not kept in step: the songs it has stay; their details and changed files are still followed
			mine := map[string]bool{}
			for _, id := range c.SongIDs {
				mine[id] = true
			}
			var keepSongs []subsonic.Song
			for _, s := range songs {
				if mine[s.ID] {
					keepSongs = append(keepSongs, s)
				}
			}
			m.mergeSongsLocked(keepSongs)
			if c.Name == "" { // found again from its files (recoverIndex): the server names it
				c.Name, c.Artist, c.ArtistID, c.Owner, c.Year, c.CoverArt = fresh.Name, fresh.Artist, fresh.ArtistID, fresh.Owner, fresh.Year, fresh.CoverArt
				go m.fetchCover(c.CoverArt)
			}
		}
		m.collectLocked()
		m.mu.Unlock()
	}
	m.changed("offline")
	m.kick()
	return firstErr
}

// goneChecks and goneAfter: a kept collection the server says is gone (or answers empty) is dropped only after
// it said so at this many checks in a row, over at least this long.
var (
	goneChecks = 3
	goneAfter  = 12 * time.Hour
)

// large: removing n of total songs is more than a few and more than a fifth, so the user is asked first.
func large(n, total int) bool { return n > 3 && n*5 > total }

func unique(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// ResolvePending answers a removal held for the user (key "<kind>:<id>"): remove drops the songs the server no
// longer lists (or the whole collection when it is gone); else they are kept (a collection gone from the server
// stops following it, as with Keep downloaded off).
func (m *Manager) ResolvePending(key string, remove bool) {
	m.mu.Lock()
	if m.ix == nil {
		m.mu.Unlock()
		return
	}
	c := m.ix.Collections[key]
	if c == nil || len(c.Pending) == 0 {
		m.mu.Unlock()
		return
	}
	switch {
	case remove && c.PendingWhole:
		delete(m.ix.Collections, key)
		m.ix.Order = slices.DeleteFunc(m.ix.Order, func(k string) bool { return k == key })
	case remove:
		c.SongIDs = slices.DeleteFunc(slices.Clone(c.SongIDs), func(id string) bool { return slices.Contains(c.Pending, id) })
	case c.PendingWhole:
		c.Keep = false
		c.GoneSeen, c.GoneSince = 0, time.Time{}
	default:
		c.Retain = append(c.Retain, c.Pending...)
	}
	if c := m.ix.Collections[key]; c != nil {
		c.Pending, c.PendingWhole = nil, false
	}
	m.collectLocked()
	m.mu.Unlock()
	m.changed("offline")
	m.kick()
}

// --- scrobbles made offline ---

// QueueScrobble keeps a play the server couldn't be told about, for the account it was made under (kept only
// while that account's downloads are open).
func (m *Manager) QueueScrobble(a subsonic.Auth, id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil || filepath.Base(m.dir) != accountDir(a.Server, a.User) {
		return
	}
	m.ix.Scrobbles = append(m.ix.Scrobbles, Scrobble{ID: id, At: at})
	if len(m.ix.Scrobbles) > 5000 {
		m.ix.Scrobbles = m.ix.Scrobbles[len(m.ix.Scrobbles)-5000:]
	}
	m.saveLaterLocked()
}

// FlushScrobbles sends the plays kept while offline, oldest first, to the account they were made under: it sends
// nothing when cl is another account, and stops when the account changes. A play is dropped only when it is sent
// or the server says it can't ever be (subsonic.IsInvalidItem); any other failure (no answer, the login refused,
// a 5xx) stops the flush and keeps the rest. One flush runs at a time (a second call returns at once).
func (m *Manager) FlushScrobbles(ctx context.Context, cl *subsonic.Client) int {
	if !m.flushMu.TryLock() {
		return 0
	}
	defer m.flushMu.Unlock()
	a := cl.Auth()
	mine := accountDir(a.Server, a.User)
	sent := 0
	for {
		m.mu.Lock()
		if m.ix == nil || len(m.ix.Scrobbles) == 0 || filepath.Base(m.dir) != mine {
			m.mu.Unlock()
			return sent
		}
		s := m.ix.Scrobbles[0]
		m.mu.Unlock()
		err := cl.Scrobble(ctx, s.ID, true, s.At)
		if err != nil && !subsonic.IsInvalidItem(err) {
			if ctx.Err() == nil {
				m.o.Logf("offline: a kept play couldn't be sent (kept for later): %v", err)
			}
			return sent
		}
		m.mu.Lock()
		if m.ix != nil && filepath.Base(m.dir) == mine && len(m.ix.Scrobbles) > 0 && m.ix.Scrobbles[0] == s {
			m.ix.Scrobbles = m.ix.Scrobbles[1:]
			m.saveLaterLocked()
		}
		m.mu.Unlock()
		if err == nil {
			sent++
		}
	}
}

// PendingScrobbles is how many plays wait to be sent.
func (m *Manager) PendingScrobbles() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil {
		return 0
	}
	return len(m.ix.Scrobbles)
}

// --- the index on disk ---

// saveLaterLocked writes the index a moment after the last change.
func (m *Manager) saveLaterLocked() {
	m.dirty = true
	m.timerMu.Lock()
	defer m.timerMu.Unlock()
	if m.saveT == nil {
		m.saveT = time.AfterFunc(700*time.Millisecond, func() {
			m.timerMu.Lock()
			m.saveT = nil
			m.timerMu.Unlock()
			m.saveNow()
		})
	}
}

func (m *Manager) saveNow() {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	m.mu.Lock()
	if !m.dirty || m.ix == nil || m.dir == "" || m.moving {
		m.mu.Unlock()
		return
	}
	if !markerThere(m.dir) {
		m.mu.Unlock()
		return // the folder went away: recheck notices
	}
	data, err := json.Marshal(m.ix)
	path := filepath.Join(m.dir, "index.json")
	m.dirty = false
	m.mu.Unlock()
	if err == nil {
		// the copy on disk becomes the backup (it was written whole, as every write is), then the new one goes in
		if _, st := loadIndexHead(path); st == indexOK {
			os.Rename(path, path+".bak")
		}
		err = writeFileAtomic(path, data)
	}
	if err != nil {
		m.o.Logf("offline: couldn't write the index: %v", err)
		m.mu.Lock()
		m.dirty = true
		m.mu.Unlock()
	}
}

// --- notifying ---

// changed tells the window: "offline" at once, "downloads" at most 4 times a second.
func (m *Manager) changed(what string) {
	if what == "offline" {
		m.o.OnChange("offline")
		return
	}
	m.notifyMu.Lock()
	defer m.notifyMu.Unlock()
	if m.notifyT != nil {
		return
	}
	wait := 250*time.Millisecond - time.Since(m.notified)
	if wait <= 0 {
		m.notified = time.Now()
		go m.o.OnChange("downloads")
		return
	}
	m.notifyT = time.AfterFunc(wait, func() {
		m.notifyMu.Lock()
		m.notifyT = nil
		m.notified = time.Now()
		m.notifyMu.Unlock()
		m.o.OnChange("downloads")
	})
}

func (m *Manager) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) stopAll() {
	m.CancelVerify()
	m.mu.Lock()
	for _, j := range m.active {
		j.paused = true
		j.cancel()
	}
	m.mu.Unlock()
}
