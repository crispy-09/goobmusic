package main

import (
	"context"
	"net/http/httptest"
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
				return coverItem{data: []byte("x")}, nil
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

// Covers go out only as raster image types, sniffed from the bytes, with nosniff and a sandboxing CSP.
func TestWriteCoverServesOnlyRasterImages(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00")
	avif := []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00")
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"png", png, "image/png"},
		{"jpeg", jpeg, "image/jpeg"},
		{"gif", []byte("GIF89a\x01\x00\x01\x00"), "image/gif"},
		{"webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp"},
		{"avif", avif, "image/avif"},
		{"html", []byte("<html><script>alert(1)</script>"), "application/octet-stream"},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "application/octet-stream"},
		{"text", []byte("hello"), "application/octet-stream"},
		{"empty", nil, "application/octet-stream"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeCover(rec, c.data)
		h := rec.Header()
		if got := h.Get("Content-Type"); got != c.want {
			t.Errorf("%s: Content-Type %q, want %q", c.name, got, c.want)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Errorf("%s: headers %v", c.name, h)
		}
	}
}
