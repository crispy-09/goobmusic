package subsonic

import (
	"encoding/json"
	"math"
	"testing"
)

// TestStructuredLyricsTimes: OpenSubsonic structured lyrics are in milliseconds and `offset` (ms) is subtracted
// from every time (positive: the lyrics show sooner, as an LRC [offset:] tag), clamped at 0; word cues get the same
// offset and the line starts with its first word; lines come out sorted, blank lines kept.
func TestStructuredLyricsTimes(t *testing.T) {
	const body = `[{"kind":"main","lang":"eng","synced":true,"offset":500,
	  "line":[{"start":200,"value":"early"},{"start":12340,"end":15000,"value":"two words"},{"start":10000,"value":""}],
	  "cueLine":[{"index":1,"start":12340,"value":"two words","cue":[
	    {"start":12400,"end":13000,"value":"two","byteStart":0,"byteEnd":2},
	    {"start":13100,"end":14000,"value":"words","byteStart":4,"byteEnd":8}]}]},
	 {"kind":"main","lang":"eng","synced":false,"line":[{"value":"plain"}]}]`
	var list []structured
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	l := pickStructured(list)
	if l == nil || !l.Synced || len(l.Lines) != 3 {
		t.Fatalf("picked %+v", l)
	}
	near := func(what string, got, want float64) {
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %.4f s, want %.4f s", what, got, want)
		}
	}
	near("clamped line", l.Lines[0].Start, 0)
	if l.Lines[1].Text != "" {
		t.Errorf("blank line not kept in order: %+v", l.Lines)
	}
	near("blank line", l.Lines[1].Start, 9.5)
	w := l.Lines[2]
	near("line from its first word", w.Start, 11.9)
	near("line end", *w.End, 14.5)
	if len(w.Words) != 2 || w.Words[0].Text != "two " || w.Words[1].Text != "words" {
		t.Fatalf("words: %+v", w.Words)
	}
	near("second word", w.Words[1].Start, 12.6)
	near("second word end", *w.Words[1].End, 13.5)
}
