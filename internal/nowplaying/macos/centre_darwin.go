//go:build darwin

package macos

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework MediaPlayer -framework AppKit -framework Foundation
#include <stdlib.h>
#include "centre_darwin.h"
*/
import "C"

import (
	"sync"
	"unsafe"

	"goobmusic/internal/nowplaying"
)

// Centre is the system's Now Playing (there is one per process).
type Centre struct{}

var (
	handlerMu sync.Mutex
	handler   func(nowplaying.Command, float64) nowplaying.Status
)

// New returns the process's Centre.
func New() *Centre { return &Centre{} }

func (*Centre) SetInfo(i nowplaying.Info) {
	title, artist, album := C.CString(i.Title), C.CString(i.Artist), C.CString(i.Album)
	defer C.free(unsafe.Pointer(title))
	defer C.free(unsafe.Pointer(artist))
	defer C.free(unsafe.Pointer(album))
	in := C.GoobNPInfo{state: C.int(i.State), title: title, artist: artist, album: album,
		duration: C.double(i.Duration), elapsed: C.double(i.Elapsed), rate: C.double(i.Rate),
		queueIndex: C.int(i.QueueIndex), queueCount: C.int(i.QueueCount)}
	// the Link passes Artwork only when the artwork changed; an id with no bytes keeps the one shown
	if i.Artwork != nil || i.ArtworkID == "" {
		in.artwork = 1
	}
	if len(i.Artwork) > 0 {
		p := C.CBytes(i.Artwork)
		defer C.free(p)
		in.art, in.artLen = p, C.size_t(len(i.Artwork))
	}
	C.goobNPSetInfo(in) // copies everything before returning
}

func (*Centre) SetCommands(c nowplaying.Commands) {
	C.goobNPSetCommands(b(c.Play), b(c.Pause), b(c.Toggle), b(c.Next), b(c.Previous), b(c.Seek))
}

func (*Centre) Clear() { C.goobNPClear() }

func (*Centre) Attach(h func(nowplaying.Command, float64) nowplaying.Status) {
	handlerMu.Lock()
	handler = h
	handlerMu.Unlock()
	C.goobNPAttach()
}

func (*Centre) Detach() {
	C.goobNPDetach()
	handlerMu.Lock()
	handler = nil
	handlerMu.Unlock()
}

func b(v bool) C.int {
	if v {
		return 1
	}
	return 0
}
