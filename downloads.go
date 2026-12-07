package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"goobmusic/internal/core"
	"goobmusic/internal/offline"
	"goobmusic/internal/subsonic"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Downloads: the settings that shape them, and what the window calls. Changes are announced with
// "music:changed": "offline" when the downloaded songs changed, "downloads" when progress moved, "connection"
// when the server's reach changed.

// defaultDownloadFolder is where downloads go until the user picks a folder: a hidden folder in the user's home
// (~/.goobmusic), so the files don't show up in the Music folder or in other players' libraries.
func defaultDownloadFolder(appFolder string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "."+strings.ToLower(appFolder))
}

// downloadSettings reads the settings for the downloads.
func downloadSettings(s *Settings, appFolder string) offline.Settings {
	folder := s.String("downloadFolder", "")
	if folder == "" {
		folder = defaultDownloadFolder(appFolder)
	}
	o := offline.Settings{Folder: folder}
	if f := s.String("downloadFormat", "original"); f != "original" && f != "" {
		o.Format = f
		o.Bitrate = int(s.Float("downloadBitrate", 192))
	}
	if gb := s.Float("downloadLimit", 0); gb > 0 {
		o.Limit = int64(gb * (1 << 30))
	}
	return o
}

func (m *Music) offline() (*offline.Manager, error) {
	if m.off == nil || !m.downloadsOn() {
		return nil, errors.New("Downloads are off. Turn them on in Settings > Downloads.")
	}
	return m.off, nil
}

// Download keeps an album, a playlist, the liked songs (kind "liked", id "") or one song (kind "song") on this
// computer. New collections follow the server's changes when the setting "downloadKeep" is on (it is at first).
func (m *Music) Download(kind, id string) error {
	o, err := m.offline()
	if err != nil {
		return err
	}
	if !m.c.Online() && !m.c.CheckServer() {
		return errOfflineChange
	}
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err = o.Add(c, kind, id, m.settings.Bool("downloadKeep", true))
	m.c.NetResult(err)
	return err
}

// DownloadSongs keeps several songs (each its own collection, as from a song's menu).
func (m *Music) DownloadSongs(ids []string) error {
	for _, id := range ids {
		if err := m.Download(offline.KindSong, id); err != nil {
			return err
		}
	}
	return nil
}

// RemoveDownload stops keeping a collection (songs nothing else keeps are deleted).
func (m *Music) RemoveDownload(kind, id string) {
	if o, err := m.offline(); err == nil {
		o.Remove(kind, id)
	}
}

// RemoveSongDownloads removes the songs' own downloads (each downloaded on its own, from a song's menu). A song
// that a downloaded album, playlist or Liked also holds stays downloaded until that is removed: it returns how many
// stayed for that reason, so the window can say so.
func (m *Music) RemoveSongDownloads(ids []string) int {
	o, err := m.offline()
	if err != nil {
		return 0
	}
	for _, id := range ids {
		o.Remove(offline.KindSong, id)
	}
	states := o.SongStates()
	stayed := 0
	for _, id := range ids {
		if states[id] != "" {
			stayed++
		}
	}
	return stayed
}

// SetKeepDownloaded turns "keep downloaded" (follow the server's changes) on or off for a collection.
func (m *Music) SetKeepDownloaded(kind, id string, on bool) {
	if o, err := m.offline(); err == nil {
		o.SetKeep(kind, id, on)
	}
}

// PauseDownloads pauses or resumes one collection's downloads (key "<kind>:<id>"), or all of them (key "").
func (m *Music) PauseDownloads(key string, on bool) {
	if o, err := m.offline(); err == nil {
		o.Pause(key, on)
		if key == "" {
			m.settings.set("downloadPaused", on, "go")
		}
	}
}

// RetryDownloads tries failed songs again (one collection's, or all with key "").
func (m *Music) RetryDownloads(key string) {
	if o, err := m.offline(); err == nil {
		o.Retry(key)
	}
}

// ResolveDownloadRemoval answers "these songs are no longer on the server": remove deletes them from the
// collection (key "<kind>:<id>"), else they are kept.
func (m *Music) ResolveDownloadRemoval(key string, remove bool) {
	if o, err := m.offline(); err == nil {
		o.ResolvePending(key, remove)
	}
}

// RemoveAllDownloads deletes every download of the signed-in account.
func (m *Music) RemoveAllDownloads() {
	if o, err := m.offline(); err == nil {
		o.RemoveAll()
	}
}

// CheckDownloads reads every downloaded file again and fetches those that changed on disk. It returns how many.
func (m *Music) CheckDownloads() int {
	o, err := m.offline()
	if err != nil {
		return 0
	}
	c, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	return o.Verify(c)
}

// StopCheckingDownloads stops a CheckDownloads that is running (what it found so far stands).
func (m *Music) StopCheckingDownloads() {
	if m.off != nil {
		m.off.CancelVerify()
	}
}

// DownloadStatus says what is kept and what is happening (empty while downloads are off).
func (m *Music) DownloadStatus() offline.Status {
	if o, err := m.offline(); err == nil {
		return o.Status()
	}
	return offline.Status{Active: []offline.Active{}, Collections: []offline.CollStatus{}, Free: -1}
}

// DownloadStates maps every kept song id to "done", "active", "waiting" or "failed".
func (m *Music) DownloadStates() map[string]string {
	if o, err := m.offline(); err == nil {
		return o.SongStates()
	}
	return map[string]string{}
}

// Downloaded is how a collection is kept, or nil.
func (m *Music) Downloaded(kind, id string) *offline.CollStatus {
	if o, err := m.offline(); err == nil {
		return o.Kept(kind, id)
	}
	return nil
}

// --- the downloaded library (the views' "Downloaded" filter) ---

func (m *Music) DownloadedAlbums(kind string) []subsonic.Album {
	if o, err := m.offline(); err == nil {
		return o.Albums(kind)
	}
	return []subsonic.Album{}
}

func (m *Music) DownloadedArtists() []subsonic.Artist {
	if o, err := m.offline(); err == nil {
		return o.Artists()
	}
	return []subsonic.Artist{}
}

func (m *Music) DownloadedSongs() []subsonic.Song {
	if o, err := m.offline(); err == nil {
		return o.Songs()
	}
	return []subsonic.Song{}
}

func (m *Music) DownloadedPlaylists(shared bool) []subsonic.Playlist {
	if o, err := m.offline(); err == nil {
		return subsonic.OwnPlaylists(o.Playlists(), m.c.Account().User, shared)
	}
	return []subsonic.Playlist{}
}

func (m *Music) DownloadedLiked() subsonic.Starred {
	if o, err := m.offline(); err == nil {
		return o.Liked()
	}
	return subsonic.Starred{Songs: []subsonic.Song{}, Albums: []subsonic.Album{}, Artists: []subsonic.Artist{}}
}

// --- the server's reach ---

func (m *Music) Connection() core.Connection { return m.c.Connection() }

// CheckServer asks the server now; true when it answers.
func (m *Music) CheckServer() bool { return m.c.CheckServer() }

// ChooseDownloadFolder asks for a folder and moves the downloads there. It returns the folder ("" when the
// dialog was cancelled).
func (m *Music) ChooseDownloadFolder() (string, error) {
	cur := downloadSettings(m.settings, m.appFolder)
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("Choose where downloads are kept").
		CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).
		SetDirectory(cur.Folder).PromptForSingleSelection()
	if err != nil || strings.TrimSpace(path) == "" {
		return "", nil
	}
	// a folder holding other files gets a folder of GoobMusic's own inside it: the downloads never sit among them
	use, err := offline.PrepareFolder(path)
	if err != nil {
		return "", err
	}
	return use, m.settings.set("downloadFolder", use, "go")
}
