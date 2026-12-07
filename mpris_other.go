//go:build !linux

package main

import "goobmusic/internal/core"

// mprisLink is Linux only (mpris_linux.go): elsewhere it does nothing.
type mprisLink struct{}

func newMPRIS(*core.Core, *Settings, string, func(), func()) *mprisLink { return &mprisLink{} }

func (*mprisLink) Set(bool)       {}
func (*mprisLink) Changed(string) {}
func (*mprisLink) Close()         {}
