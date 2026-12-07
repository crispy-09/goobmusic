//go:build !darwin

package main

import "goobmusic/internal/core"

// nowPlayingLink is macOS only (nowplaying_darwin.go): elsewhere it does nothing. Linux has MPRIS
// (mpris_linux.go); Windows' System Media Transport Controls are not built.
type nowPlayingLink struct{}

func newNowPlaying(*core.Core, bool) *nowPlayingLink { return &nowPlayingLink{} }

func (*nowPlayingLink) Set(bool)       {}
func (*nowPlayingLink) Changed(string) {}
func (*nowPlayingLink) Close()         {}
