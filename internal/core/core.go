// Package core is GoobMusic without a UI: the server login, the queue, playback through mpv, lyrics, scrobbling,
// and the media source that shows all of it to GoobBar and GoobLink. The app (Wails) and the tests drive it.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/keychain"
	"goobmusic/internal/offline"
	"goobmusic/internal/player"
	"goobmusic/internal/queue"
	"goobmusic/internal/subsonic"
)

// SourceID is GoobMusic's media source id (and its signing identifier on macOS).
const SourceID = "dev.goob.music"

// Options set up the core.
type Options struct {
	AudioOutput string // mpv ao: "" system default, "null" in tests
	Volume      float64
	Gapless     bool
	Scrobble    bool
	// Plays hears about plays by the same rule as the report to the server ("now playing" at the start, a
	// listen after half the song or 4 minutes, songs over 30 s): ListenBrainz and Last.fm (internal/scrobble).
	// nil: none. SetPlays changes it.
	Plays PlayReporter
	// Keychain stores the login; nil keeps it in memory only (tests).
	Keychain Keychain
	// OnChange is called (on its own goroutine, one call at a time) when something the UI shows changed:
	// "state", "queue", "lyrics", "likes", "account", "connection", "consumers".
	OnChange func(what string)
	Seed     uint64 // shuffle seed for tests; 0 random
	// QueueFile is where the queue is kept between runs (in the user's settings folder); empty keeps nothing.
	// RememberQueue is the user's switch for it.
	QueueFile     string
	RememberQueue bool
	// LikesFile keeps likes made while the server couldn't be reached until they are sent (empty: memory only).
	LikesFile string
	// Offline holds the downloads (nil: none). The core plays downloaded songs from their files, uses their kept
	// lyrics and covers, and keeps plays made while the server can't be reached for later.
	Offline *offline.Manager
	// DownloadsOff: the user's switch for downloads is off (the files stay; nothing is fetched, shown or played
	// from them).
	DownloadsOff bool
	// LevelsOff: the user's switch "Send sound levels to visualisers" is off (the analysis never runs)
	LevelsOff bool
	// ShowWindow brings the app's window to the front (a consumer's `show`: GoobBar's Library button); with
	// toggle (`show` with `toggle: true`) it hides the window instead when it is already in front. nil: there is
	// no window, and the source doesn't offer `show`.
	ShowWindow func(toggle bool)
	Logf       func(format string, args ...any)
}

// PlayReporter is told about plays (see Options.Plays). Its methods must not call back into the core.
type PlayReporter interface {
	// Active: it wants plays now (some service is on and connected).
	Active() bool
	NowPlaying(song subsonic.Song)
	// Listened: the song counts as listened to; it began at started.
	Listened(song subsonic.Song, started time.Time)
}

// Keychain is where the login is kept.
type Keychain interface {
	Set(account string, data []byte) error
	Get(account string) ([]byte, error)
	Delete(account string) error
}

// SystemKeychain is the system's credential store.
type SystemKeychain struct{}

func (SystemKeychain) Set(a string, d []byte) error { return keychain.Set(a, d) }
func (SystemKeychain) Get(a string) ([]byte, error) { return keychain.Get(a) }
func (SystemKeychain) Delete(a string) error        { return keychain.Delete(a) }

const loginAccount = "server-login"

// Core is the music core. Its methods are safe from any goroutine.
type Core struct {
	opts Options
	p    *player.Player

	mu         sync.Mutex
	client     *subsonic.Client
	q          *queue.Queue
	nextUID    uint64  // what mpv has queued after the current item
	loadedUID  uint64  // what mpv is playing (or opening)
	loadStart  float64 // where loadedUID starts
	lastActive time.Time
	expectIdle bool
	// failures: errorsRow counts items in a row that ended in an error before ever opening; failFirst is where
	// that run began (and failPos the position there), where playback lands when it gives up
	errorsRow    int
	failFirst    uint64
	failPos      float64
	problem      string  // shown while playback is stopped by a failure
	resumeAt     float64 // where Play resumes the current item when nothing is loaded
	playSeq      uint64  // one per play of an item (a repeat is a new play), for scrobbling
	queueGen     uint64  // one per queue replacement; late hand-over finds belong to one generation
	handGen      uint64  // one per hand-over request: a newer one wins over one still looking its song up
	openWait     map[uint64]chan error
	srcMu        sync.Mutex // StartSource and StopSource one at a time
	art          artCache
	origin       *Origin         // where the queue was started from, if known (see remember.go)
	originIDs    map[string]bool // the ids of that list's songs
	rem          rememberState
	lyrics       map[string]*subsonic.Lyrics // by song id; nil value: the server has none
	lyricsFor    uint64                      // the queue uid the published lyrics are for
	lyricsMissed uint64                      // the queue uid whose lyrics couldn't be fetched
	listen       listening
	likes        map[string]bool // likes changed here, by song id (see likes.go)
	pendingLikes map[string]bool // of those, the ones waiting for the server
	likesFileMu  sync.Mutex
	likesFlushMu sync.Mutex // one flushLikes at a time
	scrobble     bool
	plays        atomic.Pointer[playsBox]
	gapless      bool

	downloadsOff bool
	online       bool
	offlineSince time.Time
	confirming   chan struct{} // a ping checking a failed request is under way
	netPoke      chan struct{}

	src    *ms.Source
	srcErr error
	// sound levels (levels.go): the analysis is on, the loop runs, wake the loop; a consumer asked for them; the
	// user's switch is off; one change of the analysis at a time
	levelsOn      bool
	levelsRunning bool
	levelsWanted  bool
	levelsOff     bool
	levelsMu      sync.Mutex
	levelsKick    chan struct{}
	consumers     []ms.ConsumerInfo
	devices       []ms.OfferedDevice // other devices consumers offer (GoobLink: the phone), for the hand-over buttons

	changes   chan string
	quit      chan struct{}
	closeOnce sync.Once
}

// New starts the core and its player. It reads the stored login, if any.
func New(o Options) (*Core, error) {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	c := &Core{opts: o, q: queue.New(o.Seed), lyrics: map[string]*subsonic.Lyrics{}, scrobble: o.Scrobble,
		gapless: o.Gapless, changes: make(chan string, 64), quit: make(chan struct{}), openWait: map[uint64]chan error{},
		online: true, netPoke: make(chan struct{}, 1), downloadsOff: o.DownloadsOff, levelsOff: o.LevelsOff,
		likes: map[string]bool{}, pendingLikes: map[string]bool{}, levelsKick: make(chan struct{}, 1)}
	c.rem.file, c.rem.remember = o.QueueFile, o.RememberQueue
	c.SetPlays(o.Plays)
	p, err := player.New(player.Options{AudioOutput: o.AudioOutput, Volume: o.Volume, Gapless: o.Gapless}, c.playerEvent)
	if err != nil {
		return nil, err
	}
	c.p = p
	if o.Keychain != nil {
		if data, err := o.Keychain.Get(loginAccount); err == nil {
			var a subsonic.Auth
			if json.Unmarshal(data, &a) == nil && a.Server != "" {
				c.client = subsonic.New(a)
			}
		}
	}
	c.offlineAccount()
	c.loadLikes()
	go c.notifier()
	go c.ticker()
	c.restoreSaved()
	go c.watcher()
	return c, nil
}

// Close stops serving and playing.
func (c *Core) Close() {
	c.closeOnce.Do(func() {
		c.StopSource() // waits for consumers' commands in flight, which use the player
		c.saveNow()    // the queue and the position, before the player goes
		c.stopSaving()
		close(c.quit)
		c.p.Close()
	})
}

func (c *Core) changed(what string) {
	select {
	case c.changes <- what:
	default:
	}
}

// notifier passes changes to OnChange one at a time, merging bursts.
func (c *Core) notifier() {
	for {
		select {
		case <-c.quit:
			return
		case w := <-c.changes:
			pending := map[string]bool{w: true}
		drain:
			for {
				select {
				case w := <-c.changes:
					pending[w] = true
				default:
					break drain
				}
			}
			for _, k := range []string{"account", "connection", "queue", "state", "lyrics", "likes", "consumers"} {
				if pending[k] && c.opts.OnChange != nil {
					c.opts.OnChange(k)
				}
			}
		}
	}
}

// --- account ---

// Account is who is signed in.
type Account struct {
	SignedIn bool   `json:"signedIn"`
	Server   string `json:"server"`
	User     string `json:"user"`
	// Insecure: the server is reached over plain http, so the login token travels unencrypted.
	Insecure bool `json:"insecure"`
}

// Account says who is signed in.
func (c *Core) Account() Account {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return Account{}
	}
	a := c.client.Auth()
	return Account{SignedIn: true, Server: a.Server, User: a.User, Insecure: strings.HasPrefix(strings.ToLower(a.Server), "http://")}
}

// SignIn checks the login with the server and keeps it (as a salted token) in the keychain.
func (c *Core) SignIn(ctx context.Context, server, user, password string) error {
	if user == "" || password == "" {
		return errors.New("Enter the user name and password")
	}
	a, err := subsonic.NewAuth(server, user, password)
	if err != nil {
		return err
	}
	cl := subsonic.New(a)
	if err := cl.Ping(ctx); err != nil {
		if subsonic.IsAuth(err) {
			return errors.New("The server didn't accept that user name and password")
		}
		return err
	}
	if c.opts.Keychain != nil {
		data, _ := json.Marshal(a)
		if err := c.opts.Keychain.Set(loginAccount, data); err != nil {
			return errors.New("Signed in, but the login couldn't be saved in the keychain")
		}
	}
	c.mu.Lock()
	old := c.client
	c.client = cl
	c.lyrics = map[string]*subsonic.Lyrics{}
	other := old != nil && !sameAccount(old.Auth(), a)
	var oldLikes map[string]bool
	if other { // another server or user: nothing of the old queue carries over; its unsent likes wait for it
		oldLikes = maps.Clone(c.pendingLikes)
		c.clearAllLocked()
		c.forgetLikesLocked()
	}
	c.mu.Unlock()
	if other {
		c.p.Stop()
		c.forgetFile()
		c.saveLikesFor(old.Auth(), oldLikes)
		c.changed("queue")
		c.publishAll()
	}
	c.setOnline(true)
	c.offlineAccount()
	c.loadLikes()
	c.changed("account")
	c.restoreSaved()
	go c.reconnected() // this account's likes and plays kept from before, then the downloads
	return nil
}

// offlineAccount shows the downloads of the account signed in (none when signed out).
func (c *Core) offlineAccount() {
	if c.opts.Offline == nil {
		return
	}
	c.mu.Lock()
	var a subsonic.Auth
	if c.client != nil {
		a = c.client.Auth()
	}
	c.mu.Unlock()
	if c.downloadsOff {
		a = subsonic.Auth{}
	}
	c.opts.Offline.SetAccount(a.Server, a.User)
}

// SetDownloads turns the downloads on or off (off keeps the files but neither uses nor fetches them).
func (c *Core) SetDownloads(on bool) {
	c.mu.Lock()
	c.downloadsOff = !on
	c.mu.Unlock()
	c.offlineAccount()
	if on {
		go c.syncDownloads()
	}
}

// SignOut forgets the login, stops playback and empties the queue.
func (c *Core) SignOut() error {
	if c.opts.Keychain != nil {
		if err := c.opts.Keychain.Delete(loginAccount); err != nil {
			return err
		}
	}
	c.mu.Lock()
	old := c.client
	var oldLikes map[string]bool
	c.client = nil
	c.clearAllLocked()
	if old != nil {
		oldLikes = maps.Clone(c.pendingLikes)
	}
	c.forgetLikesLocked() // the unsent ones stay in the file for this account's next sign-in
	c.mu.Unlock()
	c.p.Stop()
	c.forgetFile()
	if old != nil {
		c.saveLikesFor(old.Auth(), oldLikes)
	}
	c.offlineAccount() // the downloads stay on disk for the next sign-in
	c.changed("account")
	c.changed("queue")
	c.publishAll()
	return nil
}

// clearAllLocked empties the queue and forgets where it came from (sign-out, another account).
func (c *Core) clearAllLocked() {
	c.q.Clear()
	c.queueGen++
	c.problem, c.resumeAt = "", 0
	c.expectIdle = true
	c.loadedUID, c.nextUID = 0, 0
	c.setOriginLocked(nil, nil)
}

// Playlists lists the playlists: the signed-in user's own, or with shared also those other users made public.
func (c *Core) Playlists(ctx context.Context, shared bool) ([]subsonic.Playlist, error) {
	cl, err := c.needClient()
	if err != nil {
		return nil, err
	}
	list, err := cl.Playlists(ctx)
	if err != nil {
		return nil, err
	}
	return subsonic.OwnPlaylists(list, cl.Auth().User, shared), nil
}

// Client is the server client, or nil when signed out.
func (c *Core) Client() *subsonic.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client
}

var errSignedOut = errors.New("Not signed in to a server")

func (c *Core) needClient() (*subsonic.Client, error) {
	if cl := c.Client(); cl != nil {
		return cl, nil
	}
	return nil, errSignedOut
}

// --- settings that reach the core ---

// SetScrobble turns reporting plays to the server on or off.
func (c *Core) SetScrobble(on bool) {
	c.mu.Lock()
	c.scrobble = on
	c.mu.Unlock()
}

type playsBox struct{ r PlayReporter }

// SetPlays sets who else hears about plays (nil: nobody).
func (c *Core) SetPlays(r PlayReporter) { c.plays.Store(&playsBox{r}) }

// Player is the player (for measurements).
func (c *Core) Player() *player.Player { return c.p }

// ticker counts listening time for scrobbles.
func (c *Core) ticker() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	last := time.Now()
	n := 0
	for {
		select {
		case <-c.quit:
			return
		case now := <-t.C:
			c.countListening(now.Sub(last))
			last = now
			if n++; n%15 == 0 && c.p.Status().Loaded && !c.p.Status().Paused {
				c.scheduleSave() // the position moves on while playing
			}
		}
	}
}
