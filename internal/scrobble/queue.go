package scrobble

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// QueueCap is how many listens wait per service at most; beyond it the oldest are dropped.
const QueueCap = 1000

// Queue holds the listens a service hasn't taken yet, oldest first, in a file of their own (owner-only).
type Queue struct {
	path string // "": memory only
	cap  int

	mu    sync.Mutex
	items []Listen
	seq   uint64 // the last Seq given
}

// OpenQueue reads the queue kept at path (a missing or damaged file is an empty queue).
func OpenQueue(path string, cap int) *Queue {
	q := &Queue{path: path, cap: cap}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			var items []Listen
			if json.Unmarshal(data, &items) == nil {
				q.items = items
			}
		}
	}
	if len(q.items) > cap {
		q.items = q.items[len(q.items)-cap:]
	}
	for i := range q.items {
		q.seq++
		q.items[i].Seq = q.seq
	}
	return q
}

// Add puts a listen at the end; the oldest go when there are more than the cap. It returns how many were dropped.
func (q *Queue) Add(l Listen) (dropped int, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seq++
	l.Seq = q.seq
	q.items = append(q.items, l)
	if n := len(q.items) - q.cap; n > 0 {
		q.items = append([]Listen(nil), q.items[n:]...)
		dropped = n
	}
	return dropped, q.save()
}

// Peek returns up to n listens from the front.
func (q *Queue) Peek(n int) []Listen {
	q.mu.Lock()
	defer q.mu.Unlock()
	n = min(n, len(q.items))
	return append([]Listen(nil), q.items[:n]...)
}

// Remove takes the given listens (from Peek) off. They are matched by Seq, so listens dropped by the cap or a
// Clear while they were being sent don't take others with them.
func (q *Queue) Remove(ls []Listen) error {
	if len(ls) == 0 {
		return nil
	}
	gone := make(map[uint64]bool, len(ls))
	for _, l := range ls {
		gone[l.Seq] = true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	kept := q.items[:0:0]
	for _, l := range q.items {
		if !gone[l.Seq] {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(q.items) {
		return nil
	}
	q.items = kept
	return q.save()
}

func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// Clear empties the queue and removes its file.
func (q *Queue) Clear() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = nil
	if q.path == "" {
		return nil
	}
	if err := os.Remove(q.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// save writes the file whole (a temporary file renamed over it), owner-only; an empty queue has no file.
func (q *Queue) save() error {
	if q.path == "" {
		return nil
	}
	if len(q.items) == 0 {
		if err := os.Remove(q.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(q.items)
	if err != nil {
		return err
	}
	dir := filepath.Dir(q.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".scrobbles-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), q.path)
}
