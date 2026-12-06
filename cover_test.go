package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Replacing a cover keeps the byte count right, so the cache doesn't empty itself over time.
func TestCoverCacheReplace(t *testing.T) {
	cc := &coverCache{}
	for i := 0; i < 1000; i++ {
		cc.put("a", coverItem{data: make([]byte, 1<<20), used: time.Now()})
	}
	if cc.bytes != 1<<20 || len(cc.items) != 1 {
		t.Errorf("after 1000 puts of one key: %d bytes counted, %d items", cc.bytes, len(cc.items))
	}
	cc.put("b", coverItem{data: make([]byte, 1<<20), used: time.Now()})
	if _, ok := cc.get("a"); !ok {
		t.Error("a was evicted though the cache is far from full")
	}
}

// Concurrent misses for one cover make one fetch.
func TestCoverFetchedOnce(t *testing.T) {
	cc := &coverCache{}
	var calls atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			it, err := cc.fetch(context.Background(), "k", func(context.Context) (coverItem, error) {
				calls.Add(1)
				time.Sleep(100 * time.Millisecond)
				return coverItem{data: []byte("x"), mime: "image/png"}, nil
			})
			if err != nil || string(it.data) != "x" {
				t.Errorf("%v %q", err, it.data)
			}
		}()
	}
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Errorf("%d fetches for one cover", n)
	}
}
