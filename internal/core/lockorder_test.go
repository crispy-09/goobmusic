//go:build goobdev

package core

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"goobmusic/internal/mocksubsonic"
	"goobmusic/internal/offline"
)

// No deadlock between the core loading items (c.mu, then the offline manager's File, which takes m.mu) while
// the offline manager's scheduler runs fill (m.mu, then Options.Online, which takes c.mu).
func TestOfflineLockOrder(t *testing.T) {
	srv := newRestartable(t)
	folder := t.TempDir()
	queueFile := filepath.Join(t.TempDir(), "queue.json")
	kc := &memKeychain{m: map[string][]byte{}}
	a, ma := newOfflineCore(t, kc, folder, queueFile)
	if err := a.SignIn(context.Background(), srv.url(), mocksubsonic.User, mocksubsonic.Password); err != nil {
		t.Fatal(err)
	}
	if err := ma.Add(context.Background(), offline.KindAlbum, "al-1", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the album", 20*time.Second, func() bool { c := ma.Kept(offline.KindAlbum, "al-1"); return c != nil && c.Done == c.Total })
	_, songs, _ := a.Client().Album(context.Background(), "al-1")

	var stop atomic.Bool
	done := make(chan struct{})
	go func() { // each Retry kicks the scheduler: fill holds m.mu and asks Online (c.mu)
		defer close(done)
		for !stop.Load() {
			ma.Retry("")
		}
	}()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for i := 0; i < 300; i++ { // each load holds c.mu and asks File (m.mu)
			a.PlaySongs(songs, i%len(songs))
			a.Queue()
		}
	}()
	select {
	case <-finished:
	case <-time.After(60 * time.Second):
		panic("deadlocked: the core and the downloads wait for each other")
	}
	stop.Store(true)
	<-done
}
