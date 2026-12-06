package offline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"goobmusic/internal/subsonic"
)

var (
	errNoRoom   = errors.New("no room")
	errNoDisk   = errors.New("disk full")
	errShort    = errors.New("the server sent less than it said")
	errStopped  = errors.New("stopped")
	errNoFolder = errors.New("the folder can't be written")
	errNotOurs  = errors.New("the folder holds files GoobMusic didn't make")
	errGone     = errors.New("the downloads folder went away")
)

const maxTries = 4

// scanEvery: how often the scheduler looks again on its own (songs to retry, the folder gone or back).
var scanEvery = 10 * time.Second

// retryBase is the wait before trying a failed song again (times the attempts squared).
var retryBase = 5 * time.Second

// holdBase and holdMax: when the server doesn't answer a download (no answer, a proxy's 502/503/504, any 5xx),
// nothing is downloaded for holdBase, doubling with each such failure in a row up to holdMax; the song itself also
// waits before it is tried again. One download that works ends the hold.
var (
	holdBase = 2 * time.Second
	holdMax  = 5 * time.Minute
)

// serverTrouble: the server (or a proxy before it) didn't answer, or answered with a 5xx.
func serverTrouble(err error) bool {
	var se *subsonic.Error
	return subsonic.IsUnreachable(err) || (errors.As(err, &se) && se.Code <= -500)
}

// scheduler starts downloads while there is room for more workers, something to fetch, the server answers, the
// user hasn't paused, the network isn't held back as metered and the limit allows it.
func (m *Manager) scheduler() {
	defer m.wg.Done()
	tick := time.NewTicker(scanEvery)
	defer tick.Stop()
	for {
		m.fill()
		select {
		case <-m.quit:
			return
		case <-m.wake:
		case <-tick.C:
			m.recheck()
		}
	}
}

func (m *Manager) fill() {
	// asked before taking m.mu: the owner answers under its own lock, and holds that lock while it calls File
	online := m.o.Online()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil || m.moving {
		return
	}
	if !online {
		if m.problem == "" {
			m.problem = "offline"
			m.changed("downloads")
		}
		return
	}
	if wait := time.Until(m.holdUntil); wait > 0 {
		if m.problem == "" {
			m.problem = "offline"
			m.changed("downloads")
		}
		if m.holdT == nil {
			m.holdT = time.AfterFunc(wait, func() {
				m.mu.Lock()
				m.holdT = nil
				m.mu.Unlock()
				m.kick()
			})
		}
		return
	}
	if m.problem == "offline" {
		m.problem = ""
		m.changed("downloads")
	}
	if (m.problem == "limit" || m.problem == "disk" || m.problem == "folder" || m.problem == "move") && time.Since(m.problemAt) > time.Minute {
		m.problem = "" // try again now and then: room may have been made outside the app
	}
	if m.paused || m.metered || m.problem != "" {
		return
	}
	for len(m.active) < m.o.Workers {
		id, soonest := m.nextLocked()
		if id == "" {
			if !soonest.IsZero() && m.retryT == nil { // wake when the first song waiting to be tried again may go
				m.retryT = time.AfterFunc(time.Until(soonest), func() {
					m.mu.Lock()
					m.retryT = nil
					m.mu.Unlock()
					m.kick()
				})
			}
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		j := &job{id: id, cancel: cancel, gen: m.gen, started: time.Now()}
		m.active[id] = j
		m.wg.Add(1)
		go m.run(ctx, j)
	}
}

// nextLocked picks the next song to fetch: collections in the order they were added, songs in their order. When
// there is none, soonest is when the first song waiting to be tried again may go (zero: none waits).
func (m *Manager) nextLocked() (id string, soonest time.Time) {
	now := time.Now()
	for _, k := range m.ix.Order {
		c := m.ix.Collections[k]
		if c == nil || c.Paused {
			continue
		}
		for _, id := range c.SongIDs {
			s := m.ix.Songs[id]
			if s == nil || (s.File != "" && !s.Stale) || m.active[id] != nil || m.failed[id] != "" {
				continue
			}
			if t, ok := m.retryAt[id]; ok && now.Before(t) {
				if soonest.IsZero() || t.Before(soonest) {
					soonest = t
				}
				continue
			}
			return id, time.Time{}
		}
	}
	return "", soonest
}

// wantedNowLocked: some collection that isn't paused holds the song (and downloads aren't paused).
func (m *Manager) wantedNowLocked(id string) bool {
	if m.paused || m.metered || m.ix == nil {
		return false
	}
	for _, c := range m.ix.Collections {
		if !c.Paused && contains(c.SongIDs, id) {
			return true
		}
	}
	return false
}

func contains(list []string, id string) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func (m *Manager) run(ctx context.Context, j *job) {
	defer m.wg.Done()
	err := m.fetchSong(ctx, j)
	m.mu.Lock()
	delete(m.active, j.id)
	stale := j.gen != m.gen
	if !stale && m.ix != nil {
		switch {
		case err == nil:
			delete(m.tries, j.id)
			delete(m.retryAt, j.id)
			m.holdN, m.holdUntil = 0, time.Time{}
		case j.paused || j.removed || errors.Is(err, errStopped):
		case errors.Is(err, errNoRoom):
			m.problem, m.problemAt = "limit", time.Now()
		case errors.Is(err, errNoDisk):
			m.problem, m.problemAt = "disk", time.Now()
		case errors.Is(err, errGone):
			m.goneLocked()
		case errors.Is(err, errNoFolder):
			m.problem, m.problemAt = "folder", time.Now()
		case serverTrouble(err):
			m.holdN++
			wait := holdMax
			if m.holdN < 20 {
				wait = min(holdMax, holdBase<<(m.holdN-1))
			}
			m.holdUntil = time.Now().Add(wait)
			m.retryAt[j.id] = m.holdUntil.Add(wait) // this song waits longer, so others are tried first
			m.problem = "offline"
			m.o.Logf("offline: the server didn't answer a download; waiting %v", wait)
		case subsonic.IsNotFound(err):
			m.failed[j.id] = "The server no longer has this song"
		default:
			m.tries[j.id]++
			m.o.Logf("offline: a download failed (%d): %v", m.tries[j.id], err)
			if m.tries[j.id] >= maxTries {
				m.failed[j.id] = "Couldn't download this song"
				delete(m.tries, j.id)
			} else {
				m.retryAt[j.id] = time.Now().Add(time.Duration(m.tries[j.id]*m.tries[j.id]) * retryBase)
			}
		}
	}
	m.mu.Unlock()
	if !stale && (err == nil || serverTrouble(err)) {
		go m.o.NetResult(err) // the core's reachability: a download that got no answer makes it check the server
	}
	if err == nil {
		m.changed("offline")
	}
	m.changed("downloads")
	m.kick()
}

// formatKinds are the kinds a conversion to format may arrive as.
func formatKinds(format string) []string {
	switch format {
	case "mp3":
		return []string{kindMP3}
	case "opus", "vorbis", "ogg":
		return []string{kindOgg}
	case "aac":
		return []string{kindADTS, kindMP4}
	}
	return kindsForSuffix(format)
}

// checkDownload checks a finished download before it is kept: audio of the kind asked for; an original of the
// size the server lists; a conversion whole and of the song's length. A server that sent the original instead of
// a conversion (no converter set up for that format) is fine: the file is kept as the original. It returns the
// file's final path and its format key.
func checkDownload(part string, meta subsonic.Song, format, fmtKey string, written int64, id, final string) (string, string, error) {
	info, err := inspectAudio(part, false)
	if err != nil {
		return "", "", errNotAudio
	}
	original := kindsForSuffix(meta.Suffix)
	if format != "" && slices.Contains(formatKinds(format), info.kind) {
		if info, err = inspectAudio(part, true); err != nil {
			return "", "", err
		}
		if !lengthMatches(info.duration, meta.Duration) {
			return "", "", fmt.Errorf("the converted file lasts %.0f s, the song %.0f s", info.duration, meta.Duration)
		}
		if format == "aac" {
			final = songPath(id, extForKind(info.kind))
		}
		return final, fmtKey, nil
	}
	if original != nil && !slices.Contains(original, info.kind) {
		return "", "", errNotAudio
	}
	if format != "" && original == nil {
		return "", "", errNotAudio // neither the format asked for nor a kind the original can be
	}
	if meta.Size > 0 && written != meta.Size {
		return "", "", errShort
	}
	ext := strings.ToLower(meta.Suffix)
	if !safeID.MatchString(ext) {
		ext = "audio"
	}
	return songPath(id, ext), "", nil
}

func formatExt(format string) string {
	switch format {
	case "aac":
		return "m4a"
	case "vorbis":
		return "ogg"
	}
	return format
}

// fetchSong downloads one song into a .part file (resuming one left by a pause, a lost connection or a crash, if
// it is of the same file), checks its length, and renames it into place. Then its cover and lyrics are kept too.
func (m *Manager) fetchSong(ctx context.Context, j *job) error {
	cl := m.o.Client()
	m.mu.Lock()
	if cl == nil || m.ix == nil {
		m.mu.Unlock()
		return errStopped
	}
	s := m.ix.Songs[j.id]
	if s == nil {
		m.mu.Unlock()
		return errStopped
	}
	meta := s.Meta
	format, kbps := m.set.Format, m.set.Bitrate
	if format == "" || format == "raw" {
		format, kbps = "", 0
	}
	fmtKey := ""
	ext := strings.ToLower(meta.Suffix)
	if format != "" {
		fmtKey = format + "@" + strconv.Itoa(kbps)
		ext = formatExt(format)
	}
	if ext == "" || !safeID.MatchString(ext) {
		ext = "audio"
	}
	dir, limit := m.dir, m.set.Limit
	final := songPath(j.id, ext)
	part := filepath.Join(dir, final+".part")
	partTag := s.PartTag
	if s.PartFormat != fmtKey {
		os.Remove(part)
		partTag = ""
	}
	expected := meta.Size
	if format != "" || expected <= 0 {
		rate := kbps
		if rate <= 0 {
			rate = max(meta.BitRate, 320)
		}
		expected = int64(meta.Duration*float64(rate)*125*1.05) + 64<<10
	}
	var from int64
	if fi, err := os.Stat(part); err == nil {
		from = fi.Size()
	}
	if err := m.roomLocked(j, max(0, expected-from), limit); err != nil {
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()

	if !markerThere(dir) {
		return errGone // never made again on the disk's mount point
	}
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		return errNoFolder
	}
	resp, err := cl.OpenDownload(ctx, j.id, format, kbps, from, partTag)
	if err != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		return err
	}
	defer resp.Body.Close()
	total := int64(-1)
	if resp.StatusCode == http.StatusPartialContent {
		start, size, ok := contentRange(resp.Header.Get("Content-Range"))
		if !ok || start != from {
			return fmt.Errorf("the server resumed at the wrong place")
		}
		total = size
	} else {
		from = 0
		if resp.ContentLength >= 0 {
			total = resp.ContentLength
		}
	}
	tag := resp.Header.Get("ETag")
	if tag == "" || strings.HasPrefix(tag, "W/") {
		tag = resp.Header.Get("Last-Modified")
	}
	m.mu.Lock()
	if s := m.ix.Songs[j.id]; s != nil && m.gen == j.gen {
		s.PartFormat, s.PartTag = fmtKey, tag
		m.saveLaterLocked()
	}
	j.total = total
	if total < 0 {
		j.total = expected
	}
	j.done = from
	m.mu.Unlock()

	f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return errNoFolder
	}
	h := sha256.New()
	if from > 0 {
		if _, err := io.Copy(h, io.LimitReader(f, from)); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Truncate(from); err != nil {
		f.Close()
		return errNoFolder
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		f.Close()
		return errNoFolder
	}
	written, err := m.copy(ctx, j, f, io.MultiWriter(h), resp.Body, from, limit)
	if serr := f.Sync(); err == nil && serr != nil {
		err = errNoFolder
	}
	f.Close()
	if err != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		return err
	}
	if total >= 0 && written != total {
		return errShort
	}
	if written == 0 {
		return errShort
	}
	// is it the song's audio, whole? (an error page, a proxy's login page or a cut conversion is never kept)
	final, fmtKey, err = checkDownload(part, meta, format, fmtKey, written, j.id, final)
	if err != nil {
		os.Remove(part) // ours, and useless: the next try starts over
		m.mu.Lock()
		if s := m.ix.Songs[j.id]; s != nil && m.gen == j.gen {
			s.PartFormat, s.PartTag = "", ""
		}
		m.mu.Unlock()
		return err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	m.mu.Lock()
	if m.gen != j.gen || m.ix == nil || j.removed {
		m.mu.Unlock()
		os.Remove(part)
		return errStopped
	}
	s = m.ix.Songs[j.id]
	if s == nil {
		m.mu.Unlock()
		os.Remove(part)
		return errStopped
	}
	old := s.File
	if err := os.Rename(part, filepath.Join(dir, final)); err != nil {
		m.mu.Unlock()
		return errNoFolder
	}
	if old != "" && old != final {
		os.Remove(filepath.Join(dir, old))
	}
	s.File, s.Size, s.SHA256, s.Format, s.Done, s.Stale = final, written, sum, fmtKey, time.Now(), false
	s.PartFormat, s.PartTag = "", ""
	needLyrics := !s.Lyrics
	m.saveLaterLocked()
	m.mu.Unlock()
	m.fetchCover(meta.CoverArt)
	if needLyrics {
		m.fetchLyrics(meta)
	}
	return nil
}

// copy writes the body to the file, counting progress and checking the limit and the disk as it goes.
func (m *Manager) copy(ctx context.Context, j *job, f *os.File, h io.Writer, body io.Reader, from, limit int64) (int64, error) {
	buf := make([]byte, 256<<10)
	written := from
	nextCheck := from + 8<<20
	for {
		if ctx.Err() != nil {
			return written, errStopped
		}
		n, rerr := body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return written, errNoDisk
			}
			h.Write(buf[:n])
			written += int64(n)
			m.mu.Lock()
			j.done = written
			if written > j.total {
				j.total = written
			}
			var err error
			if written >= nextCheck {
				nextCheck = written + 8<<20
				err = m.roomLocked(j, 0, limit)
			}
			m.mu.Unlock()
			m.changed("downloads")
			if err != nil {
				return written, err
			}
		}
		if rerr == io.EOF {
			return written, nil
		}
		if rerr != nil {
			if ctx.Err() != nil {
				return written, errStopped
			}
			return written, rerr
		}
	}
}

// roomLocked says whether need more bytes fit: under the limit, counting what is downloaded and what the other
// downloads still expect, and leaving the disk's reserve free.
func (m *Manager) roomLocked(j *job, need, limit int64) error {
	used := m.usedLocked()
	for _, o := range m.active {
		if o != j && o.total > o.done {
			used += o.total - o.done
		}
		used += o.done // parts being written count too
	}
	if limit > 0 && used+need > limit {
		return errNoRoom
	}
	free, err := m.o.FreeSpace(m.dir)
	if err == nil && free-need < Reserve {
		return errNoDisk
	}
	return nil
}

func (m *Manager) usedLocked() int64 {
	var used int64
	for _, s := range m.ix.Songs {
		if s.File != "" {
			used += s.Size
		}
	}
	return used
}

func contentRange(v string) (start, size int64, ok bool) {
	// bytes 100-199/200
	v = strings.TrimPrefix(v, "bytes ")
	r, sz, found := strings.Cut(v, "/")
	if !found {
		return 0, 0, false
	}
	a, _, found := strings.Cut(r, "-")
	if !found {
		return 0, 0, false
	}
	start, err1 := strconv.ParseInt(a, 10, 64)
	size, err2 := strconv.ParseInt(sz, 10, 64)
	if sz == "*" {
		size, err2 = -1, nil
	}
	return start, size, err1 == nil && err2 == nil
}

// fetchCover keeps a cover (600 px) if it isn't kept yet.
func (m *Manager) fetchCover(id string) {
	cl := m.o.Client()
	m.mu.Lock()
	dir := m.dir
	m.mu.Unlock()
	if id == "" || cl == nil || dir == "" {
		return
	}
	path := filepath.Join(dir, coverPath(id))
	if _, err := os.Stat(path); err == nil || !markerThere(dir) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, _, err := cl.Cover(ctx, id, 600)
	if err != nil {
		return
	}
	writeFileAtomic(path, data)
}

// fetchLyrics keeps a song's lyrics (or that it has none).
func (m *Manager) fetchLyrics(meta subsonic.Song) {
	cl := m.o.Client()
	if cl == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l, err := cl.Lyrics(ctx, meta)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil || m.ix.Songs[meta.ID] == nil {
		return
	}
	s := m.ix.Songs[meta.ID]
	if !markerThere(m.dir) {
		return
	}
	s.Lyrics = true
	if l != nil {
		data, _ := json.Marshal(l)
		rel := lyricsPath(meta.ID)
		if writeFileAtomic(filepath.Join(m.dir, rel), data) == nil {
			s.LyricsFile = rel
		}
	}
	m.saveLaterLocked()
}

// --- moving to another folder ---

// move moves the downloads from where they are to the folder in the settings, again while the settings change
// during a move. A move that fails leaves them where they were and puts the setting back (FolderBack).
func (m *Manager) move() {
	m.moveMu.Lock()
	defer m.moveMu.Unlock()
	for {
		m.mu.Lock()
		from, to := m.filesAt, m.set.Folder
		m.mu.Unlock()
		if from == to || to == "" {
			return
		}
		m.stopAll()
		m.saveNow()
		m.mu.Lock()
		m.moving = true
		m.gen++
		m.mu.Unlock()
		m.changed("downloads")
		err := moveTree(from, to)
		if err != nil {
			m.o.Logf("offline: couldn't move the downloads: %v", err)
		}
		m.mu.Lock()
		m.moving = false
		back := false
		if err != nil {
			m.problem = "move"
			if m.set.Folder == to { // not changed again meanwhile: stay where they are
				m.set.Folder, back = from, true
			}
		} else {
			m.filesAt = to
		}
		server, user := m.server, m.user
		m.mu.Unlock()
		if back {
			m.o.FolderBack(from)
		}
		m.SetAccount(server, user)
		if err != nil {
			m.mu.Lock()
			m.problem, m.problemAt = "move", time.Now() // SetAccount cleared it
			m.mu.Unlock()
		}
		m.changed("downloads")
	}
}

// moveTree moves GoobMusic's account folders (ownAccountDir) from one downloads folder to another: renamed when on
// the same disk, else copied and then removed file by file. Nothing else in the folder is touched.
func moveTree(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var own []string
	for _, e := range entries {
		if ownAccountDir(filepath.Join(from, e.Name())) {
			own = append(own, e.Name())
		}
	}
	if len(own) == 0 {
		return nil
	}
	for _, name := range own {
		if within(filepath.Join(from, name), to) {
			return fmt.Errorf("the new folder is inside the downloads")
		}
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, name := range own {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		if _, err := os.Lstat(dst); err == nil {
			return fmt.Errorf("the new folder already holds downloads")
		}
		if renameDir(src, dst) == nil {
			continue
		}
		copied, err := copyTree(src, dst)
		if err != nil {
			removeCopies(dst, copied)
			return err
		}
		removeCopies(src, copied)
	}
	return nil
}

// renameDir is os.Rename (tests make it fail, as across disks).
var renameDir = os.Rename

// within: path is dir or inside it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel) || rel == "."
}

// copyTree copies the regular files and folders under src to dst (links and anything else are left out) and
// returns the files it copied (relative paths), deepest last.
func copyTree(src, dst string) ([]string, error) {
	var copied []string
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if err := os.Mkdir(target, 0o700); err != nil && !(rel == "." && os.IsExist(err)) {
				return err
			}
			copied = append(copied, rel+string(filepath.Separator))
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // a link or a device: never followed, never copied
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		copied = append(copied, rel)
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		if err := out.Sync(); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
	return copied, err
}

// removeCopies deletes, under root, exactly the files and (then empty) folders a copyTree listed: what it made
// in the copy, or what it copied from the original. Anything else there stays.
func removeCopies(root string, copied []string) {
	for i := len(copied) - 1; i >= 0; i-- {
		rel := copied[i]
		p := filepath.Join(root, rel)
		fi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if strings.HasSuffix(rel, string(filepath.Separator)) {
			if fi.IsDir() {
				os.Remove(p) // only when empty
			}
		} else if fi.Mode().IsRegular() {
			os.Remove(p)
		}
	}
}

// Verify reads every downloaded file again and compares it with the checksum taken when it was downloaded; a file
// that differs (or is gone, while its folder is there) is fetched again. It returns how many were bad. It stops
// when ctx ends, the account or folder changes, or the folder goes away (then nothing is changed).
func (m *Manager) Verify(ctx context.Context) int {
	m.mu.Lock()
	if m.ix == nil {
		m.mu.Unlock()
		return 0
	}
	type item struct{ id, rel, sum string }
	var items []item
	for id, s := range m.ix.Songs {
		if s.File != "" && s.SHA256 != "" {
			items = append(items, item{id, s.File, s.SHA256})
		}
	}
	gen, dir := m.gen, m.dir
	ctx, cancel := context.WithCancel(ctx)
	m.verifyCancel = append(m.verifyCancel, cancel)
	m.mu.Unlock()
	defer cancel()
	bad := 0
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		sum, err := sumFile(filepath.Join(dir, it.rel), sha256.New())
		if err == nil && sum == it.sum {
			continue
		}
		if err != nil && !os.IsNotExist(err) {
			continue // can't be read now: says nothing about the file
		}
		m.mu.Lock()
		if m.ix == nil || m.gen != gen || ctx.Err() != nil {
			m.mu.Unlock()
			break
		}
		if !markerThere(dir) { // the folder went away: not the files' fault
			m.goneLocked()
			m.mu.Unlock()
			m.changed("offline")
			m.changed("downloads")
			return 0
		}
		if s := m.ix.Songs[it.id]; s != nil && s.SHA256 == it.sum && s.File == it.rel {
			bad++
			removeOwn(dir, it.rel)
			s.File, s.SHA256, s.Done = "", "", time.Time{}
			m.saveLaterLocked()
		}
		m.mu.Unlock()
	}
	if bad > 0 {
		m.changed("offline")
		m.kick()
	}
	return bad
}

// CancelVerify stops a Verify that is running (what it found so far stands).
func (m *Manager) CancelVerify() {
	m.mu.Lock()
	cancels := m.verifyCancel
	m.verifyCancel = nil
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func sumFile(path string, h hash.Hash) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
