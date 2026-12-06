// Package offline keeps songs on this computer: albums, playlists, the liked songs or single songs downloaded
// from the server, with their covers and lyrics, so they play and show without the server. It holds the index of
// what is kept (index.json), the files, and the downloads that fetch them.
//
// The folder (chosen by the user) holds one subfolder per server and user:
//
//	<folder>/<account>/.goobmusic         the marker: this folder is GoobMusic's (see ownAccountDir)
//	<folder>/<account>/index.json         what is kept (written atomically)
//	<folder>/<account>/songs/<xx>/<id>.<ext>  the audio; <id>.<ext>.part while it downloads (resumed from there)
//	<folder>/<account>/covers/<id>         covers (600 px), by cover id
//	<folder>/<account>/lyrics/<id>.json     lyrics, by song id
//
// GoobMusic never deletes, moves or overwrites a file it can't prove it made: it works only inside an account
// folder it can prove is its own (ownAccountDir), never follows a symbolic link out of one, and deletes only the
// paths its index lists or the files inside its own songs/, covers/ and lyrics/ folders.
//
// A collection is something the user downloaded: an album, a playlist, the liked songs or one song. A song is kept
// while at least one collection holds it; when none does, its file, lyrics and (unused) cover go.
package offline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	// GoneSeen counts the checks in a row at which the server said this collection is gone (or answered it empty),
	// since GoneSince. Nothing is removed on such answers until they repeat (goneChecks, over goneAfter).
	GoneSeen  int       `json:"goneSeen,omitempty"`
	GoneSince time.Time `json:"goneSince,omitempty"`
	// Pending: songs the server no longer lists that are kept until the user says (Remove or Keep), because they
	// are a large share of the collection; PendingWhole: the collection itself is gone from the server.
	Pending      []string `json:"pending,omitempty"`
	PendingWhole bool     `json:"pendingWhole,omitempty"`
	// Retain: songs the user chose to keep although the server no longer lists them here.
	Retain []string `json:"retain,omitempty"`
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

// How an index file was found.
const (
	indexOK         = iota
	indexMissing    // no file
	indexUnreadable // there, but not an index this version can read as one (cut, garbled, unreadable)
	indexNewer      // written by a newer GoobMusic
)

// loadIndexHead reads an index file and says how it was found.
func loadIndexHead(path string) (*index, int) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, indexMissing
	}
	if err != nil {
		return nil, indexUnreadable
	}
	var ix index
	if json.Unmarshal(data, &ix) != nil {
		var head struct{ Version int }
		if json.Unmarshal(data, &head) == nil && head.Version > indexVersion {
			return nil, indexNewer
		}
		return nil, indexUnreadable
	}
	switch {
	case ix.Version > indexVersion:
		return nil, indexNewer
	case ix.Version != indexVersion:
		return nil, indexUnreadable
	}
	return &ix, indexOK
}

// loadIndex reads an index (a new one when it isn't indexOK).
func loadIndex(path string) (*index, int) {
	ix, st := loadIndexHead(path)
	if st != indexOK {
		return newIndex("", ""), st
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
	return ix, st
}

// recoverIndex finds the downloaded songs again from their files when no index can be read: each becomes a
// download of its own (the server fills in its details at the next sync). Files named by a hash (ids that
// aren't plain) can't be traced back to a song and stay where they are.
func recoverIndex(dir string) *index {
	ix := newIndex("", "")
	filepath.WalkDir(filepath.Join(dir, "songs"), func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.HasSuffix(p, ".part") {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		ext := strings.TrimPrefix(filepath.Ext(p), ".")
		id := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if !safeID.MatchString(id) || songPath(id, ext) != rel {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		ix.Songs[id] = &Song{Meta: subsonic.Song{ID: id, Suffix: ext, Size: fi.Size()}, File: rel, Size: fi.Size(), Done: fi.ModTime()}
		c := &Collection{Kind: KindSong, ID: id, SongIDs: []string{id}, Added: fi.ModTime()}
		ix.Collections[c.Key()] = c
		ix.Order = append(ix.Order, c.Key())
		return nil
	})
	return ix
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

// markerName is the file GoobMusic writes into every account folder it makes: what it moves or cleans must hold it.
const markerName = ".goobmusic"

const markerText = "This folder holds GoobMusic's downloads for one account. GoobMusic moves and cleans only folders holding this file.\n"

var accountDirRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// ownAccountDir says whether path is an account folder GoobMusic made: a real folder (not a link) named by 16
// lowercase hex characters, holding the marker, or (folders from before the marker) an index of the account its
// name is the hash of.
func ownAccountDir(path string) bool {
	if !accountDirRe.MatchString(filepath.Base(path)) {
		return false
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() {
		return false
	}
	if mi, err := os.Lstat(filepath.Join(path, markerName)); err == nil && mi.Mode().IsRegular() {
		return true
	}
	return indexNamesDir(path)
}

// indexNamesDir: the folder's index.json is of the account whose hash is the folder's name.
func indexNamesDir(path string) bool {
	ii, err := os.Lstat(filepath.Join(path, "index.json"))
	if err != nil || !ii.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(filepath.Join(path, "index.json"))
	if err != nil {
		return false
	}
	var head struct{ Server, User string }
	return json.Unmarshal(data, &head) == nil && head.Server != "" && accountDir(head.Server, head.User) == filepath.Base(path)
}

// ownNames are what an account folder may hold besides the marker.
var ownNames = map[string]bool{"index.json": true, "index.json.bak": true, "songs": true, "covers": true, "lyrics": true,
	".DS_Store": true, markerName: true}

// claimAccountDir makes sure dir (named for server and user) is GoobMusic's and holds the marker: made when it
// doesn't exist, or marked when it holds only what GoobMusic puts there. It refuses a folder holding anything else.
func claimAccountDir(dir string) error {
	fi, err := os.Lstat(dir)
	switch {
	case os.IsNotExist(err):
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
	case err != nil:
		return err
	case !fi.IsDir():
		return errNotOurs
	}
	if mi, err := os.Lstat(filepath.Join(dir, markerName)); err == nil && mi.Mode().IsRegular() {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !ownNames[e.Name()] && !strings.HasPrefix(e.Name(), ".index-") {
			return errNotOurs
		}
	}
	return os.WriteFile(filepath.Join(dir, markerName), []byte(markerText), 0o600)
}

// ignorable are files the system puts into any folder.
var ignorable = map[string]bool{".DS_Store": true, ".localized": true, "Thumbs.db": true, "desktop.ini": true}

// DownloadsSubfolder is the folder GoobMusic makes for itself inside a chosen folder that holds other files.
const DownloadsSubfolder = "GoobMusic Downloads"

// PrepareFolder is the folder to use when the user chooses path for the downloads: path itself when it is empty,
// missing or holds only GoobMusic's account folders; else a folder of GoobMusic's own inside it, so nothing of the
// user's ever sits among the downloads. It fails when that subfolder too holds other files.
func PrepareFolder(path string) (string, error) {
	path = filepath.Clean(path)
	if onlyOurs(path) {
		return path, nil
	}
	sub := filepath.Join(path, DownloadsSubfolder)
	if onlyOurs(sub) {
		return sub, nil
	}
	return "", errors.New("That folder already holds other files. Choose an empty folder, and GoobMusic will keep its downloads there.")
}

// onlyOurs: path is missing, empty, or holds only GoobMusic's account folders (and the system's own files).
func onlyOurs(path string) bool {
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	for _, e := range entries {
		if ignorable[e.Name()] || ownAccountDir(filepath.Join(path, e.Name())) {
			continue
		}
		return false
	}
	return true
}

// ownFile is rel (from the account folder) when it is a file path GoobMusic makes: local, inside songs/, covers/
// or lyrics/. Paths read from an index are checked with it before anything is deleted.
func ownFile(rel string) bool {
	if rel == "" || !filepath.IsLocal(rel) {
		return false
	}
	top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	return top == "songs" || top == "covers" || top == "lyrics"
}

// removeOwn deletes a file inside the account folder dir when rel is one of GoobMusic's paths and no folder on
// the way is a link (a link itself is never followed: only a regular file is removed).
func removeOwn(dir, rel string) {
	if !ownFile(rel) {
		return
	}
	p := dir
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		if err != nil {
			return
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return
		}
		if i == len(parts)-1 && !fi.Mode().IsRegular() {
			return
		}
	}
	os.Remove(p)
}
