package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Settings keeps the app's settings as one JSON object in the user's config folder
// (~/Library/Application Support/<name>/ on macOS, %AppData%\<name>\ on Windows, ~/.config/<name>/ on Linux),
// owner-only. The UI reads them all at start and writes one key at a time; every window is told about changes.
type Settings struct {
	app *application.App
	// OnChange is told about every change after it is stored (the music core follows its own settings this way).
	OnChange func(key string, value any)
	path     string
	mu       sync.Mutex // guards values
	write    sync.Mutex // one Set at a time, from storing the value to telling the windows
	values   map[string]any
}

func NewSettings(folder string) (*Settings, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	s := &Settings{path: filepath.Join(dir, folder, "settings.json"), values: map[string]any{}}
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &s.values); err != nil {
			s.values = map[string]any{} // a damaged file starts over rather than stopping the app
		}
	}
	return s, nil
}

// All returns every stored setting. Keys the UI hasn't stored yet are absent; the UI holds the defaults.
func (s *Settings) All() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]any, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out
}

// Bool reads a stored boolean, or def if it isn't stored.
func (s *Settings) Bool(key string, def bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.values[key].(bool); ok {
		return v
	}
	return def
}

// Float reads a stored number, or def if it isn't stored.
func (s *Settings) Float(key string, def float64) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.values[key].(float64); ok {
		return v
	}
	return def
}

// String reads a stored string, or def if it isn't stored.
func (s *Settings) String(key, def string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.values[key].(string); ok {
		return v
	}
	return def
}

// pageSettings are the settings the page may store, each with a check of its value; they match the defaults in
// frontend/src/lib/settings.svelte.js. Values arrive as JSON (numbers are float64). Anything else is refused: the
// download folder changes only through ChooseDownloadFolder (which prepares the folder), and the window size and
// "downloads paused" only through Go.
var pageSettings = map[string]func(any) bool{
	"tray": isBool, "dock": isBool, "gapless": isBool, "scrobble": isBool, "shareLevels": isBool, "shareNowPlaying": isBool,
	"phoneButtons": isBool, "mpris": isBool, "rememberQueue": isBool, "sharedPlaylists": isBool, "lyrics": isBool,
	"lyricsFollow": isBool, "lyricsWords": isBool, "downloads": isBool, "downloadKeep": isBool, "downloadUnmetered": isBool,
	"scrobbleListenBrainz": isBool, "scrobbleLastfm": isBool,
	"volume":          numberIn(0, 1),
	"downloadLimit":   numberIn(0, 1<<20), // GB; 0 no limit
	"downloadBitrate": numberIn(32, 512),  // kbps
	"downloadFormat":  oneOf("original", "mp3", "opus", "aac"),
	"panel":           oneOf("", "queue", "lyrics"),
	"artworkColors":   oneOf("headers", "app", "off"),
	"lastRoute":       isRoute,
	"home":            isHome,
}

func isBool(v any) bool { _, ok := v.(bool); return ok }

func numberIn(lo, hi float64) func(any) bool {
	return func(v any) bool {
		f, ok := v.(float64)
		return ok && !math.IsNaN(f) && f >= lo && f <= hi
	}
}

func oneOf(allowed ...string) func(any) bool {
	return func(v any) bool {
		s, ok := v.(string)
		if !ok {
			return false
		}
		for _, a := range allowed {
			if s == a {
				return true
			}
		}
		return false
	}
}

// isRoute checks a remembered page (frontend/src/lib/nav.svelte.js): null, or a small object of short strings.
func isRoute(v any) bool {
	if v == nil {
		return true
	}
	m, ok := v.(map[string]any)
	if !ok || len(m) > 8 {
		return false
	}
	if view, ok := m["view"].(string); !ok || view == "" {
		return false
	}
	for k, x := range m {
		s, ok := x.(string)
		if !ok || len(k) > 32 || len(s) > 1024 {
			return false
		}
	}
	return true
}

// isHome checks Home's sections: a short list of {id: string, on: bool}.
func isHome(v any) bool {
	list, ok := v.([]any)
	if !ok || len(list) > 32 {
		return false
	}
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok || len(m) != 2 {
			return false
		}
		id, ok := m["id"].(string)
		if !ok || id == "" || len(id) > 32 {
			return false
		}
		if _, ok := m["on"].(bool); !ok {
			return false
		}
	}
	return true
}

// Set is the page's way to store a setting: only the keys in pageSettings, with a value that passes their check.
func (s *Settings) Set(key string, value any, from string) error {
	check, ok := pageSettings[key]
	if !ok {
		return fmt.Errorf("%q is not a setting the window can change", key)
	}
	if !check(value) {
		return fmt.Errorf("the value for %q is not allowed", key)
	}
	return s.set(key, value, from)
}

// set stores one setting (any key: Go's own callers) and tells every window, so the panel and the main window stay in step. `from` names the
// window that made the change (any string it picks); the broadcast carries it, so that window can skip its own echo
// (it already shows the value, and an echo arriving after a newer change would undo that change on screen).
// Calls run one at a time, so the file and the broadcasts follow the order the changes were made in. (The
// frontend also sends them one after another: Wails runs each binding call on its own goroutine.)
func (s *Settings) set(key string, value any, from string) error {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.Lock()
	s.values[key] = value
	data, err := json.MarshalIndent(s.values, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := writeFileAtomic(s.path, data); err != nil {
		return err
	}
	if s.app != nil {
		s.app.Event.Emit("settings:changed", map[string]any{"key": key, "value": value, "from": from})
	}
	if s.OnChange != nil {
		s.OnChange(key, value)
	}
	return nil
}

// LaunchAtLogin reports whether the app starts when the user logs in.
func (s *Settings) LaunchAtLogin() (bool, error) {
	st, err := s.app.Autostart.Status()
	if err != nil {
		return false, err
	}
	return st.Enabled, nil
}

// SetLaunchAtLogin turns starting at login on or off. The app then starts in the tray (--hidden).
func (s *Settings) SetLaunchAtLogin(on bool) error {
	if on {
		return s.app.Autostart.EnableWithOptions(application.AutostartOptions{Arguments: []string{"--hidden"}})
	}
	return s.app.Autostart.Disable()
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
