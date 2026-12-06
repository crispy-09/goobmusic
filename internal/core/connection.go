package core

import (
	"context"
	"errors"
	"time"

	"goobmusic/internal/subsonic"
)

// Whether the server can be reached. It starts as reachable and is set by every answer (or failure to get one):
// a request that never got an answer makes it unreachable; then the server is asked every 15 s until it answers.
// When it answers again, the plays kept while offline are sent and the downloads are brought up to date.

const pingEvery = 15 * time.Second

// confirmWait: how long the ping after a failed request may take before the server counts as unreachable.
var confirmWait = 8 * time.Second

// Online says whether the server answered the last request.
func (c *Core) Online() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.online || c.client == nil
}

// Connection is what the window shows about the server's reach.
type Connection struct {
	Online bool `json:"online"`
	// Since: when it was lost (Unix ms), 0 while online.
	Since int64 `json:"since"`
}

// Connection says whether the server can be reached.
func (c *Core) Connection() Connection {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.online || c.client == nil {
		return Connection{Online: true}
	}
	return Connection{Online: false, Since: c.offlineSince.UnixMilli()}
}

// NetResult records how a request to the server went: err nil or an answer from the server means it is
// reachable. A request that got no answer is checked with a ping before the server counts as unreachable: one
// request timing out among many (covers while scrolling fast) shouldn't take the whole app offline.
func (c *Core) NetResult(err error) {
	var se *subsonic.Error
	switch {
	case err == nil:
		c.setOnline(true)
	case subsonic.IsUnreachable(err):
		if c.Online() {
			c.confirmOffline()
		}
	case errors.As(err, &se):
		c.setOnline(true)
	}
	// anything else (cancelled, a local problem) says nothing about the server
}

// confirmOffline pings the server (once at a time; the callers waiting meanwhile share the answer) and records
// the result.
func (c *Core) confirmOffline() {
	c.mu.Lock()
	if c.confirming != nil {
		ch := c.confirming
		c.mu.Unlock()
		<-ch
		return
	}
	ch := make(chan struct{})
	c.confirming = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.confirming = nil
		c.mu.Unlock()
		close(ch)
	}()
	cl := c.Client()
	if cl == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), confirmWait)
	defer cancel()
	err := cl.Ping(ctx)
	switch {
	case err == nil:
		c.setOnline(true)
	case subsonic.IsUnreachable(err), errors.Is(err, context.DeadlineExceeded):
		c.setOnline(false)
	default:
		c.setOnline(true) // the server answered (with an error)
	}
}

func (c *Core) setOnline(on bool) {
	c.mu.Lock()
	if c.online == on {
		c.mu.Unlock()
		return
	}
	c.online = on
	if !on {
		c.offlineSince = time.Now()
	}
	c.mu.Unlock()
	if on {
		c.opts.Logf("the server answers again")
		go c.reconnected()
	} else {
		c.opts.Logf("the server can't be reached")
		c.pokeWatcher()
	}
	c.changed("connection")
	c.publishState()
}

// CheckServer asks the server now (the window's "try again", and at start).
func (c *Core) CheckServer() bool {
	cl := c.Client()
	if cl == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := cl.Ping(ctx)
	ok := err == nil || !(subsonic.IsUnreachable(err) || errors.Is(err, context.DeadlineExceeded))
	c.setOnline(ok) // a ping is the check itself: no second one
	return ok
}

func (c *Core) pokeWatcher() {
	select {
	case c.netPoke <- struct{}{}:
	default:
	}
}

// watcher pings the server while it can't be reached, and once an hour keeps the downloads in step.
func (c *Core) watcher() {
	c.CheckServer()
	if c.Online() {
		go c.reconnected() // likes and plays kept from an earlier run, then the downloads
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	for {
		select {
		case <-c.quit:
			return
		case <-c.netPoke:
		case <-ping.C:
			if !c.Online() {
				c.CheckServer()
			}
		case <-hourly.C:
			if c.Online() {
				go c.syncDownloads()
			}
		}
	}
}

// reconnected: the server answers again.
func (c *Core) reconnected() {
	if cl := c.Client(); cl != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		if n := c.flushLikes(ctx, cl); n > 0 {
			c.opts.Logf("sent %d likes made offline", n)
		}
		if c.opts.Offline != nil {
			if n := c.opts.Offline.FlushScrobbles(ctx, cl); n > 0 {
				c.opts.Logf("sent %d plays made offline", n)
			}
		}
		cancel()
	}
	c.syncDownloads()
}

func (c *Core) syncDownloads() {
	if c.opts.Offline == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c.NetResult(c.opts.Offline.Sync(ctx))
}
