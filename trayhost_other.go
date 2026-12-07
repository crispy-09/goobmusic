//go:build !linux

package main

// trayHostPresent: macOS and Windows always show the menu bar / notification area.
func trayHostPresent() bool { return true }
