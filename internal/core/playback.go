package core

import (
	"errors"
	"strings"
	"time"

	"goobmusic/internal/player"
	"goobmusic/internal/queue"
	"goobmusic/internal/subsonic"
)

// entry is what mpv plays for a queue item: the downloaded file when there is one, else the server's stream.
func (c *Core) entry(it queue.Item) player.Entry {
	if c.opts.Offline != nil {
		if f := c.opts.Offline.File(it.Song.ID); f != "" {
			return player.Entry{UID: it.UID, URL: f}
		}
	}
	// the server sends the file as it is (no format asked for), so a FLAC file can seek by its seek table
	return player.Entry{UID: it.UID, URL: c.client.StreamURL(it.Song.ID), FastSeek: strings.EqualFold(it.Song.Suffix, "flac")}
}

// loadLocked loads the queue's current item into mpv, with what follows it for gapless playback.
func (c *Core) loadLocked(start float64, paused bool) {
	it, ok := c.q.Current()
	c.resumeAt = 0
	if !ok || c.client == nil {
		c.expectIdle = true
		c.loadedUID, c.nextUID = 0, 0
		c.p.Stop()
		return
	}
	var next *player.Entry
	c.nextUID = 0
	if c.gapless {
		if f, ok := c.q.At(c.q.Following()); ok {
			e := c.entry(f)
			next = &e
			c.nextUID = f.UID
		}
	}
	c.loadedUID = it.UID
	c.loadStart = start
	c.expectIdle = false
	if err := c.p.Load(c.entry(it), next, start, paused); err != nil {
		c.opts.Logf("load: %v", err)
	}
	if !paused {
		c.lastActive = time.Now()
	}
}

// freshLocked: the user (or a consumer) asked for something to play, so earlier failures no longer count.
func (c *Core) freshLocked() {
	c.errorsRow, c.failFirst, c.failPos = 0, 0, 0
	c.problem = ""
}

// followLocked makes mpv's next entry match the queue's (after any change to the queue, shuffle or repeat).
func (c *Core) followLocked() {
	if c.loadedUID == 0 || !c.gapless {
		return
	}
	want := uint64(0)
	var next *player.Entry
	if f, ok := c.q.At(c.q.Following()); ok {
		want = f.UID
		e := c.entry(f)
		next = &e
	}
	if want == c.nextUID {
		return
	}
	c.nextUID = want
	if err := c.p.SetNext(next); err != nil {
		c.opts.Logf("next: %v", err)
	}
}

// errLost: an item that had been playing ended early, or failed, the way a stream cut by the network does.
const (
	msgUnplayable = "Couldn't play these songs. The server may be unreachable."
	msgLost       = "Lost the connection to the server. Press play to try again."
	msgOffline    = "The server can't be reached, and these songs aren't downloaded."
)

// playerEvent runs on the player's goroutine.
func (c *Core) playerEvent(e player.Event) {
	switch e.Kind {
	case player.Started:
		if e.UID == 0 {
			return // an entry from before a stop
		}
		c.mu.Lock()
		if i := c.q.IndexOf(e.UID); i >= 0 {
			c.q.Jump(i)
			c.loadedUID = e.UID
			if e.UID == c.nextUID {
				c.nextUID = 0 // reached gaplessly: queue up the one after
			}
			c.followLocked()
		}
		c.playSeq++
		c.mu.Unlock()
		c.trackChanged()
	case player.Opened:
		c.mu.Lock()
		hadProblem := c.problem != ""
		if e.UID == c.loadedUID {
			c.errorsRow, c.failFirst = 0, 0
			c.problem = ""
		}
		if ch := c.openWait[e.UID]; ch != nil {
			ch <- nil
			delete(c.openWait, e.UID)
		}
		c.mu.Unlock()
		if hadProblem {
			c.publishState()
		}
	case player.Ended:
		c.ended(e)
	case player.Idle, player.Changed:
		c.publishState()
	}
}

// ended handles an item's end: on to the next one (when mpv isn't already playing it gaplessly), back to the
// start at the end of the queue, or the failure rules.
func (c *Core) ended(e player.Event) {
	c.mu.Lock()
	if ch := c.openWait[e.UID]; ch != nil && e.Err != "" {
		ch <- errors.New(e.Err)
		delete(c.openWait, e.UID)
	}
	if e.UID == 0 || e.UID != c.loadedUID {
		c.mu.Unlock()
		return // an entry that was replaced
	}
	it, _ := c.q.Current()
	dur := e.Duration
	if dur <= 0 {
		dur = it.Song.Duration
	}
	cutShort := e.Err == "" && dur > 0 && e.Pos > 0 && e.Pos < dur-5
	switch {
	case e.Err != "" || cutShort:
		c.failedLocked(e, cutShort)
		c.mu.Unlock()
		c.trackChanged()
		return
	case c.nextUID != 0:
		c.mu.Unlock() // mpv goes on to it by itself
		return
	}
	if f := c.q.Following(); f >= 0 {
		c.q.Jump(f)
		c.loadLocked(0, false)
	} else {
		// the end of the queue: back to its start, paused (as players do)
		c.q.Jump(0)
		c.loadLocked(0, true)
	}
	c.mu.Unlock()
	c.trackChanged()
}

// failedLocked: the loaded item couldn't be played (or was cut short). A few items in a row are tried; then
// playback stops on the first of them, paused, at the position it had, with a problem to show. Nothing is retried
// until the user (or a consumer) asks again.
func (c *Core) failedLocked(e player.Event, cutShort bool) {
	c.opts.Logf("couldn't play an item (%s)", map[bool]string{true: "cut short", false: e.Err}[cutShort])
	if c.failFirst == 0 {
		c.failFirst = e.UID
		c.failPos = 0
		if cutShort || e.Pos > 0 {
			c.failPos = e.Pos
		} else if e.UID == c.loadedUID {
			c.failPos = c.loadStart
		}
	}
	c.errorsRow++
	n := c.q.NextIndex()
	if !cutShort && c.errorsRow < min(3, c.q.Len()) && n >= 0 && n != c.q.Index() {
		c.q.Jump(n)
		c.loadLocked(0, false)
		return
	}
	// give up: land on the first item that failed, paused, and keep its position for Play
	if i := c.q.IndexOf(c.failFirst); i >= 0 {
		c.q.Jump(i)
	}
	pos := c.failPos
	c.loadedUID, c.nextUID = 0, 0
	c.expectIdle = true
	c.p.Stop()
	c.resumeAt = pos
	c.problem = msgUnplayable
	if !c.online {
		c.problem = msgOffline
	}
	if cutShort || e.Pos > 0 {
		c.problem = msgLost
	}
	c.errorsRow, c.failFirst = 0, 0
}

// --- commands (from the window and from consumers alike) ---

// PlaySongs replaces the queue with songs and plays from start; the queue has no known origin.
func (c *Core) PlaySongs(songs []subsonic.Song, start int) error {
	return c.PlaySongsFrom(songs, start, nil)
}

// PlaySongsFrom is PlaySongs for songs of an album, playlist or artist (origin; nil when not known).
func (c *Core) PlaySongsFrom(songs []subsonic.Song, start int, origin *Origin) error {
	if len(songs) == 0 {
		return nil
	}
	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return errSignedOut
	}
	c.q.Set(songs, start)
	c.queueGen++
	c.setOriginLocked(origin, songs)
	c.freshLocked()
	c.loadLocked(0, false)
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
	return nil
}

// Enqueue adds songs after the current one (next) or at the end.
func (c *Core) Enqueue(songs []subsonic.Song, next bool) error {
	if len(songs) == 0 {
		return nil
	}
	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return errSignedOut
	}
	wasEmpty := c.q.Index() < 0
	c.q.Add(songs, next)
	if wasEmpty {
		c.loadLocked(0, true)
	} else {
		c.followLocked()
	}
	c.mu.Unlock()
	c.queueChanged()
	if wasEmpty {
		c.trackChanged()
	}
	return nil
}

// Play resumes (loading the current item if nothing is loaded).
func (c *Core) Play() {
	c.mu.Lock()
	if c.loadedUID == 0 {
		if _, ok := c.q.Current(); ok {
			c.freshLocked()
			c.loadLocked(c.resumeAt, false)
			c.mu.Unlock()
			c.trackChanged()
			return
		}
		c.mu.Unlock()
		return
	}
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.p.Play()
}

// Pause pauses.
func (c *Core) Pause() {
	c.mu.Lock()
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.p.Pause()
	c.scheduleSave()
}

// TogglePlay plays when paused and pauses when playing.
func (c *Core) TogglePlay() {
	if s := c.p.Status(); s.Loaded && !s.Paused {
		c.Pause()
	} else {
		c.Play()
	}
}

// Next moves to the next item.
func (c *Core) Next() bool {
	c.mu.Lock()
	n := c.q.NextIndex()
	if n < 0 {
		c.mu.Unlock()
		return false
	}
	paused := c.p.Status().Paused && c.loadedUID != 0
	c.q.Jump(n)
	c.freshLocked()
	c.loadLocked(0, paused)
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.trackChanged()
	return true
}

// Previous restarts the song when more than 3 s in, else goes to the item before.
func (c *Core) Previous() {
	s := c.p.Status()
	c.mu.Lock()
	c.lastActive = time.Now()
	n := c.q.PreviousIndex()
	if s.Loaded && (s.PositionNow(time.Now()) > 3 || n < 0) {
		c.mu.Unlock()
		c.p.Seek(0)
		return
	}
	if n < 0 {
		c.mu.Unlock()
		return
	}
	c.q.Jump(n)
	c.freshLocked()
	c.loadLocked(0, s.Paused && s.Loaded)
	c.mu.Unlock()
	c.trackChanged()
}

// Seek moves within the song.
func (c *Core) Seek(pos float64) {
	c.mu.Lock()
	c.lastActive = time.Now()
	loaded := c.loadedUID != 0
	if !loaded {
		if _, ok := c.q.Current(); ok {
			c.freshLocked()
			c.loadLocked(pos, true)
			c.mu.Unlock()
			c.trackChanged()
			return
		}
	}
	c.mu.Unlock()
	if d := c.p.Status().Duration; d > 0 && pos > d {
		pos = d
	}
	c.p.Seek(pos)
	c.publishState()
	c.scheduleSave()
}

// errQueueChanged: a queue edit named an item that is no longer in the queue.
var errQueueChanged = errors.New("The queue has changed")

// JumpTo plays the queue item with this uid.
func (c *Core) JumpTo(uid uint64) error {
	c.mu.Lock()
	if !c.q.Jump(c.q.IndexOf(uid)) {
		c.mu.Unlock()
		return errQueueChanged
	}
	c.freshLocked()
	c.loadLocked(0, false)
	c.mu.Unlock()
	c.trackChanged()
	return nil
}

// MoveItem moves the item with this uid to index to.
func (c *Core) MoveItem(uid uint64, to int) error {
	c.mu.Lock()
	from := c.q.IndexOf(uid)
	if from < 0 {
		c.mu.Unlock()
		return errQueueChanged
	}
	ok := c.q.Move(from, to)
	if ok {
		c.followLocked()
	}
	c.mu.Unlock()
	if ok {
		c.queueChanged()
	}
	return nil
}

// RemoveItem takes the item with this uid out of the queue.
func (c *Core) RemoveItem(uid uint64) error {
	c.mu.Lock()
	index := c.q.IndexOf(uid)
	if index < 0 {
		c.mu.Unlock()
		return errQueueChanged
	}
	cur, ended := c.q.Remove(index)
	if cur {
		// on as next would; past the end the queue has ended: back to its start, paused (as when it plays out)
		paused := c.p.Status().Paused || c.loadedUID == 0 || ended
		c.loadLocked(0, paused)
	} else {
		c.followLocked()
	}
	c.mu.Unlock()
	c.queueChanged()
	if cur {
		c.trackChanged()
	}
	return nil
}

// RestoreQueue puts a saved queue back exactly (order, shuffle and its shuffled order, the song playing, where
// the queue came from), paused at its position.
func (c *Core) RestoreQueue(q SavedQueue) error {
	if len(q.Songs) == 0 {
		return nil
	}
	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return errSignedOut
	}
	c.q.Restore(q.snapshot())
	c.queueGen++
	var origin []subsonic.Song
	for _, id := range q.OriginSongs {
		origin = append(origin, subsonic.Song{ID: id})
	}
	c.setOriginLocked(q.Origin, origin)
	c.freshLocked()
	c.loadLocked(q.Position, true)
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
	return nil
}

// ClearQueue empties the queue and stops. It returns what was there, for an undo.
func (c *Core) ClearQueue() SavedQueue {
	c.mu.Lock()
	saved := c.savedLocked()
	saved.Index = max(0, saved.Index)
	c.q.Clear()
	c.queueGen++
	c.setOriginLocked(nil, nil)
	c.freshLocked()
	c.loadLocked(0, true)
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
	return saved
}

// ClearUpcoming removes everything after the song playing; it carries on (a consumer's clearQueue).
func (c *Core) ClearUpcoming() {
	c.mu.Lock()
	ok := c.q.ClearAfter()
	if ok {
		c.followLocked()
	}
	c.mu.Unlock()
	if ok {
		c.queueChanged()
	}
}

// SetShuffle turns shuffle on or off.
func (c *Core) SetShuffle(on bool) {
	c.mu.Lock()
	c.q.SetShuffle(on)
	c.followLocked()
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.queueChanged()
	c.publishState()
}

// SetRepeat sets off, all or one.
func (c *Core) SetRepeat(mode string) {
	c.mu.Lock()
	c.q.SetRepeat(mode)
	c.followLocked()
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.publishState()
	c.scheduleSave()
}

// SetVolume sets the volume, 0 to 1.
func (c *Core) SetVolume(v float64) { c.p.SetVolume(v) }

// SetRate sets the speed.
func (c *Core) SetRate(r float64) { c.p.SetRate(r) }

// SetGapless turns gapless playback on or off (from the next item loaded).
func (c *Core) SetGapless(on bool) {
	c.mu.Lock()
	c.gapless = on
	if !on && c.nextUID != 0 {
		c.p.SetNext(nil)
		c.nextUID = 0
	} else {
		c.followLocked()
	}
	c.mu.Unlock()
}

// queueChanged tells the window and the consumers.
func (c *Core) queueChanged() {
	c.checkOrigin()
	c.scheduleSave()
	c.changed("queue")
	c.publishQueue()
	c.publishState() // can.next may have changed
}

// trackChanged: a new item is current (or none). State, queue position, lyrics and scrobbling follow.
func (c *Core) trackChanged() {
	c.checkOrigin()
	c.scheduleSave()
	c.changed("queue")
	c.publishQueue()
	c.publishState()
	c.loadLyrics()
}
