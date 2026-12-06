// Package offline keeps songs on this computer: albums, playlists, the liked songs or single songs downloaded
// from the server, with their covers and lyrics, so they play and show without the server. It holds the index of
// what is kept (index.json), the files, and the downloads that fetch them.
//
// The folder (chosen by the user) holds one subfolder per server and user:
//
//	<folder>/<account>/index.json         what is kept (written atomically)
//	<folder>/<account>/songs/<xx>/<id>.<ext>  the audio; <id>.<ext>.part while it downloads (resumed from there)
//	<folder>/<account>/covers/<id>         covers (600 px), by cover id
//	<folder>/<account>/lyrics/<id>.json     lyrics, by song id
//
// A collection is something the user downloaded: an album, a playlist, the liked songs or one song. A song is kept
// while at least one collection holds it; when none does, its file, lyrics and (unused) cover go.
package offline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"goobmusic/internal/subsonic"
)

const indexVersion = 1

// Kinds of collection.
const (
	KindAlbum    = "album"
	KindPlaylist = "playlist"
	KindLiked    = "liked"
	KindSong     = "song"
)

// Collection is something the user downloaded.
type Collection struct {
	Kind string `json:"kind"`
	ID   string `json:"id"` // empty for liked
	// What the window shows for it offline.
	Name     string   `json:"name"`
	Artist   string   `json:"artist,omitempty"`
	ArtistID string   `json:"artistId,omitempty"`
	Owner    string   `json:"owner,omitempty"`
	CoverArt string   `json:"coverArt,omitempty"`
	Year     int      `json:"year,omitempty"`
	SongIDs  []string `json:"songIds"`
	// Keep: songs added on the server are fetched too and removed ones dropped (each sync).
	Keep   bool      `json:"keep"`
	Paused bool      `json:"paused,omitempty"`
	Added  time.Time `json:"added"`
	Synced time.Time `json:"synced"`
}

// Key names a collection: "album:<id>", "playlist:<id>", "liked:", "song:<id>".
func (c *Collection) Key() string { return c.Kind + ":" + c.ID }

// Song is a song kept (or being fetched).
type Song struct {
	Meta subsonic.Song `json:"meta"`
	// File is the audio's path under the account folder once it is complete; empty while it isn't.
	File   string    `json:"file,omitempty"`
	Size   int64     `json:"size,omitempty"`
	SHA256 string    `json:"sha256,omitempty"`
	Format string    `json:"format,omitempty"` // "" the original; else "<format>@<kbps>"
	Done   time.Time `json:"done,omitempty"`
	// Stale: the server's file changed since this copy was made; the copy plays until the new one is complete.
	Stale bool `json:"stale,omitempty"`
	// Lyrics: the server was asked; LyricsFile is set when it had some.
	Lyrics     bool   `json:"lyrics,omitempty"`
	LyricsFile string `json:"lyricsFile,omitempty"`
	// ETag/LastMod of the answer a .part file came from (to resume only the same file).
	PartFormat string `json:"partFormat,omitempty"`
	PartTag    string `json:"partTag,omitempty"`
}

// Scrobble is a play made while the server couldn't be reached, sent when it can.
type Scrobble struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

type index struct {
	Version     int                    `json:"version"`
	Server      string                 `json:"server"`
	User        string                 `json:"user"`
	Songs       map[string]*Song       `json:"songs"`
	Collections map[string]*Collection `json:"collections"`
	Order       []string               `json:"order"` // collection keys, oldest first
	Scrobbles   []Scrobble             `json:"scrobbles,omitempty"`
}

func newIndex(server, user string) *index {
	return &index{Version: indexVersion, Server: server, User: user, Songs: map[string]*Song{}, Collections: map[string]*Collection{}}
}

// accountDir is the account's folder name: a hash, so neither the server's address nor the user's name is in a
// path.
func accountDir(server, user string) string {
	h := sha256.Sum256([]byte(strings.ToLower(server) + "\n" + strings.ToLower(user)))
	return hex.EncodeToString(h[:8])
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// fileID is a server id as a file name: as it is when it is plain, else a hash of it.
func fileID(id string) string {
	if safeID.MatchString(id) {
		return id
	}
	h := sha256.Sum256([]byte(id))
	return "h" + hex.EncodeToString(h[:12])
}

func songPath(id, ext string) string {
	f := fileID(id)
	sub := f
	if len(sub) > 2 {
		sub = sub[len(sub)-2:]
	}
	return filepath.Join("songs", sub, f+"."+ext)
}

func coverPath(id string) string  { return filepath.Join("covers", fileID(id)) }
func lyricsPath(id string) string { return filepath.Join("lyrics", fileID(id)+".json") }

func readIndex(path, server, user string) *index {
	data, err := os.ReadFile(path)
	if err != nil {
		return newIndex(server, user)
	}
	var ix index
	if json.Unmarshal(data, &ix) != nil || ix.Version != indexVersion {
		return newIndex(server, user)
	}
	if ix.Songs == nil {
		ix.Songs = map[string]*Song{}
	}
	if ix.Collections == nil {
		ix.Collections = map[string]*Collection{}
	}
	ix.Order = slices.DeleteFunc(ix.Order, func(k string) bool { return ix.Collections[k] == nil })
	for k := range ix.Collections {
		if !slices.Contains(ix.Order, k) {
			ix.Order = append(ix.Order, k)
		}
	}
	return &ix
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".index-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
