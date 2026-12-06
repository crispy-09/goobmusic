// Package queue is GoobMusic's play queue: items in the order they will play (with shuffle on, the shuffled
// order), the item playing, repeat, and a revision that grows on every change to the items or their order.
// Not safe for concurrent use: the core holds a lock around it.
package queue

import (
	"math/rand/v2"
	"slices"

	"goobmusic/internal/subsonic"
)

// Repeat modes.
const (
	RepeatOff = "off"
	RepeatAll = "all"
	RepeatOne = "one"
)

// Item is one entry. UID tells apart two entries of the same song.
type Item struct {
	UID  uint64        `json:"uid"`
	Song subsonic.Song `json:"song"`
}

// Queue is the play queue.
type Queue struct {
	items    []Item
	current  int // -1: nothing
	shuffle  bool
	original []uint64 // with shuffle on: every item's uid in the order before shuffling
	repeat   string
	revision int64
	nextUID  uint64
	rnd      *rand.Rand
}

// New makes an empty queue. seed fixes the shuffle order (tests); 0 picks one at random.
func New(seed uint64) *Queue {
	if seed == 0 {
		seed = rand.Uint64()
	}
	return &Queue{current: -1, repeat: RepeatOff, rnd: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))}
}

func (q *Queue) wrap(songs []subsonic.Song) []Item {
	out := make([]Item, len(songs))
	for i, s := range songs {
		q.nextUID++
		out[i] = Item{UID: q.nextUID, Song: s}
	}
	return out
}

func (q *Queue) changed() { q.revision++ }

// Items is the queue in play order (a copy).
func (q *Queue) Items() []Item { return slices.Clone(q.items) }

// Len is the number of items.
func (q *Queue) Len() int { return len(q.items) }

// Index is the index of the item playing, or -1.
func (q *Queue) Index() int { return q.current }

// Revision grows on every change to the items or their order.
func (q *Queue) Revision() int64 { return q.revision }

// Shuffle reports whether shuffle is on.
func (q *Queue) Shuffle() bool { return q.shuffle }

// Repeat is the repeat mode.
func (q *Queue) Repeat() string { return q.repeat }

// Current is the item playing.
func (q *Queue) Current() (Item, bool) {
	if q.current < 0 || q.current >= len(q.items) {
		return Item{}, false
	}
	return q.items[q.current], true
}

// At is the item at i.
func (q *Queue) At(i int) (Item, bool) {
	if i < 0 || i >= len(q.items) {
		return Item{}, false
	}
	return q.items[i], true
}

// Snapshot is the whole queue as it stands, for putting it back exactly (undo after Clear, the queue kept across
// restarts): the songs in play order, the one playing, and with shuffle on the unshuffled order.
type Snapshot struct {
	Songs   []subsonic.Song `json:"songs"`
	Index   int             `json:"index"` // the song playing, or -1
	Shuffle bool            `json:"shuffle"`
	// Original, with shuffle on: for each song in the order before shuffling, its index in Songs.
	Original []int `json:"original"`
}

// Snapshot takes the queue's contents (not the repeat mode, which isn't part of what Clear removes).
func (q *Queue) Snapshot() Snapshot {
	s := Snapshot{Songs: make([]subsonic.Song, len(q.items)), Index: q.current, Shuffle: q.shuffle}
	at := make(map[uint64]int, len(q.items))
	for i, it := range q.items {
		s.Songs[i] = it.Song
		at[it.UID] = i
	}
	if q.shuffle {
		s.Original = make([]int, 0, len(q.original))
		for _, u := range q.original {
			if i, ok := at[u]; ok {
				s.Original = append(s.Original, i)
			}
		}
	}
	return s
}

// Restore replaces the queue with a snapshot: the same order, the same song playing, shuffle with its shuffled
// order (it isn't shuffled again). A snapshot that doesn't hold together (an index out of range, an unshuffled
// order that isn't a permutation) is made to: the playing song becomes the first or none, and the unshuffled
// order becomes the play order.
func (q *Queue) Restore(s Snapshot) {
	q.items = q.wrap(s.Songs)
	q.current = -1
	if n := len(q.items); n > 0 {
		q.current = s.Index
		if q.current < 0 || q.current >= n {
			q.current = 0
		}
	}
	q.shuffle, q.original = s.Shuffle, nil
	if q.shuffle {
		seen := make(map[int]bool, len(s.Original))
		ok := len(s.Original) == len(q.items)
		for _, i := range s.Original {
			if i < 0 || i >= len(q.items) || seen[i] {
				ok = false
				break
			}
			seen[i] = true
		}
		if ok {
			q.original = make([]uint64, len(s.Original))
			for k, i := range s.Original {
				q.original[k] = q.items[i].UID
			}
		} else {
			q.original = q.uids()
		}
	}
	q.changed()
}

// UpdateSong replaces what is known of the song at i (its details), keeping its place and uid.
func (q *Queue) UpdateSong(i int, s subsonic.Song) {
	if i >= 0 && i < len(q.items) {
		q.items[i].Song = s
	}
}

// Set replaces the queue with songs and makes start current. With shuffle on, start stays first and the rest is
// shuffled after it.
func (q *Queue) Set(songs []subsonic.Song, start int) {
	q.items = q.wrap(songs)
	q.current = -1
	if len(q.items) > 0 {
		q.current = max(0, min(start, len(q.items)-1))
	}
	q.original = nil
	if q.shuffle {
		q.original = q.uids()
		if q.current >= 0 {
			cur := q.items[q.current]
			rest := slices.Delete(slices.Clone(q.items), q.current, q.current+1)
			q.rnd.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
			q.items = append([]Item{cur}, rest...)
			q.current = 0
		}
	}
	q.changed()
}

// SetInOrder replaces the queue with songs in this order and turns shuffle off (the order already is the play
// order): what hand-over does.
func (q *Queue) SetInOrder(songs []subsonic.Song, start int) {
	q.shuffle = false
	q.original = nil
	q.Set(songs, start)
}

func (q *Queue) uids() []uint64 {
	out := make([]uint64, len(q.items))
	for i, it := range q.items {
		out[i] = it.UID
	}
	return out
}

// Add puts songs after the item playing (next) or at the end. Returns the index of the first one added.
func (q *Queue) Add(songs []subsonic.Song, next bool) int {
	add := q.wrap(songs)
	at := len(q.items)
	if next && q.current >= 0 {
		at = q.current + 1
	}
	q.items = slices.Insert(q.items, at, add...)
	if q.shuffle {
		// in the unshuffled order they go after the current item too, or at the end
		pos := len(q.original)
		if next && q.current >= 0 {
			if k := slices.Index(q.original, q.items[q.current].UID); k >= 0 {
				pos = k + 1
			}
		}
		ids := make([]uint64, len(add))
		for i, it := range add {
			ids[i] = it.UID
		}
		q.original = slices.Insert(q.original, pos, ids...)
	}
	if q.current < 0 && len(q.items) > 0 {
		q.current = at
	}
	q.changed()
	return at
}

// InsertAt puts a song at index at (0 to Len) and returns its uid. The item playing stays current.
func (q *Queue) InsertAt(at int, s subsonic.Song) uint64 {
	at = max(0, min(at, len(q.items)))
	it := q.wrap([]subsonic.Song{s})
	q.items = slices.Insert(q.items, at, it...)
	if q.current >= at && q.current >= 0 {
		q.current++
	}
	if q.shuffle {
		q.original = append(q.original, it[0].UID)
	}
	if q.current < 0 {
		q.current = at
	}
	q.changed()
	return it[0].UID
}

// Move moves the item at from to index to. The item playing keeps playing.
func (q *Queue) Move(from, to int) bool {
	if from < 0 || from >= len(q.items) || to < 0 || to >= len(q.items) || from == to {
		return false
	}
	var cur uint64
	if c, ok := q.Current(); ok {
		cur = c.UID
	}
	it := q.items[from]
	q.items = slices.Delete(q.items, from, from+1)
	q.items = slices.Insert(q.items, to, it)
	if cur != 0 {
		q.current = q.indexOf(cur)
	}
	q.changed()
	return true
}

func (q *Queue) indexOf(uid uint64) int {
	return slices.IndexFunc(q.items, func(it Item) bool { return it.UID == uid })
}

// IndexOf finds an item by uid, or -1.
func (q *Queue) IndexOf(uid uint64) int { return q.indexOf(uid) }

// Remove takes out the item at i. Removing the item playing moves on as `next` would (the media-source contract's
// removeQueueItem): to the item after it, or at the end of the queue back to its start (with repeat, play goes on
// there; without, the queue has ended: ended is true and the owner pauses, as at the queue's natural end).
func (q *Queue) Remove(i int) (currentChanged, ended bool) {
	if i < 0 || i >= len(q.items) {
		return false, false
	}
	uid := q.items[i].UID
	q.items = slices.Delete(q.items, i, i+1)
	if q.shuffle {
		if k := slices.Index(q.original, uid); k >= 0 {
			q.original = slices.Delete(q.original, k, k+1)
		}
	}
	switch {
	case len(q.items) == 0:
		q.current = -1
		currentChanged = true
	case i < q.current:
		q.current--
	case i == q.current:
		currentChanged = true
		if q.current >= len(q.items) {
			q.current = 0
			ended = q.repeat == RepeatOff
		}
	}
	q.changed()
	return currentChanged, ended
}

// Clear empties the queue.
func (q *Queue) Clear() {
	q.items, q.original, q.current = nil, nil, -1
	q.changed()
}

// ClearAfter removes every item after the one playing (all of them when nothing is current); what plays carries
// on. It reports whether anything was removed.
func (q *Queue) ClearAfter() bool {
	if q.current+1 >= len(q.items) {
		return false
	}
	gone := map[uint64]bool{}
	for _, it := range q.items[q.current+1:] {
		gone[it.UID] = true
	}
	q.items = q.items[:q.current+1]
	if q.shuffle {
		q.original = slices.DeleteFunc(q.original, func(u uint64) bool { return gone[u] })
	}
	q.changed()
	return true
}

// SetShuffle turns shuffle on or off. On: the items after the one playing are shuffled (what has played stays).
// Off: they go back to their order from before, so turning it on and off again restores the queue.
func (q *Queue) SetShuffle(on bool) {
	if on == q.shuffle {
		return
	}
	q.shuffle = on
	if q.current < 0 {
		if on {
			q.original = q.uids()
			q.rnd.Shuffle(len(q.items), func(i, j int) { q.items[i], q.items[j] = q.items[j], q.items[i] })
		} else {
			q.restore(0)
		}
		q.changed()
		return
	}
	if on {
		q.original = q.uids()
		up := q.items[q.current+1:]
		q.rnd.Shuffle(len(up), func(i, j int) { up[i], up[j] = up[j], up[i] })
	} else {
		q.restore(q.current + 1)
	}
	q.changed()
}

// restore puts items[from:] back in their unshuffled order; items it doesn't know go last, in their order.
func (q *Queue) restore(from int) {
	pos := make(map[uint64]int, len(q.original))
	for i, u := range q.original {
		pos[u] = i
	}
	up := q.items[from:]
	slices.SortStableFunc(up, func(a, b Item) int {
		pa, oka := pos[a.UID]
		pb, okb := pos[b.UID]
		switch {
		case oka && okb:
			return pa - pb
		case oka:
			return -1
		case okb:
			return 1
		}
		return 0
	})
	q.original = nil
}

// SetRepeat sets off, all or one.
func (q *Queue) SetRepeat(mode string) {
	switch mode {
	case RepeatOff, RepeatAll, RepeatOne:
		q.repeat = mode
	}
}

// Following is the index that plays after the current item when it ends by itself: the same item with repeat
// one, the first after the last with repeat all, else the next; -1 for none.
func (q *Queue) Following() int {
	if q.current < 0 {
		return -1
	}
	switch {
	case q.repeat == RepeatOne:
		return q.current
	case q.current+1 < len(q.items):
		return q.current + 1
	case q.repeat == RepeatAll && len(q.items) > 0:
		return 0
	}
	return -1
}

// NextIndex is where "next" goes: the next item (wrapping with repeat all or one), or -1 at the end.
func (q *Queue) NextIndex() int {
	switch {
	case q.current < 0:
		return -1
	case q.current+1 < len(q.items):
		return q.current + 1
	case q.repeat != RepeatOff && len(q.items) > 0:
		return 0
	}
	return -1
}

// PreviousIndex is where "previous" goes when it doesn't restart the song: the item before (wrapping with
// repeat), or -1.
func (q *Queue) PreviousIndex() int {
	switch {
	case q.current > 0:
		return q.current - 1
	case q.current == 0 && q.repeat != RepeatOff && len(q.items) > 1:
		return len(q.items) - 1
	}
	return -1
}

// Jump makes i current.
func (q *Queue) Jump(i int) bool {
	if i < 0 || i >= len(q.items) {
		return false
	}
	q.current = i
	return true
}
