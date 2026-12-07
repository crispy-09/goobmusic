//go:build darwin

package main

import (
	"testing"

	"goobmusic/internal/core"
	"goobmusic/internal/subsonic"
)

func TestNowPlayingMapping(t *testing.T) {
	n := npNow(core.NowPlaying{Playback: "stopped", Index: -1}, 0)
	if n.HasTrack {
		t.Fatal("no song but a track")
	}
	np := core.NowPlaying{Playback: "playing", Song: &subsonic.Song{Title: "T", Artist: "A", Album: "B", CoverArt: "c"},
		Index: 1, Position: 12, PositionAt: 1_000, Duration: 180, Rate: 1, CanNext: true, CanPrev: true}
	n = npNow(np, 4)
	if !n.HasTrack || n.Title != "T" || n.Artist != "A" || n.Album != "B" || n.CoverID != "c" || n.Index != 1 ||
		n.Count != 4 || n.Position != 12 || n.PositionAt.UnixMilli() != 1_000 || n.Duration != 180 || !n.CanNext {
		t.Fatalf("%+v", n)
	}
}
