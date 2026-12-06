package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"goobmusic/internal/subsonic"
)

// Likes. The server's `starred` comes with every song the app fetches; a like or unlike made here is kept as an
// override (by song id) so the window, the queue and the media source agree at once, and goes to the server. When
// the server can't be reached the change is kept (in LikesFile, for the account it was made under) and sent when
// it answers again; the window and consumers show it meanwhile.

// likesFile is what LikesFile holds: likes not yet sent.
type likesFile struct {
	Server  string          `json:"server"`
	User    string          `json:"user"`
	Pending map[string]bool `json:"pending"`
}

// LikeResult says how a like went: Queued when the server couldn't be reached and the change waits to be sent.
type LikeResult struct {
	Queued bool `json:"queued"`
}

// errLikeRefused: the server said no to a like.
var errLikeRefused = errors.New("The server didn't accept that change")

// SetLiked likes or unlikes a song: shown at once, sent to the server, and kept for later when the server can't
// be reached. A refusal from the server puts the old state back and is returned.
func (c *Core) SetLiked(songID string, on bool) (LikeResult, error) {
	if songID == "" {
		return LikeResult{}, errors.New("No song")
	}
	c.mu.Lock()
	cl := c.client
	if cl == nil {
		c.mu.Unlock()
		return LikeResult{}, errSignedOut
	}
	old, had := c.likes[songID]
	c.likes[songID] = on
	online := c.online
	c.mu.Unlock()
	c.likesChanged(songID)
	if !online { // the watcher asks the server every 15 s and sends it then
		c.queueLike(songID, on)
		return LikeResult{Queued: true}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := cl.Star(ctx, on, songID)
	c.NetResult(err)
	switch {
	case err == nil:
		c.unqueueLike(songID)
		return LikeResult{}, nil
	case subsonic.IsUnreachable(err):
		c.queueLike(songID, on)
		return LikeResult{Queued: true}, nil
	}
	c.mu.Lock()
	if c.likes[songID] == on { // nothing newer meanwhile: put the old state back
		if had {
			c.likes[songID] = old
		} else {
			delete(c.likes, songID)
		}
	}
	c.mu.Unlock()
	c.likesChanged(songID)
	var se *subsonic.Error
	if errors.As(err, &se) {
		return LikeResult{}, errLikeRefused
	}
	return LikeResult{}, err
}

// Likes are the likes changed in this run (and those waiting to be sent), by song id: they win over the
// `starred` the window's fetched lists hold.
func (c *Core) Likes() map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]bool, len(c.likes))
	for k, v := range c.likes {
		out[k] = v
	}
	return out
}

// PendingLikes is how many likes wait to be sent.
func (c *Core) PendingLikes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pendingLikes)
}

// likedLocked is a song's liked state as known here.
func (c *Core) likedLocked(s subsonic.Song) bool {
	if v, ok := c.likes[s.ID]; ok {
		return v
	}
	return s.Starred
}

// likesChanged tells the window, and the consumers when it is the song playing.
func (c *Core) likesChanged(songID string) {
	c.changed("likes")
	c.mu.Lock()
	it, ok := c.q.Current()
	c.mu.Unlock()
	if ok && it.Song.ID == songID {
		c.publishState()
	}
}

func (c *Core) queueLike(songID string, on bool) {
	c.mu.Lock()
	c.pendingLikes[songID] = on
	c.mu.Unlock()
	c.saveLikes()
}

func (c *Core) unqueueLike(songID string) {
	c.mu.Lock()
	_, had := c.pendingLikes[songID]
	delete(c.pendingLikes, songID)
	c.mu.Unlock()
	if had {
		c.saveLikes()
	}
}

// saveLikes writes the likes waiting to be sent (owner-only, atomically), or removes the file when none wait.
func (c *Core) saveLikes() {
	if c.opts.LikesFile == "" {
		return
	}
	c.likesFileMu.Lock()
	defer c.likesFileMu.Unlock()
	c.mu.Lock()
	var f *likesFile
	if c.client != nil && len(c.pendingLikes) > 0 {
		a := c.client.Auth()
		f = &likesFile{Server: a.Server, User: a.User, Pending: make(map[string]bool, len(c.pendingLikes))}
		for k, v := range c.pendingLikes {
			f.Pending[k] = v
		}
	}
	c.mu.Unlock()
	if f == nil {
		os.Remove(c.opts.LikesFile)
		return
	}
	data, err := json.Marshal(f)
	if err == nil {
		err = writeFileAtomic(c.opts.LikesFile, data)
	}
	if err != nil {
		c.opts.Logf("couldn't keep the likes waiting to be sent: %v", err)
	}
}

// loadLikes reads the likes waiting to be sent for the account signed in; another account's are dropped.
func (c *Core) loadLikes() {
	if c.opts.LikesFile == "" {
		return
	}
	c.likesFileMu.Lock()
	data, err := os.ReadFile(c.opts.LikesFile)
	c.likesFileMu.Unlock()
	if err != nil {
		return
	}
	var f likesFile
	c.mu.Lock()
	ok := json.Unmarshal(data, &f) == nil && c.client != nil && sameAccount(c.client.Auth(), subsonic.Auth{Server: f.Server, User: f.User})
	if ok {
		for k, v := range f.Pending {
			c.pendingLikes[k] = v
			c.likes[k] = v
		}
	}
	c.mu.Unlock()
	if !ok {
		c.likesFileMu.Lock()
		os.Remove(c.opts.LikesFile)
		c.likesFileMu.Unlock()
		return
	}
	c.changed("likes")
}

// forgetLikes drops every like known here (sign-out, another account).
func (c *Core) forgetLikesLocked() {
	c.likes = map[string]bool{}
	c.pendingLikes = map[string]bool{}
}

// flushLikes sends the likes kept while the server couldn't be reached; it stops at the first the server can't
// be reached for. One the server refuses is dropped (and the override with it, so the server's state shows).
func (c *Core) flushLikes(ctx context.Context, cl *subsonic.Client) int {
	sent := 0
	for {
		c.mu.Lock()
		var id string
		var on bool
		for k, v := range c.pendingLikes {
			id, on = k, v
			break
		}
		c.mu.Unlock()
		if id == "" {
			return sent
		}
		err := cl.Star(ctx, on, id)
		if err != nil && (subsonic.IsUnreachable(err) || ctx.Err() != nil) {
			return sent
		}
		c.mu.Lock()
		if v, ok := c.pendingLikes[id]; ok && v == on {
			delete(c.pendingLikes, id)
			if err != nil {
				delete(c.likes, id)
			}
		}
		c.mu.Unlock()
		c.saveLikes()
		if err == nil {
			sent++
		} else {
			c.likesChanged(id)
		}
	}
}
