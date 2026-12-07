package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// Quick changes from several callers must leave the file holding the same value as memory: the last one stored.
func TestSetKeepsFileInStepWithMemory(t *testing.T) {
	for round := 0; round < 20; round++ {
		s := &Settings{path: filepath.Join(t.TempDir(), "settings.json"), values: map[string]any{}}
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				if err := s.set("n", float64(i), "test"); err != nil {
					t.Error(err)
				}
			}(i)
		}
		wg.Wait()
		data, err := os.ReadFile(s.path)
		if err != nil {
			t.Fatal(err)
		}
		var onDisk map[string]any
		if err := json.Unmarshal(data, &onDisk); err != nil {
			t.Fatal(err)
		}
		if onDisk["n"] != s.All()["n"] {
			t.Fatalf("round %d: file has %v, memory has %v", round, onDisk["n"], s.All()["n"])
		}
		info, _ := os.Stat(s.path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", info.Mode().Perm())
		}
	}
}

// The page may store only the settings it has switches for, each with a value of the right kind and range.
func TestPageSetRefusesUnknownKeysAndWrongValues(t *testing.T) {
	s := &Settings{path: filepath.Join(t.TempDir(), "settings.json"), values: map[string]any{}}
	refused := []struct {
		key   string
		value any
	}{
		{"downloadFolder", "/tmp/elsewhere"}, // only through the folder chooser
		{"downloadPaused", true},             // only through PauseDownloads
		{"windowWidth", 800.0},               // only Go
		{"backend", "x"},
		{"__proto__", true},
		{"tray", "yes"},
		{"tray", 1.0},
		{"volume", 2.0},
		{"volume", -0.1},
		{"volume", "0.5"},
		{"downloadFormat", "flac; rm -rf"},
		{"downloadBitrate", 100000.0},
		{"downloadLimit", -1.0},
		{"panel", "settings"},
		{"artworkColors", true},
		{"lastRoute", "home"},
		{"lastRoute", map[string]any{"view": "album", "id": 3.0}},
		{"home", map[string]any{"id": "picks", "on": true}},
		{"home", []any{map[string]any{"id": "picks", "on": "yes"}}},
		{"scrobbleLastfm", "yes"},
		{"listenBrainzToken", "a-token"}, // secrets go only through Scrobbling's Connect… (scrobbling.go)
		{"lastfmSecret", "a-secret"},
		{"lastfmSession", "a-session"},
	}
	for _, c := range refused {
		if err := s.Set(c.key, c.value, "test"); err == nil {
			t.Errorf("Set(%q, %#v) was accepted", c.key, c.value)
		}
	}
	if len(s.All()) != 0 {
		t.Fatalf("refused values were stored: %v", s.All())
	}
	accepted := []struct {
		key   string
		value any
	}{
		{"tray", false},
		{"scrobbleListenBrainz", true},
		{"scrobbleLastfm", false},
		{"volume", 0.0},
		{"volume", 1.0},
		{"downloadFormat", "opus"},
		{"downloadBitrate", 320.0},
		{"downloadLimit", 50.0},
		{"panel", ""},
		{"panel", "lyrics"},
		{"artworkColors", "app"},
		{"lastRoute", nil},
		{"lastRoute", map[string]any{"view": "album", "id": "al-1", "title": "A"}},
		{"home", []any{map[string]any{"id": "picks", "on": true}, map[string]any{"id": "recent", "on": false}}},
	}
	for _, c := range accepted {
		if err := s.Set(c.key, c.value, "test"); err != nil {
			t.Errorf("Set(%q, %#v): %v", c.key, c.value, err)
		}
	}
}

// Every setting the page has a default for can be stored by the page, apart from the ones Go keeps to itself.
func TestPageSettingsCoverTheFrontendDefaults(t *testing.T) {
	data, err := os.ReadFile("frontend/src/lib/settings.svelte.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	start := strings.Index(src, "export const defaults = {")
	end := strings.Index(src[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("defaults not found")
	}
	goOnly := map[string]bool{"downloadFolder": true, "downloadPaused": true}
	found := 0
	for _, m := range regexp.MustCompile(`(?m)^  (\w+):`).FindAllStringSubmatch(src[start:start+end], -1) {
		found++
		key := m[1]
		if _, ok := pageSettings[key]; ok == goOnly[key] {
			t.Errorf("%s: page may set it = %v", key, ok)
		}
	}
	if found < 20 {
		t.Fatalf("only %d defaults found", found)
	}
}
