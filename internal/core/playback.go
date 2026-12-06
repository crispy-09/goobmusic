package core

import (
	"time"

	"goobmusic/internal/player"
	"goobmusic/internal/queue"
	"goobmusic/internal/subsonic"
)

func (c *Core) entry(it queue.Item) player.Entry {
	return player.Entry{UID: it.UID, URL: c.client.StreamURL(it.Song.ID)}
}

// loadLocked loads the queue's current item into mpv, with what follows it for gapless playback.
func (c *Core) loadLocked(start float64, paused bool) {
	it, ok := c.q.Current()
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

// playerEvent runs on the player's goroutine.
func (c *Core) playerEvent(e player.Event) {
	switch e.Kind {
	case player.Started:
		c.mu.Lock()
		if i := c.q.IndexOf(e.UID); i >= 0 {
			c.q.Jump(i)
			c.loadedUID = e.UID
			if e.UID == c.nextUID {
				c.nextUID = 0 // reached gaplessly: queue up the one after
			}
			c.followLocked()
		}
		c.errorsRow = 0
		c.mu.Unlock()
		c.trackChanged()
	case player.Ended:
		if e.Err == "" {
			return
		}
		c.mu.Lock()
		c.opts.Logf("couldn't play an item: %s", e.Err)
		c.errorsRow++
		if e.UID == c.loadedUID && c.errorsRow < max(3, c.q.Len()) {
			if n := c.q.NextIndex(); n >= 0 && n != c.q.Index() {
				c.q.Jump(n)
				c.loadLocked(0, false)
			}
		}
		c.mu.Unlock()
	case player.Idle:
		c.mu.Lock()
		if c.expectIdle {
			c.mu.Unlock()
			c.publishState()
			return
		}
		// the queue played to its end: back to its start, paused (as players do)
		c.loadedUID, c.nextUID = 0, 0
		if c.q.Len() > 0 {
			c.q.Jump(0)
			c.loadLocked(0, true)
		}
		c.mu.Unlock()
		c.trackChanged()
	case player.Changed:
		c.publishState()
	}
}

// --- commands (from the window and from consumers alike) ---

// PlaySongs replaces the queue with songs and plays from start.
func (c *Core) PlaySongs(songs []subsonic.Song, start int) error {
	if len(songs) == 0 {
		return nil
	}
	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return errSignedOut
	}
	c.q.Set(songs, start)
	c.loadLocked(0, false)
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
	return nil
}

// Enqueue adds songs after the current one (next) or at the end.
func (c *Core) Enqueue(songs []subsonic.Song, next bool) {
	if len(songs) == 0 {
		return
	}
	c.mu.Lock()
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
}

// Play resumes (loading the current item if nothing is loaded).
func (c *Core) Play() {
	c.mu.Lock()
	if c.loadedUID == 0 {
		if _, ok := c.q.Current(); ok {
			c.loadLocked(0, false)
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
}

// JumpTo plays the queue item at index.
func (c *Core) JumpTo(index int) bool {
	c.mu.Lock()
	if !c.q.Jump(index) {
		c.mu.Unlock()
		return false
	}
	c.loadLocked(0, false)
	c.mu.Unlock()
	c.trackChanged()
	return true
}

// MoveItem moves a queue item.
func (c *Core) MoveItem(from, to int) bool {
	c.mu.Lock()
	ok := c.q.Move(from, to)
	if ok {
		c.followLocked()
	}
	c.mu.Unlock()
	if ok {
		c.queueChanged()
	}
	return ok
}

// RemoveItem takes an item out of the queue.
func (c *Core) RemoveItem(index int) bool {
	c.mu.Lock()
	if _, ok := c.q.At(index); !ok {
		c.mu.Unlock()
		return false
	}
	cur := c.q.Remove(index)
	if cur {
		paused := c.p.Status().Paused
		c.loadLocked(0, paused)
	} else {
		c.followLocked()
	}
	c.mu.Unlock()
	c.queueChanged()
	if cur {
		c.trackChanged()
	}
	return true
}

// ClearQueue empties the queue and stops.
func (c *Core) ClearQueue() {
	c.mu.Lock()
	c.q.Clear()
	c.loadLocked(0, true)
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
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
	c.changed("queue")
	c.publishQueue()
	c.publishState() // can.next may have changed
}

// trackChanged: a new item is current (or none). State, queue position, lyrics and scrobbling follow.
func (c *Core) trackChanged() {
	c.changed("queue")
	c.publishQueue()
	c.publishState()
	c.loadLyrics()
}
