package netpath

/*
#cgo CFLAGS: -fblocks
#cgo LDFLAGS: -framework Network
#include <Network/Network.h>
#include <dispatch/dispatch.h>

extern void goobNetpathChanged(int metered);

static nw_path_monitor_t goobNetpathStart(void) {
	nw_path_monitor_t m = nw_path_monitor_create();
	nw_path_monitor_set_queue(m, dispatch_get_global_queue(QOS_CLASS_UTILITY, 0));
	nw_path_monitor_set_update_handler(m, ^(nw_path_t p) {
		goobNetpathChanged(nw_path_is_expensive(p) || nw_path_is_constrained(p));
	});
	nw_path_monitor_start(m);
	return m;
}

static void goobNetpathStop(nw_path_monitor_t m) { nw_path_monitor_cancel(m); }
*/
import "C"

import "sync"

var (
	mu      sync.Mutex
	handler func(bool)
	monitor C.nw_path_monitor_t
)

//export goobNetpathChanged
func goobNetpathChanged(metered C.int) {
	mu.Lock()
	h := handler
	mu.Unlock()
	if h != nil {
		h(metered != 0)
	}
}

func watch(fn func(bool)) (func(), bool) {
	mu.Lock()
	defer mu.Unlock()
	if handler != nil {
		return func() {}, false // one watcher per process
	}
	handler = fn
	monitor = C.goobNetpathStart()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if handler != nil {
			C.goobNetpathStop(monitor)
			handler = nil
		}
	}, true
}
