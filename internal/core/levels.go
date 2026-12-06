package core

import (
	"math"
	"time"
)

// Sound levels for consumers' visualisers (the contract's `levels`). The player's analysis is in mpv's filter
// chain only while a consumer is subscribed (Config.LevelsListening); with nobody listening it isn't there and
// nothing here runs. While someone listens and sound plays, levelsLoop reads the analysed frame for the position
// being heard about 30 times a second and publishes it with `at` = when that frame's sound reaches the output.

// levelsEvery: as close to 30 a second as GoobKit's mediasource lets through. It sends at most one message per
// 1/30 s + 1 ms (no second holds more than 30) and lets one up to 5 ms early take the next slot, so a plain ticker
// at exactly 1/30 s drifts 1 ms a tick into that margin and loses every sixth message (25 a second, measured); a
// ticker a little over the library's spacing loses none to timing.
const levelsEvery = time.Second/30 + 1200*time.Microsecond

// levelsListening is the source's LevelsListening: the first subscriber came (true) or the last went.
func (c *Core) levelsListening(on bool) {
	c.mu.Lock()
	c.levelsWanted = on
	c.mu.Unlock()
	c.applyLevels()
}

// SetLevelsShared is the user's switch "Send sound levels to visualisers" (off: the analysis never runs, so it
// costs nothing even while a visualiser is subscribed).
func (c *Core) SetLevelsShared(on bool) {
	c.mu.Lock()
	c.levelsOff = !on
	c.mu.Unlock()
	c.applyLevels()
}

// applyLevels puts the analysis in mpv's filter chain exactly while it is wanted: a consumer listens, the source
// serves (a LevelsListening(true) that arrives after StopSource changes nothing) and the user's switch is on. One
// change at a time, decided and made under levelsMu, so a late call can't undo a later one.
func (c *Core) applyLevels() {
	c.levelsMu.Lock()
	defer c.levelsMu.Unlock()
	c.mu.Lock()
	on := c.levelsWanted && c.src != nil && !c.levelsOff
	c.mu.Unlock()
	if err := c.p.SetLevels(on); err != nil {
		if on {
			c.opts.Logf("levels: %v", err)
		}
		on = false
	}
	c.mu.Lock()
	c.levelsOn = on
	start := on && !c.levelsRunning
	if start {
		c.levelsRunning = true
	}
	c.mu.Unlock()
	if start {
		go c.levelsLoop()
	}
	c.kickLevels()
}

// kickLevels wakes levelsLoop (the state changed: it may be playing now).
func (c *Core) kickLevels() {
	select {
	case c.levelsKick <- struct{}{}:
	default:
	}
}

// levelsLoop publishes levels while they are wanted, and sleeps (no timer) while they aren't; it ends when
// nobody listens any more.
func (c *Core) levelsLoop() {
	t := time.NewTicker(levelsEvery)
	defer t.Stop()
	for {
		c.mu.Lock()
		src := c.src
		if !c.levelsOn || src == nil { // decided under the lock applyLevels starts a loop under
			c.levelsRunning = false
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		if !src.LevelsWanted() {
			t.Stop() // asleep, no ticks, until the state changes
			select {
			case <-c.quit:
				return
			case <-c.levelsKick:
			}
			t.Reset(levelsEvery)
			continue
		}
		select {
		case <-c.quit:
			return
		case <-t.C:
		}
		s := c.p.Status()
		if !s.Loaded || s.Paused || s.Buffering || s.Rate <= 0 {
			continue
		}
		now := time.Now()
		pos := s.PositionNow(now)
		bands, pts, ok := c.p.Levels(pos)
		if !ok {
			continue // just after a start or a seek: the analysis hasn't reached what is heard yet
		}
		// the frame's sound started at pts and was heard (pos − pts) / rate seconds ago
		at := now.Add(-time.Duration(math.Max(0, pos-pts) / s.Rate * float64(time.Second)))
		src.PublishLevels(at.UnixMilli(), bands)
	}
}
