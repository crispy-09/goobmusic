package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"goobmusic/internal/core"
	"goobmusic/internal/offline"
	"goobmusic/internal/subsonic"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Music is the service the window calls: the library, the player and the queue. Every change is announced with
// the event "music:changed" (data: "state", "queue", "lyrics", "account" or "consumers"); the window then asks for
// what changed.
type Music struct {
	c   *core.Core
	off *offline.Manager // nil: no downloads
	// downloadsOn is the setting "downloads" (the feature's switch)
	downloadsOn func() bool
	settings    *Settings
	appFolder   string
	// canTellMetered: the system says whether the network is metered (the switch in Settings > Downloads)
	canTellMetered bool
	// previewPhone: a development instance pretends a linked phone is offered (GOOBMUSIC_PREVIEW_PHONE), so the
	// hand-over buttons can be looked at without being a media source
	previewPhone bool
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func (m *Music) client() (*subsonic.Client, error) {
	if cl := m.c.Client(); cl != nil {
		return cl, nil
	}
	return nil, errors.New("Not signed in to a server")
}

// --- account ---

func (m *Music) Account() core.Account { return m.c.Account() }

func (m *Music) SignIn(server, user, password string) error {
	c, cancel := ctx()
	defer cancel()
	return m.c.SignIn(c, server, user, password)
}

func (m *Music) SignOut() error { return m.c.SignOut() }

// --- library ---

type ArtistPage struct {
	Artist subsonic.Artist  `json:"artist"`
	Albums []subsonic.Album `json:"albums"`
}

type AlbumPage struct {
	Album subsonic.Album  `json:"album"`
	Songs []subsonic.Song `json:"songs"`
}

type PlaylistPage struct {
	Playlist subsonic.Playlist `json:"playlist"`
	Songs    []subsonic.Song   `json:"songs"`
}

// errNotKept: the server can't be reached and what was asked for isn't downloaded.
var errNotKept = errors.New("The server can't be reached, and this isn't downloaded.")

// lib runs a library call against the server. While the server can't be reached (known, or found by this call),
// the downloaded library answers instead through off (nil: no offline answer); ok false from off means it isn't
// downloaded either.
func lib[T any](m *Music, timeout time.Duration, call func(context.Context, *subsonic.Client) (T, error), off func(*offline.Manager) (T, bool)) (T, error) {
	var zero T
	offline := func() (T, error) {
		if m.off != nil && off != nil && m.downloadsOn() {
			if v, ok := off(m.off); ok {
				return v, nil
			}
		}
		return zero, errNotKept
	}
	cl, err := m.client()
	if err != nil {
		return zero, err
	}
	if !m.c.Online() {
		return offline()
	}
	c, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	v, err := call(c, cl)
	m.c.NetResult(err)
	if err != nil && subsonic.IsUnreachable(err) {
		return offline()
	}
	return v, err
}

const callTimeout = 30 * time.Second

func (m *Music) Artists() ([]subsonic.Artist, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) ([]subsonic.Artist, error) { return cl.Artists(c) },
		func(o *offline.Manager) ([]subsonic.Artist, bool) { return o.Artists(), true })
}

func (m *Music) Artist(id string) (ArtistPage, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) (ArtistPage, error) {
		a, al, err := cl.Artist(c, id)
		return ArtistPage{a, al}, err
	}, func(o *offline.Manager) (ArtistPage, bool) {
		a, al, ok := o.Artist(id)
		return ArtistPage{a, al}, ok
	})
}

// Albums lists every album, sorted by kind (alphabeticalByName, alphabeticalByArtist, newest, recent, frequent).
func (m *Music) Albums(kind string) ([]subsonic.Album, error) {
	return lib(m, 2*time.Minute, func(c context.Context, cl *subsonic.Client) ([]subsonic.Album, error) { return cl.AllAlbums(c, kind) },
		func(o *offline.Manager) ([]subsonic.Album, bool) { return o.Albums(kind), true })
}

func (m *Music) Album(id string) (AlbumPage, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) (AlbumPage, error) {
		a, s, err := cl.Album(c, id)
		return AlbumPage{a, s}, err
	}, func(o *offline.Manager) (AlbumPage, bool) {
		a, s, ok := o.Album(id)
		return AlbumPage{a, s}, ok
	})
}

// Playlists lists the user's own playlists, or with shared also those other users made public.
func (m *Music) Playlists(shared bool) ([]subsonic.Playlist, error) {
	user := m.c.Account().User
	return lib(m, callTimeout, func(c context.Context, _ *subsonic.Client) ([]subsonic.Playlist, error) {
		return m.c.Playlists(c, shared)
	},
		func(o *offline.Manager) ([]subsonic.Playlist, bool) {
			return subsonic.OwnPlaylists(o.Playlists(), user, shared), true
		})
}

func (m *Music) Playlist(id string) (PlaylistPage, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) (PlaylistPage, error) {
		p, s, err := cl.Playlist(c, id)
		return PlaylistPage{p, s}, err
	}, func(o *offline.Manager) (PlaylistPage, bool) {
		p, s, ok := o.Playlist(id)
		return PlaylistPage{p, s}, ok
	})
}

func (m *Music) Liked() (subsonic.Starred, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) (subsonic.Starred, error) { return cl.Starred(c) },
		func(o *offline.Manager) (subsonic.Starred, bool) { return o.Liked(), true })
}

func (m *Music) Search(query string) (subsonic.SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return subsonic.SearchResult{}, nil
	}
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) (subsonic.SearchResult, error) {
		return cl.Search(c, query, 50, 24, 12, 0)
	}, func(o *offline.Manager) (subsonic.SearchResult, bool) { return o.Search(query), true })
}

// AlbumList is one page of albums of a kind (newest, recent, frequent, random, starred, alphabeticalByName, ...),
// for Home's shelves and their "Show all" pages.
func (m *Music) AlbumList(kind string, size, offset int) ([]subsonic.Album, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) ([]subsonic.Album, error) {
		return cl.AlbumList(c, kind, max(1, min(size, 500)), max(0, offset))
	}, func(o *offline.Manager) ([]subsonic.Album, bool) {
		if kind == "frequent" || kind == "starred" {
			return []subsonic.Album{}, true // not known offline
		}
		all := o.Albums(kind)
		from := min(max(0, offset), len(all))
		return all[from:min(len(all), from+max(1, size))], true
	})
}

// RandomSongs is a random pick of songs.
func (m *Music) RandomSongs(size int) ([]subsonic.Song, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) ([]subsonic.Song, error) {
		return cl.RandomSongs(c, max(1, min(size, 500)))
	}, func(o *offline.Manager) ([]subsonic.Song, bool) { return o.RandomSongs(size), true })
}

// Songs is one page of every song in the library (count at most 500).
func (m *Music) Songs(offset, count int) ([]subsonic.Song, error) {
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) ([]subsonic.Song, error) {
		return cl.Songs(c, max(0, offset), max(1, min(count, 500)))
	}, func(o *offline.Manager) ([]subsonic.Song, bool) { return page(o.Songs(), offset, count), true })
}

func page[T any](all []T, offset, count int) []T {
	from := min(max(0, offset), len(all))
	return all[from:min(len(all), from+max(1, min(count, 500)))]
}

// ArtistExtras is what an artist page shows besides the albums; each part is empty when the server has none.
type ArtistExtras struct {
	TopSongs []subsonic.Song   `json:"topSongs"`
	Similar  []subsonic.Artist `json:"similar"`
}

// ArtistExtras asks for the artist's top songs and similar artists. A server without either call (or one that
// can't be reached) gives empty lists, not an error.
func (m *Music) ArtistExtras(id, name string) (ArtistExtras, error) {
	x := ArtistExtras{TopSongs: []subsonic.Song{}, Similar: []subsonic.Artist{}}
	cl, err := m.client()
	if err != nil {
		return x, err
	}
	if !m.c.Online() {
		return x, nil
	}
	c, cancel := ctx()
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { x.TopSongs, _ = cl.TopSongs(c, name, 10) })
	wg.Go(func() { x.Similar, _ = cl.SimilarArtists(c, id, 12) })
	wg.Wait()
	if x.TopSongs == nil {
		x.TopSongs = []subsonic.Song{}
	}
	if x.Similar == nil {
		x.Similar = []subsonic.Artist{}
	}
	return x, nil
}

// SearchSongs is a further page of songs for a search (the results page's "more").
func (m *Music) SearchSongs(query string, offset int) ([]subsonic.Song, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	return lib(m, callTimeout, func(c context.Context, cl *subsonic.Client) ([]subsonic.Song, error) {
		r, err := cl.Search(c, query, 100, 0, 0, max(0, offset))
		return r.Songs, err
	}, func(o *offline.Manager) ([]subsonic.Song, bool) { return []subsonic.Song{}, true })
}

// errOfflineChange: changes need the server.
var errOfflineChange = errors.New("The server can't be reached. Try again when it's back.")

// change runs a call that changes something on the server (not possible offline).
func (m *Music) change(call func(context.Context, *subsonic.Client) error) error {
	cl, err := m.client()
	if err != nil {
		return err
	}
	if !m.c.Online() && !m.c.CheckServer() {
		return errOfflineChange
	}
	c, cancel := ctx()
	defer cancel()
	err = call(c, cl)
	m.c.NetResult(err)
	if subsonic.IsUnreachable(err) {
		return errOfflineChange
	}
	return err
}

// AddToPlaylist appends songs to one of the user's playlists.
func (m *Music) AddToPlaylist(playlistID string, songIDs []string) error {
	return m.change(func(c context.Context, cl *subsonic.Client) error { return cl.AddToPlaylist(c, playlistID, songIDs...) })
}

// CreatePlaylist makes a new playlist holding the given songs.
func (m *Music) CreatePlaylist(name string, songIDs []string) (subsonic.Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return subsonic.Playlist{}, errors.New("A playlist needs a name")
	}
	var p subsonic.Playlist
	err := m.change(func(c context.Context, cl *subsonic.Client) (err error) {
		p, err = cl.CreatePlaylist(c, name, songIDs...)
		return err
	})
	return p, err
}

// CanTellMetered says whether this system tells metered networks apart (Settings > Downloads shows the switch).
func (m *Music) CanTellMetered() bool { return m.canTellMetered }

// SetLiked likes or unlikes a song. While the server can't be reached the change is kept and sent later
// (Queued); the window, the queue and the media source show it at once either way.
func (m *Music) SetLiked(songID string, on bool) (core.LikeResult, error) {
	return m.c.SetLiked(songID, on)
}

// Likes are the likes changed in this run, by song id; they win over the `starred` of fetched lists.
func (m *Music) Likes() map[string]bool { return m.c.Likes() }

// --- playing ---

func (m *Music) PlaySongs(songs []subsonic.Song, start int) error { return m.c.PlaySongs(songs, start) }

// PlaySongsFrom is PlaySongs for the songs of an album, playlist or artist (view "album", "playlist" or "artist").
func (m *Music) PlaySongsFrom(songs []subsonic.Song, start int, origin *core.Origin) error {
	return m.c.PlaySongsFrom(songs, start, origin)
}
func (m *Music) Enqueue(songs []subsonic.Song, next bool) error { return m.c.Enqueue(songs, next) }
func (m *Music) Play()                                          { m.c.Play() }
func (m *Music) Pause()                                         { m.c.Pause() }
func (m *Music) TogglePlay()                                    { m.c.TogglePlay() }
func (m *Music) Next()                                          { m.c.Next() }
func (m *Music) Previous()                                      { m.c.Previous() }
func (m *Music) Seek(pos float64)                               { m.c.Seek(pos) }
func (m *Music) SetShuffle(on bool)                             { m.c.SetShuffle(on) }
func (m *Music) SetRepeat(mode string)                          { m.c.SetRepeat(mode) }

// Queue edits name the item by its uid (QueueView.items[].UID), so an edit can't hit another song when the queue
// changed meanwhile; they fail with "The queue has changed" when the item is gone.
func (m *Music) JumpTo(uid uint64) error           { return m.c.JumpTo(uid) }
func (m *Music) MoveItem(uid uint64, to int) error { return m.c.MoveItem(uid, to) }
func (m *Music) RemoveItem(uid uint64) error       { return m.c.RemoveItem(uid) }

// ClearQueue empties the queue and returns it, for RestoreQueue (undo).
func (m *Music) ClearQueue() core.SavedQueue          { return m.c.ClearQueue() }
func (m *Music) RestoreQueue(q core.SavedQueue) error { return m.c.RestoreQueue(q) }
func (m *Music) NowPlaying() core.NowPlaying          { return m.c.NowPlaying() }
func (m *Music) Queue() core.QueueView                { return m.c.Queue() }
func (m *Music) Lyrics() core.LyricsView              { return m.c.Lyrics() }
func (m *Music) SourceStatus() core.SourceStatus {
	st := m.c.SourceStatus()
	if m.previewPhone {
		st.Devices = append(st.Devices, core.Device{Via: "preview", ID: "phone", Name: "Phone", Kind: "phone", App: "GoobLink", Reachable: true, Playing: true})
	}
	return st
}

// MoveMusic asks the app that offers a device (GoobLink: the phone) to move the music: to "device" (what plays
// here goes there) or "source" (what the device plays comes here).
func (m *Music) MoveMusic(via, device, to string) error {
	if m.previewPhone && via == "preview" {
		return nil
	}
	return m.c.MoveMusic(via, device, to)
}

// handOver is the device the hand-over buttons and menu entries use, and which of them make sense now: "to"
// while something plays here, "from" while the device plays. nil when they are switched off or no app offers a
// device that can be reached now.
func (m *Music) handOver() (d *core.Device, to, from bool) {
	if !m.settings.Bool("phoneButtons", true) {
		return nil, false, false
	}
	for _, x := range m.SourceStatus().Devices {
		if x.Reachable {
			d = &x
			break
		}
	}
	if d == nil {
		return nil, false, false
	}
	return d, m.c.NowPlaying().Playback == "playing", d.Playing
}

// --- cover art, served to the page at /cover/<id>?size=<px> so no URL with the login reaches it ---

type coverCache struct {
	mu       sync.Mutex
	items    map[string]coverItem
	bytes    int
	inflight map[string]*coverFetch // one fetch per cover, however many requests wait for it
}

type coverFetch struct {
	done chan struct{}
	it   coverItem
	err  error
}

// fetch returns the cover for k, fetching it once for all concurrent callers.
func (cc *coverCache) fetch(ctx context.Context, k string, get func(context.Context) (coverItem, error)) (coverItem, error) {
	if it, ok := cc.get(k); ok {
		return it, nil
	}
	cc.mu.Lock()
	if cc.inflight == nil {
		cc.inflight = map[string]*coverFetch{}
	}
	f, waiting := cc.inflight[k]
	if !waiting {
		f = &coverFetch{done: make(chan struct{})}
		cc.inflight[k] = f
	}
	cc.mu.Unlock()
	if !waiting {
		// not tied to the first caller's request: others may still want it if that one goes away
		f.it, f.err = get(context.Background()) // get sets its own time limits
		if f.err == nil {
			cc.put(k, f.it)
		}
		cc.mu.Lock()
		delete(cc.inflight, k)
		cc.mu.Unlock()
		close(f.done)
	}
	select {
	case <-f.done:
		return f.it, f.err
	case <-ctx.Done():
		return coverItem{}, ctx.Err()
	}
}

type coverItem struct {
	data []byte
	used time.Time
}

const coverCacheBytes = 48 << 20

func (cc *coverCache) get(k string) (coverItem, bool) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	it, ok := cc.items[k]
	if ok {
		it.used = time.Now()
		cc.items[k] = it
	}
	return it, ok
}

func (cc *coverCache) put(k string, it coverItem) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if cc.items == nil {
		cc.items = map[string]coverItem{}
	}
	if old, ok := cc.items[k]; ok {
		cc.bytes -= len(old.data)
	}
	cc.items[k] = it
	cc.bytes += len(it.data)
	for cc.bytes > coverCacheBytes && len(cc.items) > 1 {
		var oldK string
		var old time.Time
		for k2, v := range cc.items {
			if k2 != k && (oldK == "" || v.used.Before(old)) {
				oldK, old = k2, v.used
			}
		}
		cc.bytes -= len(cc.items[oldK].data)
		delete(cc.items, oldK)
	}
}

func coverMiddleware(c *core.Core, off *offline.Manager) application.Middleware {
	cache := &coverCache{}
	// a few at a time, so covers don't starve the music stream; newest first, so after a fast scroll the covers
	// in view come before the ones scrolled past
	sem := newLIFO(6)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/cover/") {
				next.ServeHTTP(w, r)
				return
			}
			id := strings.TrimPrefix(r.URL.Path, "/cover/")
			size, _ := strconv.Atoi(r.URL.Query().Get("size"))
			if size <= 0 || size > 1200 {
				size = 300
			}
			key := id + "\n" + strconv.Itoa(size)
			cl := c.Client()
			if cl == nil || id == "" {
				http.NotFound(w, r)
				return
			}
			// kept with a download: from disk (also with the server unreachable)
			if off != nil && size <= 600 {
				if data, ok := off.Cover(id); ok {
					writeCover(w, data)
					return
				}
			}
			if !c.Online() {
				http.NotFound(w, r)
				return
			}
			it, err := cache.fetch(r.Context(), key, func(bg context.Context) (coverItem, error) {
				wait, cancelWait := context.WithTimeout(bg, 2*time.Minute) // a long wait after a fast scroll
				err := sem.acquire(wait)
				cancelWait()
				if err != nil {
					return coverItem{}, err
				}
				defer sem.release()
				cx, cancel := context.WithTimeout(bg, 20*time.Second) // the fetch itself
				defer cancel()
				data, _, err := cl.Cover(cx, id, size) // the declared type is not trusted (writeCover)
				if subsonic.IsUnreachable(err) {
					c.NetResult(err)
				}
				return coverItem{data: data, used: time.Now()}, err
			})
			if err != nil {
				http.NotFound(w, r)
				return
			}
			writeCover(w, it.data)
		})
	}
}

// writeCover answers a cover request. Covers are served at the app's own origin, so the server's Content-Type is
// not trusted: the bytes are sniffed and only raster image types are served as such; anything else (HTML, SVG,
// script) goes out as application/octet-stream, which the web view won't render. nosniff and a sandboxing CSP
// keep a mislabelled file from running as a page either way.
func writeCover(w http.ResponseWriter, data []byte) {
	h := w.Header()
	h.Set("Content-Type", coverType(data))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "max-age=3600")
	w.Write(data)
}

// coverType is the sniffed type of a cover when it is one of the raster image types the web views show, and
// application/octet-stream otherwise.
func coverType(data []byte) string {
	switch t := http.DetectContentType(data); t {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp":
		return t
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" && (string(data[8:12]) == "avif" || string(data[8:12]) == "avis") {
		return "image/avif"
	}
	return "application/octet-stream"
}

// lifo lets n holders in at a time; of those waiting, the one that came last goes first.
type lifo struct {
	mu      sync.Mutex
	free    int
	waiting []chan struct{}
}

func newLIFO(n int) *lifo { return &lifo{free: n} }

func (l *lifo) acquire(ctx context.Context) error {
	l.mu.Lock()
	if l.free > 0 {
		l.free--
		l.mu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	l.waiting = append(l.waiting, ch)
	l.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		l.mu.Lock()
		for i, w := range l.waiting {
			if w == ch {
				l.waiting = append(l.waiting[:i], l.waiting[i+1:]...)
				l.mu.Unlock()
				return ctx.Err()
			}
		}
		l.mu.Unlock()
		// handed the place just as the wait ended: pass it on
		l.release()
		return ctx.Err()
	}
}

func (l *lifo) release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.waiting); n > 0 {
		ch := l.waiting[n-1]
		l.waiting = l.waiting[:n-1]
		close(ch)
		return
	}
	l.free++
}
