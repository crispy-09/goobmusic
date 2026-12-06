// Package player plays the queue through libmpv: every format mpv knows, gapless between items (mpv's own
// playlist holds the item playing and the one after it, with prefetching), seek, volume, rate, and a position
// clock in the media source contract's terms (position + positionAt, never ticked).
package player

/*
#cgo darwin CFLAGS: -I/opt/homebrew/include -I/usr/local/include
#cgo darwin LDFLAGS: -L/opt/homebrew/lib -L/usr/local/lib -lmpv
#cgo linux pkg-config: mpv
#cgo windows LDFLAGS: -lmpv
#include <stdlib.h>
#include <mpv/client.h>

static char **goobArgv(int n) { return calloc(n + 1, sizeof(char *)); }
static void goobArgSet(char **a, int i, char *s) { a[i] = s; }
static void goobArgFree(char **a, int n) { for (int i = 0; i < n; i++) free(a[i]); free(a); }
static mpv_event_property *goobProp(mpv_event *e) { return (mpv_event_property *)e->data; }
static mpv_event_start_file *goobStart(mpv_event *e) { return (mpv_event_start_file *)e->data; }
static mpv_event_end_file *goobEnd(mpv_event *e) { return (mpv_event_end_file *)e->data; }
static int goobFlag(void *p) { return *(int *)p; }
static double goobDouble(void *p) { return *(double *)p; }
static char *goobString(void *p) { return *(char **)p; }
*/
import "C"

import (
	"errors"
	"fmt"
	"strconv"
	"unsafe"
)

type mpv struct{ h *C.mpv_handle }

func newMPV() (*mpv, error) {
	h := C.mpv_create()
	if h == nil {
		return nil, errors.New("libmpv couldn't start")
	}
	return &mpv{h: h}, nil
}

func mpvErr(code C.int) error {
	if code >= 0 {
		return nil
	}
	return errors.New(C.GoString(C.mpv_error_string(code)))
}

func (m *mpv) setOption(name, value string) error {
	n, v := C.CString(name), C.CString(value)
	defer C.free(unsafe.Pointer(n))
	defer C.free(unsafe.Pointer(v))
	if err := mpvErr(C.mpv_set_option_string(m.h, n, v)); err != nil {
		return fmt.Errorf("mpv option %s: %w", name, err)
	}
	return nil
}

func (m *mpv) initialize() error { return mpvErr(C.mpv_initialize(m.h)) }

func (m *mpv) command(args ...string) error {
	argv := C.goobArgv(C.int(len(args)))
	for i, a := range args {
		C.goobArgSet(argv, C.int(i), C.CString(a))
	}
	defer C.goobArgFree(argv, C.int(len(args)))
	return mpvErr(C.mpv_command(m.h, argv))
}

func (m *mpv) setString(name, value string) error {
	n, v := C.CString(name), C.CString(value)
	defer C.free(unsafe.Pointer(n))
	defer C.free(unsafe.Pointer(v))
	return mpvErr(C.mpv_set_property_string(m.h, n, v))
}

func (m *mpv) setDouble(name string, v float64) error {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	d := C.double(v)
	return mpvErr(C.mpv_set_property(m.h, n, C.MPV_FORMAT_DOUBLE, unsafe.Pointer(&d)))
}

func (m *mpv) setFlag(name string, on bool) error {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	f := C.int(0)
	if on {
		f = 1
	}
	return mpvErr(C.mpv_set_property(m.h, n, C.MPV_FORMAT_FLAG, unsafe.Pointer(&f)))
}

func (m *mpv) getDouble(name string) (float64, error) {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	var d C.double
	if err := mpvErr(C.mpv_get_property(m.h, n, C.MPV_FORMAT_DOUBLE, unsafe.Pointer(&d))); err != nil {
		return 0, err
	}
	return float64(d), nil
}

func (m *mpv) getInt(name string) (int64, error) {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	var i C.int64_t
	if err := mpvErr(C.mpv_get_property(m.h, n, C.MPV_FORMAT_INT64, unsafe.Pointer(&i))); err != nil {
		return 0, err
	}
	return int64(i), nil
}

func (m *mpv) getString(name string) (string, error) {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	s := C.mpv_get_property_string(m.h, n)
	if s == nil {
		return "", errors.New("unavailable")
	}
	defer C.mpv_free(unsafe.Pointer(s))
	return C.GoString(s), nil
}

func (m *mpv) observe(id uint64, name string, format C.mpv_format) error {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	return mpvErr(C.mpv_observe_property(m.h, C.uint64_t(id), n, format))
}

// event is a decoded mpv event.
type event struct {
	id      int
	entry   int64  // start-file, end-file: playlist entry id
	reason  int    // end-file
	err     string // end-file with an error
	prop    string // property-change
	flag    *bool
	double  *float64
	str     *string
	replyID uint64
}

const (
	evNone     = int(C.MPV_EVENT_NONE)
	evShutdown = int(C.MPV_EVENT_SHUTDOWN)
	evStart    = int(C.MPV_EVENT_START_FILE)
	evEnd      = int(C.MPV_EVENT_END_FILE)
	evLoaded   = int(C.MPV_EVENT_FILE_LOADED)
	evIdle     = int(C.MPV_EVENT_IDLE)
	evRestart  = int(C.MPV_EVENT_PLAYBACK_RESTART)
	evProp     = int(C.MPV_EVENT_PROPERTY_CHANGE)
	evSeek     = int(C.MPV_EVENT_SEEK)

	endEOF   = int(C.MPV_END_FILE_REASON_EOF)
	endStop  = int(C.MPV_END_FILE_REASON_STOP)
	endQuit  = int(C.MPV_END_FILE_REASON_QUIT)
	endError = int(C.MPV_END_FILE_REASON_ERROR)

	fmtFlag   = C.MPV_FORMAT_FLAG
	fmtDouble = C.MPV_FORMAT_DOUBLE
	fmtString = C.MPV_FORMAT_STRING
)

// wait blocks for the next event (timeout in seconds, negative: forever).
func (m *mpv) wait(timeout float64) event {
	e := C.mpv_wait_event(m.h, C.double(timeout))
	ev := event{id: int(e.event_id), replyID: uint64(e.reply_userdata)}
	switch ev.id {
	case evStart:
		ev.entry = int64(C.goobStart(e).playlist_entry_id)
	case evEnd:
		d := C.goobEnd(e)
		ev.entry = int64(d.playlist_entry_id)
		ev.reason = int(d.reason)
		if d.error < 0 {
			ev.err = C.GoString(C.mpv_error_string(d.error))
		}
	case evProp:
		p := C.goobProp(e)
		ev.prop = C.GoString(p.name)
		if p.data != nil {
			switch p.format {
			case C.MPV_FORMAT_FLAG:
				b := C.goobFlag(p.data) != 0
				ev.flag = &b
			case C.MPV_FORMAT_DOUBLE:
				d := float64(C.goobDouble(p.data))
				ev.double = &d
			case C.MPV_FORMAT_STRING:
				s := C.GoString(C.goobString(p.data))
				ev.str = &s
			}
		}
	}
	return ev
}

func (m *mpv) wakeup() { C.mpv_wakeup(m.h) }

func (m *mpv) destroy() { C.mpv_terminate_destroy(m.h) }

// Version is libmpv's client API version, as "major.minor".
func Version() string {
	v := uint32(C.mpv_client_api_version())
	return strconv.Itoa(int(v>>16)) + "." + strconv.Itoa(int(v&0xffff))
}
