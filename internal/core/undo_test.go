//go:build goobdev

package core

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

// roundTrip passes a SavedQueue through JSON, as it goes to the page and comes back with Undo.
func roundTrip(t *testing.T, q SavedQueue) SavedQueue {
	t.Helper()
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var out SavedQueue
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func waitNP(t *testing.T, c *Core, d time.Duration, ok func(NowPlaying) bool) NowPlaying {
	t.Helper()
	deadline := time.Now().Add(d)
	var np NowPlaying
	for time.Now().Before(deadline) {
		if np = c.NowPlaying(); ok(np) {
			return np
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("now playing never matched: %+v", np)
	return np
}

// Clear then Undo puts back the same songs in the same (shuffled) order, on the same song, paused at its position,
// with no problem, and stays so (no late event from the stopped player undoes it); Play then plays.
func TestClearUndo(t *testing.T) {
	f := setup(t)
	c := f.c
	_, songs, err := c.Client().Playlist(context.Background(), "pl-2")
	if err != nil {
		t.Fatal(err)
	}
	c.SetShuffle(true)
	if err := c.PlaySongs(songs, 10); err != nil {
		t.Fatal(err)
	}
	waitNP(t, c, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" })
	c.Seek(1.2)
	time.Sleep(300 * time.Millisecond)
	before := c.Queue()
	cur := before.Items[before.Index].Song.ID

	saved := c.ClearQueue()
	if q := c.Queue(); len(q.Items) != 0 || q.Index != -1 {
		t.Fatalf("not cleared: %d items, index %d", len(q.Items), q.Index)
	}
	back := roundTrip(t, saved)
	if !reflect.DeepEqual(back, saved) {
		t.Fatal("the saved queue changed on its way through JSON")
	}
	if err := c.RestoreQueue(back); err != nil {
		t.Fatal(err)
	}
	after := c.Queue()
	if len(after.Items) != len(before.Items) || after.Index != before.Index {
		t.Fatalf("restored %d items at %d, want %d at %d", len(after.Items), after.Index, len(before.Items), before.Index)
	}
	for i := range after.Items {
		if after.Items[i].Song.ID != before.Items[i].Song.ID {
			t.Fatalf("order differs at %d", i)
		}
	}
	// Settled: paused on the same song, near the saved position, no problem; still so a second later.
	np := waitNP(t, c, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "paused" && np.Song != nil && np.Position > 0 })
	if np.Song.ID != cur || np.Problem != "" || math.Abs(np.Position-saved.Position) > 0.5 {
		t.Fatalf("after undo: %s at %.2f (saved %.2f), problem %q", np.Song.ID, np.Position, saved.Position, np.Problem)
	}
	time.Sleep(time.Second)
	if np := c.NowPlaying(); np.Playback != "paused" || np.Song == nil || np.Song.ID != cur || np.Problem != "" {
		t.Fatalf("a second later: %+v", np)
	}
	c.Play()
	waitNP(t, c, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" && np.Song.ID == cur })
	// Known: the restored queue is in its shuffled order with shuffle off (SetInOrder).
	if c.Queue().Shuffle {
		t.Log("shuffle kept")
	}
}

// Clearing an already empty queue (a second click on Clear before the first one's change arrived) gives an empty
// SavedQueue, and undoing that brings nothing back: the cause of the "Undo failed" seen once, when the second
// Clear's toast replaced the first. The window now offers Undo only for a non-empty saved queue.
func TestClearTwiceUndo(t *testing.T) {
	f := setup(t)
	c := f.c
	if err := c.PlaySongs(album(t, c, "al-1"), 0); err != nil {
		t.Fatal(err)
	}
	waitNP(t, c, 5*time.Second, func(np NowPlaying) bool { return np.Playback == "playing" })
	first := c.ClearQueue()
	second := c.ClearQueue()
	if len(first.Songs) == 0 || len(second.Songs) != 0 {
		t.Fatalf("first %d songs, second %d", len(first.Songs), len(second.Songs))
	}
	if err := c.RestoreQueue(roundTrip(t, second)); err != nil {
		t.Fatal(err)
	}
	if q := c.Queue(); len(q.Items) != 0 {
		t.Fatalf("undoing the second clear restored %d items", len(q.Items))
	}
	if err := c.RestoreQueue(roundTrip(t, first)); err != nil {
		t.Fatal(err)
	}
	if q := c.Queue(); len(q.Items) != len(first.Songs) {
		t.Fatalf("undoing the first clear restored %d items, want %d", len(q.Items), len(first.Songs))
	}
}

// Clear and Undo of a queue that was never loaded (chosen with Add to queue, nothing played) work too.
func TestClearUndoNotLoaded(t *testing.T) {
	f := setup(t)
	c := f.c
	songs := album(t, c, "al-1")
	if err := c.Enqueue(songs, false); err != nil {
		t.Fatal(err)
	}
	saved := c.ClearQueue()
	if err := c.RestoreQueue(roundTrip(t, saved)); err != nil {
		t.Fatal(err)
	}
	np := waitNP(t, c, 3*time.Second, func(np NowPlaying) bool { return np.Song != nil })
	if np.Playback == "playing" || np.Problem != "" || np.Song.ID != songs[0].ID {
		t.Fatalf("after undo: %+v", np)
	}
}
