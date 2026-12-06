package netpath

import (
	"runtime"
	"testing"
	"time"
)

// The monitor reports the current path once at start (on macOS).
func TestWatchReportsOnce(t *testing.T) {
	got := make(chan bool, 4)
	stop, ok := Watch(func(m bool) { got <- m })
	defer stop()
	if runtime.GOOS != "darwin" {
		if ok {
			t.Fatal("ok where the system can't tell")
		}
		return
	}
	select {
	case m := <-got:
		t.Logf("metered now: %v", m)
	case <-time.After(3 * time.Second):
		t.Fatal("no first report")
	}
}
