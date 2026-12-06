package queue

import (
	"fmt"
	"slices"
	"testing"

	"goobmusic/internal/subsonic"
)

func songs(n int) []subsonic.Song {
	out := make([]subsonic.Song, n)
	for i := range out {
		out[i] = subsonic.Song{ID: fmt.Sprintf("s%d", i), Title: fmt.Sprintf("Song %d", i)}
	}
	return out
}

func ids(q *Queue) []string {
	var out []string
	for _, it := range q.Items() {
		out = append(out, it.Song.ID)
	}
	return out
}

func TestSetAndNavigate(t *testing.T) {
	q := New(1)
	q.Set(songs(3), 1)
	if q.Index() != 1 || q.Following() != 2 || q.NextIndex() != 2 || q.PreviousIndex() != 0 {
		t.Fatal("start in the middle")
	}
	q.Jump(2)
	if q.Following() != -1 || q.NextIndex() != -1 {
		t.Error("end without repeat")
	}
	q.SetRepeat(RepeatAll)
	if q.Following() != 0 || q.NextIndex() != 0 {
		t.Error("repeat all wraps")
	}
	q.SetRepeat(RepeatOne)
	if q.Following() != 2 || q.NextIndex() != 0 {
		t.Error("repeat one replays when it ends, next still moves on")
	}
	q.Jump(0)
	if q.PreviousIndex() != 2 {
		t.Error("previous wraps with repeat")
	}
}

func TestRevision(t *testing.T) {
	q := New(1)
	r0 := q.Revision()
	q.Set(songs(5), 0)
	r1 := q.Revision()
	q.Jump(3)
	if q.Revision() != r1 || r1 <= r0 {
		t.Error("jumping isn't a change to the items")
	}
	q.Move(0, 4)
	if q.Revision() <= r1 {
		t.Error("moving is")
	}
}

func TestAddAndDuplicates(t *testing.T) {
	q := New(1)
	q.Set(songs(3), 0)
	q.Add([]subsonic.Song{{ID: "x"}}, true)
	q.Add([]subsonic.Song{{ID: "s0"}}, false)
	if got := ids(q); !slices.Equal(got, []string{"s0", "x", "s1", "s2", "s0"}) {
		t.Errorf("got %v", got)
	}
	items := q.Items()
	if items[0].UID == items[4].UID {
		t.Error("the same song twice has two uids")
	}
	e := New(1)
	e.Add(songs(2), false)
	if e.Index() != 0 {
		t.Error("adding to an empty queue makes the first current")
	}
}

func TestMoveKeepsCurrent(t *testing.T) {
	q := New(1)
	q.Set(songs(5), 2)
	q.Move(2, 0)
	if q.Index() != 0 || ids(q)[0] != "s2" {
		t.Error("moving the current item")
	}
	q.Move(4, 0)
	if q.Index() != 1 {
		t.Errorf("an item moved before the current one: %d", q.Index())
	}
	if q.Move(0, 9) || q.Move(-1, 0) {
		t.Error("out of range")
	}
}

func TestRemove(t *testing.T) {
	q := New(1)
	q.Set(songs(4), 2)
	if c, _ := q.Remove(0); c || q.Index() != 1 {
		t.Error("removing before the current item")
	}
	if c, end := q.Remove(1); !c || end || q.Index() != 1 || ids(q)[1] != "s3" {
		t.Errorf("removing the current item moves to the next: %v %d", ids(q), q.Index())
	}
	// the last item, playing: as next would, the queue has ended (back to its start), or wraps with repeat
	if c, end := q.Remove(1); !c || !end || q.Index() != 0 {
		t.Errorf("removing the last current item: %v %v %d", c, end, q.Index())
	}
	q.Set(songs(3), 2)
	q.SetRepeat(RepeatAll)
	if c, end := q.Remove(2); !c || end || q.Index() != 0 {
		t.Errorf("removing the last current item with repeat: %v %v %d", c, end, q.Index())
	}
	q.Set(songs(1), 0)
	q.Remove(0)
	if q.Index() != -1 || q.Len() != 0 {
		t.Error("empty")
	}
}

func TestShuffleRoundTrip(t *testing.T) {
	q := New(42)
	q.Set(songs(20), 5)
	before := ids(q)
	q.SetShuffle(true)
	after := ids(q)
	if !slices.Equal(after[:6], before[:6]) {
		t.Error("what has played and the current item stay")
	}
	if slices.Equal(after, before) {
		t.Error("nothing was shuffled")
	}
	sorted := slices.Clone(after)
	slices.Sort(sorted)
	all := slices.Clone(before)
	slices.Sort(all)
	if !slices.Equal(sorted, all) {
		t.Error("shuffling lost or added items")
	}
	q.Add([]subsonic.Song{{ID: "new"}}, true)
	q.SetShuffle(false)
	want := slices.Insert(slices.Clone(before), 6, "new")
	if got := ids(q); !slices.Equal(got, want) {
		t.Errorf("unshuffled:\n got %v\nwant %v", got, want)
	}
}

func TestSetWithShuffleKeepsStartFirst(t *testing.T) {
	q := New(7)
	q.SetShuffle(true)
	q.Set(songs(10), 4)
	if q.Index() != 0 || ids(q)[0] != "s4" {
		t.Error("the chosen song plays first")
	}
	q.SetInOrder(songs(3), 1)
	if q.Shuffle() || !slices.Equal(ids(q), []string{"s0", "s1", "s2"}) || q.Index() != 1 {
		t.Error("in order turns shuffle off")
	}
}

// A snapshot restores the same order, the song playing and, with shuffle on, the shuffled order itself (no new
// shuffle); turning shuffle off afterwards gives the same unshuffled order as it would have.
func TestSnapshotRestore(t *testing.T) {
	q := New(7)
	q.SetShuffle(true)
	q.Set(songs(12), 4)
	q.Add(songs(2), true)
	q.Jump(3)
	snap := q.Snapshot()
	want := ids(q)

	r := New(99)
	r.Restore(snap)
	if !slices.Equal(ids(r), want) || r.Index() != 3 || !r.Shuffle() {
		t.Fatalf("restored %v at %d shuffle %v, want %v at 3", ids(r), r.Index(), r.Shuffle(), want)
	}
	q.SetShuffle(false)
	r.SetShuffle(false)
	if !slices.Equal(ids(r), ids(q)) {
		t.Fatalf("unshuffled differently: %v vs %v", ids(r), ids(q))
	}
}

// A snapshot that doesn't hold together is made to, never a panic.
func TestRestoreBroken(t *testing.T) {
	q := New(1)
	q.Restore(Snapshot{Songs: songs(3), Index: 9, Shuffle: true, Original: []int{0, 0, 7}})
	if q.Index() != 0 || q.Len() != 3 || !q.Shuffle() {
		t.Fatalf("index %d len %d", q.Index(), q.Len())
	}
	q.SetShuffle(false)
	q.Restore(Snapshot{Index: 2})
	if q.Index() != -1 || q.Len() != 0 {
		t.Fatalf("empty: index %d", q.Index())
	}
}

func TestClearAfter(t *testing.T) {
	q := New(1)
	q.Set(songs(6), 2)
	q.SetShuffle(true)
	cur, _ := q.Current()
	if !q.ClearAfter() {
		t.Fatal("nothing removed")
	}
	if q.Len() != q.Index()+1 {
		t.Fatalf("%d items left with index %d", q.Len(), q.Index())
	}
	if now, _ := q.Current(); now.UID != cur.UID {
		t.Fatal("the current item changed")
	}
	if q.ClearAfter() {
		t.Fatal("removed again")
	}
	q.SetShuffle(false) // the original order knows only the items left
	if q.Len() != q.Index()+1 {
		t.Fatalf("%d items after shuffle off, index %d", q.Len(), q.Index())
	}
}
