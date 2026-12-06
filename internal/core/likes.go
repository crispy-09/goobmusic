package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"time"

	"goobmusic/internal/subsonic"
)

// Likes. The server's `starred` comes with every song the app fetches; a like or unlike made here is kept as an
// override (by song id) so the window, the queue and the media source agree at once, and goes to the server. When
// the server can't be reached the change is kept (in LikesFile, for the account it was made under) and sent when
// it answers again; the window and consumers show it meanwhile.

// likesFile is what LikesFile holds: likes not yet sent, per account (song ids only). An account's likes stay
// there while it is signed out and are sent when it signs in again; they never go to another account.
type likesFile struct {
	Accounts []likesAccount `json:"accounts"`
	// the format before accounts: one account
	Server  string          `json:"server,omitempty"`
	User    string          `json:"user,omitempty"`
	Pending map[string]bool `json:"pending,omitempty"`
}

type likesAccount struct {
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

// saveLikes writes the likes waiting to be sent for the account signed in (owner-only, atomically); the other
// accounts' entries stay. The file goes when no account has any.
func (c *Core) saveLikes() {
	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return
	}
	a := c.client.Auth()
	pending := maps.Clone(c.pendingLikes)
	c.mu.Unlock()
	c.saveLikesFor(a, pending)
}

// saveLikesFor sets one account's entry in LikesFile.
func (c *Core) saveLikesFor(a subsonic.Auth, pending map[string]bool) {
	if c.opts.LikesFile == "" {
		return
	}
	c.likesFileMu.Lock()
	defer c.likesFileMu.Unlock()
	f := c.readLikesFileLocked()
	f.Accounts = slices.DeleteFunc(f.Accounts, func(e likesAccount) bool {
		return sameAccount(subsonic.Auth{Server: e.Server, User: e.User}, a)
	})
	if len(pending) > 0 {
		f.Accounts = append(f.Accounts, likesAccount{Server: a.Server, User: a.User, Pending: pending})
	}
	if len(f.Accounts) == 0 {
		os.Remove(c.opts.LikesFile)
		return
	}
	data, err := json.Marshal(likesFile{Accounts: f.Accounts})
	if err == nil {
		err = writeFileAtomic(c.opts.LikesFile, data)
	}
	if err != nil {
		c.opts.Logf("couldn't keep the likes waiting to be sent: %v", err)
	}
}

// readLikesFileLocked reads LikesFile (the older one-account format too); an unreadable file reads as empty.
func (c *Core) readLikesFileLocked() likesFile {
	var f likesFile
	data, err := os.ReadFile(c.opts.LikesFile)
	if err != nil || json.Unmarshal(data, &f) != nil {
		return likesFile{}
	}
	if f.Server != "" && len(f.Pending) > 0 {
		f.Accounts = append(f.Accounts, likesAccount{Server: f.Server, User: f.User, Pending: f.Pending})
	}
	f.Server, f.User, f.Pending = "", "", nil
	return f
}

// loadLikes reads the likes waiting to be sent for the account signed in (other accounts' stay in the file).
func (c *Core) loadLikes() {
	if c.opts.LikesFile == "" {
		return
	}
	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return
	}
	a := c.client.Auth()
	c.mu.Unlock()
	c.likesFileMu.Lock()
	f := c.readLikesFileLocked()
	c.likesFileMu.Unlock()
	found := false
	c.mu.Lock()
	for _, e := range f.Accounts {
		if c.client != nil && sameAccount(c.client.Auth(), a) && sameAccount(subsonic.Auth{Server: e.Server, User: e.User}, a) {
			for k, v := range e.Pending {
				c.pendingLikes[k] = v
				c.likes[k] = v
			}
			found = true
		}
	}
	c.mu.Unlock()
	if found {
		c.changed("likes")
	}
}

// forgetLikesLocked drops every like known here (sign-out, another account); the caller keeps the account's
// unsent ones with saveLikesFor first.
func (c *Core) forgetLikesLocked() {
	c.likes = map[string]bool{}
	c.pendingLikes = map[string]bool{}
}

// flushLikes sends the likes kept while the server couldn't be reached, to the account they were made under (cl
// must be the one signed in; it stops when the account changes). A like is dropped only when it is sent or the
// server says it can't ever be (subsonic.IsInvalidItem: the override goes too, so the server's state shows); any
// other failure (no answer, the login refused, a 5xx) stops the flush and keeps the rest. One flush runs at a time.
func (c *Core) flushLikes(ctx context.Context, cl *subsonic.Client) int {
	if !c.likesFlushMu.TryLock() {
		return 0
	}
	defer c.likesFlushMu.Unlock()
	a := cl.Auth()
	sent := 0
	for {
		c.mu.Lock()
		if c.client == nil || !sameAccount(c.client.Auth(), a) {
			c.mu.Unlock()
			return sent
		}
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
		if err != nil && !subsonic.IsInvalidItem(err) {
			if ctx.Err() == nil {
				c.opts.Logf("a kept like couldn't be sent (kept for later): %v", err)
			}
			return sent
		}
		c.mu.Lock()
		if c.client == nil || !sameAccount(c.client.Auth(), a) {
			c.mu.Unlock()
			return sent
		}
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
