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
	"goobmusic/internal/subsonic"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Music is the service the window calls: the library, the player and the queue. Every change is announced with
// the event "music:changed" (data: "state", "queue", "lyrics", "account" or "consumers"); the window then asks for
// what changed.
type Music struct {
	c *core.Core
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

func (m *Music) Artists() ([]subsonic.Artist, error) {
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.Artists(c)
}

func (m *Music) Artist(id string) (ArtistPage, error) {
	cl, err := m.client()
	if err != nil {
		return ArtistPage{}, err
	}
	c, cancel := ctx()
	defer cancel()
	a, al, err := cl.Artist(c, id)
	return ArtistPage{a, al}, err
}

// Albums lists every album, sorted by kind (alphabeticalByName, alphabeticalByArtist, newest, recent, frequent).
func (m *Music) Albums(kind string) ([]subsonic.Album, error) {
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return cl.AllAlbums(c, kind)
}

func (m *Music) Album(id string) (AlbumPage, error) {
	cl, err := m.client()
	if err != nil {
		return AlbumPage{}, err
	}
	c, cancel := ctx()
	defer cancel()
	a, s, err := cl.Album(c, id)
	return AlbumPage{a, s}, err
}

// Playlists lists the user's own playlists, or with shared also those other users made public.
func (m *Music) Playlists(shared bool) ([]subsonic.Playlist, error) {
	c, cancel := ctx()
	defer cancel()
	return m.c.Playlists(c, shared)
}

func (m *Music) Playlist(id string) (PlaylistPage, error) {
	cl, err := m.client()
	if err != nil {
		return PlaylistPage{}, err
	}
	c, cancel := ctx()
	defer cancel()
	p, s, err := cl.Playlist(c, id)
	return PlaylistPage{p, s}, err
}

func (m *Music) Liked() (subsonic.Starred, error) {
	cl, err := m.client()
	if err != nil {
		return subsonic.Starred{}, err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.Starred(c)
}

func (m *Music) Search(query string) (subsonic.SearchResult, error) {
	cl, err := m.client()
	if err != nil {
		return subsonic.SearchResult{}, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return subsonic.SearchResult{}, nil
	}
	c, cancel := ctx()
	defer cancel()
	return cl.Search(c, query, 50, 24, 12, 0)
}

// AlbumList is one page of albums of a kind (newest, recent, frequent, random, starred, alphabeticalByName, ...),
// for Home's shelves and their "Show all" pages.
func (m *Music) AlbumList(kind string, size, offset int) ([]subsonic.Album, error) {
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.AlbumList(c, kind, max(1, min(size, 500)), max(0, offset))
}

// RandomSongs is a random pick of songs.
func (m *Music) RandomSongs(size int) ([]subsonic.Song, error) {
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.RandomSongs(c, max(1, min(size, 500)))
}

// Songs is one page of every song in the library (count at most 500).
func (m *Music) Songs(offset, count int) ([]subsonic.Song, error) {
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.Songs(c, max(0, offset), max(1, min(count, 500)))
}

// ArtistExtras is what an artist page shows besides the albums; each part is empty when the server has none.
type ArtistExtras struct {
	TopSongs []subsonic.Song   `json:"topSongs"`
	Similar  []subsonic.Artist `json:"similar"`
}

// ArtistExtras asks for the artist's top songs and similar artists. A server without either call gives empty
// lists, not an error.
func (m *Music) ArtistExtras(id, name string) (ArtistExtras, error) {
	cl, err := m.client()
	if err != nil {
		return ArtistExtras{}, err
	}
	c, cancel := ctx()
	defer cancel()
	var x ArtistExtras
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
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	c, cancel := ctx()
	defer cancel()
	r, err := cl.Search(c, query, 100, 0, 0, max(0, offset))
	return r.Songs, err
}

// AddToPlaylist appends songs to one of the user's playlists.
func (m *Music) AddToPlaylist(playlistID string, songIDs []string) error {
	cl, err := m.client()
	if err != nil {
		return err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.AddToPlaylist(c, playlistID, songIDs...)
}

// CreatePlaylist makes a new playlist holding the given songs.
func (m *Music) CreatePlaylist(name string, songIDs []string) (subsonic.Playlist, error) {
	cl, err := m.client()
	if err != nil {
		return subsonic.Playlist{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return subsonic.Playlist{}, errors.New("A playlist needs a name")
	}
	c, cancel := ctx()
	defer cancel()
	return cl.CreatePlaylist(c, name, songIDs...)
}

// SetLiked stars or unstars a song.
func (m *Music) SetLiked(songID string, on bool) error {
	cl, err := m.client()
	if err != nil {
		return err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.Star(c, on, songID)
}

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
func (m *Music) SourceStatus() core.SourceStatus      { return m.c.SourceStatus() }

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
		fctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		f.it, f.err = get(fctx)
		cancel()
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
	mime string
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

func coverMiddleware(c *core.Core) application.Middleware {
	cache := &coverCache{}
	sem := make(chan struct{}, 4) // a few at a time, so covers don't starve the music stream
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
			it, err := cache.fetch(r.Context(), key, func(cx context.Context) (coverItem, error) {
				select {
				case sem <- struct{}{}:
				case <-cx.Done():
					return coverItem{}, cx.Err()
				}
				defer func() { <-sem }()
				data, mime, err := cl.Cover(cx, id, size)
				return coverItem{data: data, mime: mime, used: time.Now()}, err
			})
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", it.mime)
			w.Header().Set("Cache-Control", "max-age=3600")
			w.Write(it.data)
		})
	}
}
