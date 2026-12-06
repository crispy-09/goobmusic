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

func (m *Music) Playlists() ([]subsonic.Playlist, error) {
	cl, err := m.client()
	if err != nil {
		return nil, err
	}
	c, cancel := ctx()
	defer cancel()
	return cl.Playlists(c)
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
func (m *Music) Enqueue(songs []subsonic.Song, next bool)         { m.c.Enqueue(songs, next) }
func (m *Music) Play()                                            { m.c.Play() }
func (m *Music) Pause()                                           { m.c.Pause() }
func (m *Music) TogglePlay()                                      { m.c.TogglePlay() }
func (m *Music) Next()                                            { m.c.Next() }
func (m *Music) Previous()                                        { m.c.Previous() }
func (m *Music) Seek(pos float64)                                 { m.c.Seek(pos) }
func (m *Music) SetShuffle(on bool)                               { m.c.SetShuffle(on) }
func (m *Music) SetRepeat(mode string)                            { m.c.SetRepeat(mode) }
func (m *Music) JumpTo(index int) bool                            { return m.c.JumpTo(index) }
func (m *Music) MoveItem(from, to int) bool                       { return m.c.MoveItem(from, to) }
func (m *Music) RemoveItem(index int) bool                        { return m.c.RemoveItem(index) }
func (m *Music) ClearQueue()                                      { m.c.ClearQueue() }
func (m *Music) NowPlaying() core.NowPlaying                      { return m.c.NowPlaying() }
func (m *Music) Queue() core.QueueView                            { return m.c.Queue() }
func (m *Music) Lyrics() core.LyricsView                          { return m.c.Lyrics() }
func (m *Music) SourceStatus() core.SourceStatus                  { return m.c.SourceStatus() }

// --- cover art, served to the page at /cover/<id>?size=<px> so no URL with the login reaches it ---

type coverCache struct {
	mu    sync.Mutex
	items map[string]coverItem
	bytes int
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
	cc.items[k] = it
	cc.bytes += len(it.data)
	for cc.bytes > coverCacheBytes {
		var oldK string
		var old time.Time
		for k2, v := range cc.items {
			if oldK == "" || v.used.Before(old) {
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
			if it, ok := cache.get(key); ok {
				w.Header().Set("Content-Type", it.mime)
				w.Header().Set("Cache-Control", "max-age=3600")
				w.Write(it.data)
				return
			}
			cl := c.Client()
			if cl == nil || id == "" {
				http.NotFound(w, r)
				return
			}
			select {
			case sem <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			defer func() { <-sem }()
			cx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			data, mime, err := cl.Cover(cx, id, size)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			cache.put(key, coverItem{data: data, mime: mime, used: time.Now()})
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Cache-Control", "max-age=3600")
			w.Write(data)
		})
	}
}
