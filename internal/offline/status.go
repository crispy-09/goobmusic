package offline

import (
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"goobmusic/internal/subsonic"
)

// Status is what the Downloads view and the settings show.
type Status struct {
	Folder string `json:"folder"`
	Used   int64  `json:"used"`  // bytes the finished downloads take
	Limit  int64  `json:"limit"` // 0: none
	Free   int64  `json:"free"`  // free on the folder's disk (-1 unknown)
	Songs  int    `json:"songs"` // songs downloaded
	// Waiting: songs still to fetch (not counting failed ones); Failed: given up on until a retry.
	Waiting int  `json:"waiting"`
	Failed  int  `json:"failed"`
	Paused  bool `json:"paused"`
	// Metered: held back because the network is metered (SetMetered), apart from the user's Paused.
	Metered bool `json:"metered"`
	// Problem: why nothing downloads now: "offline", "limit", "disk", "folder", "move", "unavailable" (the folder
	// is gone, as on a disk not plugged in), "newer" (a newer GoobMusic's downloads: left alone) or "".
	Problem string `json:"problem"`
	Moving  bool   `json:"moving"`
	// Scrobbles waiting to be sent.
	Scrobbles   int          `json:"scrobbles"`
	Active      []Active     `json:"active"`
	Collections []CollStatus `json:"collections"`
}

// Active is a song downloading now.
type Active struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	CoverArt string  `json:"coverArt"`
	Done     int64   `json:"done"`
	Total    int64   `json:"total"`
	Rate     float64 `json:"rate"` // bytes a second
}

// CollStatus is one downloaded collection.
type CollStatus struct {
	Kind     string    `json:"kind"`
	ID       string    `json:"id"`
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Artist   string    `json:"artist"`
	CoverArt string    `json:"coverArt"`
	Keep     bool      `json:"keep"`
	Paused   bool      `json:"paused"`
	Total    int       `json:"total"`  // songs in it
	Done     int       `json:"done"`   // downloaded
	Failed   int       `json:"failed"` // given up on
	Bytes    int64     `json:"bytes"`  // its downloaded songs' size
	Added    time.Time `json:"added"`
	Synced   time.Time `json:"synced"`
	// Pending: songs the server no longer lists, kept until the user says (ResolvePending); PendingWhole: the
	// collection itself is gone from the server.
	Pending      int  `json:"pending"`
	PendingWhole bool `json:"pendingWhole"`
}

// Status says what is kept and what is happening.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{Folder: m.set.Folder, Limit: m.set.Limit, Free: -1, Paused: m.paused, Metered: m.metered, Problem: m.problem,
		Moving: m.moving, Active: []Active{}, Collections: []CollStatus{}}
	if f, err := m.o.FreeSpace(m.set.Folder); err == nil && m.set.Folder != "" {
		st.Free = f
	}
	if m.ix == nil {
		return st
	}
	st.Used = m.usedLocked()
	st.Scrobbles = len(m.ix.Scrobbles)
	waiting := map[string]bool{}
	for id, s := range m.ix.Songs {
		switch {
		case s.File != "":
			st.Songs++
			if s.Stale {
				waiting[id] = true
			}
		case m.failed[id] != "":
			st.Failed++
		default:
			waiting[id] = true
		}
	}
	st.Waiting = len(waiting)
	for id, j := range m.active {
		s := m.ix.Songs[id]
		if s == nil {
			continue
		}
		a := Active{ID: id, Title: s.Meta.Title, Artist: s.Meta.Artist, CoverArt: s.Meta.CoverArt, Done: j.done, Total: j.total}
		if d := time.Since(j.started).Seconds(); d > 0.5 {
			a.Rate = float64(j.done) / d
		}
		st.Active = append(st.Active, a)
	}
	sort.Slice(st.Active, func(a, b int) bool { return st.Active[a].ID < st.Active[b].ID })
	for _, k := range m.ix.Order {
		c := m.ix.Collections[k]
		cs := CollStatus{Kind: c.Kind, ID: c.ID, Key: k, Name: c.Name, Artist: c.Artist, CoverArt: c.CoverArt, Keep: c.Keep,
			Paused: c.Paused, Total: len(c.SongIDs), Added: c.Added, Synced: c.Synced, Pending: len(c.Pending), PendingWhole: c.PendingWhole}
		seen := map[string]bool{} // a playlist can hold a song twice: one file
		for _, id := range c.SongIDs {
			s := m.ix.Songs[id]
			switch {
			case s != nil && s.File != "":
				cs.Done++
				if !seen[id] {
					cs.Bytes += s.Size
				}
				seen[id] = true
			case m.failed[id] != "":
				cs.Failed++
			}
		}
		st.Collections = append(st.Collections, cs)
	}
	return st
}

// SongStates maps every kept song to "done" (downloaded), "active" (downloading), "failed" or "waiting".
func (m *Manager) SongStates() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	if m.ix == nil {
		return out
	}
	for id, s := range m.ix.Songs {
		switch {
		case m.active[id] != nil && s.File == "":
			out[id] = "active"
		case s.File != "":
			out[id] = "done"
		case m.failed[id] != "":
			out[id] = "failed"
		default:
			out[id] = "waiting"
		}
	}
	return out
}

// Kept says how a collection is kept: nil when it isn't downloaded.
func (m *Manager) Kept(kind, id string) *CollStatus {
	key := kind + ":" + id
	for _, c := range m.Status().Collections {
		if c.Key == key {
			return &c
		}
	}
	return nil
}

// --- the downloaded library, for the views when the server can't be reached or "Downloaded" is chosen ---

func (m *Manager) doneSongsLocked() []subsonic.Song {
	var out []subsonic.Song
	if m.ix == nil {
		return out
	}
	for _, s := range m.ix.Songs {
		if s.File != "" {
			out = append(out, s.Meta)
		}
	}
	return out
}

func sortSongs(list []subsonic.Song) {
	sort.SliceStable(list, func(a, b int) bool {
		x, y := list[a], list[b]
		if k := strings.Compare(strings.ToLower(x.AlbumArtist+x.Artist), strings.ToLower(y.AlbumArtist+y.Artist)); k != 0 {
			return k < 0
		}
		if k := strings.Compare(strings.ToLower(x.Album), strings.ToLower(y.Album)); k != 0 {
			return k < 0
		}
		if x.Disc != y.Disc {
			return x.Disc < y.Disc
		}
		return x.Track < y.Track
	})
}

// Songs are every downloaded song, by artist, album and track.
func (m *Manager) Songs() []subsonic.Song {
	m.mu.Lock()
	out := m.doneSongsLocked()
	m.mu.Unlock()
	sortSongs(out)
	return out
}

// RandomSongs is a random pick of downloaded songs.
func (m *Manager) RandomSongs(n int) []subsonic.Song {
	m.mu.Lock()
	out := m.doneSongsLocked()
	m.mu.Unlock()
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out[:min(n, len(out))]
}

// Albums are the albums with downloaded songs (counting only those), newest download first for "newest".
func (m *Manager) Albums(kind string) []subsonic.Album {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil {
		return []subsonic.Album{}
	}
	byID := map[string]*subsonic.Album{}
	latest := map[string]time.Time{}
	for _, s := range m.ix.Songs {
		if s.File == "" || s.Meta.AlbumID == "" {
			continue
		}
		a := byID[s.Meta.AlbumID]
		if a == nil {
			artist := s.Meta.AlbumArtist
			if artist == "" {
				artist = s.Meta.Artist
			}
			a = &subsonic.Album{ID: s.Meta.AlbumID, Name: s.Meta.Album, Artist: artist, ArtistID: s.Meta.ArtistID,
				CoverArt: s.Meta.CoverArt, Year: s.Meta.Year, Genre: s.Meta.Genre}
			if c := m.ix.Collections[KindAlbum+":"+s.Meta.AlbumID]; c != nil {
				a.Name, a.Artist, a.ArtistID, a.CoverArt, a.Year = c.Name, c.Artist, c.ArtistID, c.CoverArt, c.Year
			}
			byID[a.ID] = a
		}
		a.SongCount++
		a.Duration += s.Meta.Duration
		if s.Done.After(latest[a.ID]) {
			latest[a.ID] = s.Done
		}
	}
	out := make([]subsonic.Album, 0, len(byID))
	for _, a := range byID {
		out = append(out, *a)
	}
	switch kind {
	case "newest", "recent":
		sort.Slice(out, func(a, b int) bool { return latest[out[a].ID].After(latest[out[b].ID]) })
	case "alphabeticalByArtist":
		sort.Slice(out, func(a, b int) bool {
			return strings.ToLower(out[a].Artist+"\x00"+out[a].Name) < strings.ToLower(out[b].Artist+"\x00"+out[b].Name)
		})
	case "random":
		rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	default:
		sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
	}
	return out
}

// Album is a downloaded album: its details and its downloaded songs; ok false when none are downloaded.
func (m *Manager) Album(id string) (subsonic.Album, []subsonic.Song, bool) {
	var al subsonic.Album
	for _, a := range m.Albums("") {
		if a.ID == id {
			al = a
		}
	}
	if al.ID == "" {
		return al, nil, false
	}
	m.mu.Lock()
	var songs []subsonic.Song
	for _, s := range m.doneSongsLocked() {
		if s.AlbumID == id {
			songs = append(songs, s)
		}
	}
	m.mu.Unlock()
	sortSongs(songs)
	return al, songs, true
}

// Artists are the artists of downloaded songs.
func (m *Manager) Artists() []subsonic.Artist {
	albums := m.Albums("")
	byID := map[string]*subsonic.Artist{}
	var order []string
	for _, a := range albums {
		if a.ArtistID == "" {
			continue
		}
		ar := byID[a.ArtistID]
		if ar == nil {
			ar = &subsonic.Artist{ID: a.ArtistID, Name: a.Artist}
			byID[a.ArtistID] = ar
			order = append(order, a.ArtistID)
		}
		ar.AlbumCount++
	}
	out := make([]subsonic.Artist, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
	return out
}

// Artist is a downloaded artist with their albums that have downloaded songs.
func (m *Manager) Artist(id string) (subsonic.Artist, []subsonic.Album, bool) {
	var ar subsonic.Artist
	var albums []subsonic.Album
	for _, a := range m.Albums("") {
		if a.ArtistID == id {
			ar = subsonic.Artist{ID: id, Name: a.Artist}
			albums = append(albums, a)
		}
	}
	ar.AlbumCount = len(albums)
	return ar, albums, len(albums) > 0
}

// Playlists are the downloaded playlists.
func (m *Manager) Playlists() []subsonic.Playlist {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []subsonic.Playlist{}
	if m.ix == nil {
		return out
	}
	for _, k := range m.ix.Order {
		c := m.ix.Collections[k]
		if c.Kind != KindPlaylist {
			continue
		}
		p := subsonic.Playlist{ID: c.ID, Name: c.Name, Owner: c.Owner, CoverArt: c.CoverArt}
		for _, id := range c.SongIDs {
			if s := m.ix.Songs[id]; s != nil && s.File != "" {
				p.SongCount++
				p.Duration += s.Meta.Duration
			}
		}
		out = append(out, p)
	}
	return out
}

// Playlist is a downloaded playlist with its downloaded songs, in its order.
func (m *Manager) Playlist(id string) (subsonic.Playlist, []subsonic.Song, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ix == nil {
		return subsonic.Playlist{}, nil, false
	}
	c := m.ix.Collections[KindPlaylist+":"+id]
	if c == nil {
		return subsonic.Playlist{}, nil, false
	}
	p := subsonic.Playlist{ID: c.ID, Name: c.Name, Owner: c.Owner, CoverArt: c.CoverArt}
	var songs []subsonic.Song
	for _, sid := range c.SongIDs {
		if s := m.ix.Songs[sid]; s != nil && s.File != "" {
			songs = append(songs, s.Meta)
			p.SongCount++
			p.Duration += s.Meta.Duration
		}
	}
	return p, songs, true
}

// Liked are the downloaded songs that are liked (in the liked songs' order when they were downloaded as a whole),
// with the albums downloaded whole that are liked.
func (m *Manager) Liked() subsonic.Starred {
	m.mu.Lock()
	out := subsonic.Starred{Songs: []subsonic.Song{}, Albums: []subsonic.Album{}, Artists: []subsonic.Artist{}}
	if m.ix == nil {
		m.mu.Unlock()
		return out
	}
	seen := map[string]bool{}
	if c := m.ix.Collections[KindLiked+":"]; c != nil {
		for _, id := range c.SongIDs {
			if s := m.ix.Songs[id]; s != nil && s.File != "" {
				out.Songs = append(out.Songs, s.Meta)
				seen[id] = true
			}
		}
	}
	var rest []subsonic.Song
	for id, s := range m.ix.Songs {
		if s.File != "" && s.Meta.Starred && !seen[id] {
			rest = append(rest, s.Meta)
		}
	}
	m.mu.Unlock()
	sortSongs(rest)
	out.Songs = append(out.Songs, rest...)
	return out
}

// Search finds downloaded songs, albums and artists whose names hold every word of the query.
func (m *Manager) Search(query string) subsonic.SearchResult {
	words := strings.Fields(strings.ToLower(query))
	match := func(s string) bool {
		s = strings.ToLower(s)
		for _, w := range words {
			if !strings.Contains(s, w) {
				return false
			}
		}
		return len(words) > 0
	}
	out := subsonic.SearchResult{Songs: []subsonic.Song{}, Albums: []subsonic.Album{}, Artists: []subsonic.Artist{}}
	for _, s := range m.Songs() {
		if match(s.Title + " " + s.Artist + " " + s.Album) {
			out.Songs = append(out.Songs, s)
		}
	}
	for _, a := range m.Albums("") {
		if match(a.Name + " " + a.Artist) {
			out.Albums = append(out.Albums, a)
		}
	}
	for _, a := range m.Artists() {
		if match(a.Name) {
			out.Artists = append(out.Artists, a)
		}
	}
	out.Songs = out.Songs[:min(len(out.Songs), 200)]
	return out
}

// Has says whether a song is downloaded.
func (m *Manager) Has(id string) bool { return m.File(id) != "" }
