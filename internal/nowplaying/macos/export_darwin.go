//go:build darwin

package macos

import "C"

import "goobmusic/internal/nowplaying"

// goobNPCommand is called by the command handlers on the main thread; the handler answers at once and runs the
// command on a goroutine.
//
//export goobNPCommand
func goobNPCommand(cmd C.int, pos C.double) C.int {
	handlerMu.Lock()
	h := handler
	handlerMu.Unlock()
	if h == nil {
		return C.int(nowplaying.Failed)
	}
	return C.int(h(nowplaying.Command(cmd), float64(pos)))
}
