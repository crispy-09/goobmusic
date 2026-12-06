package subsonic

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

// Word is a timed word (seconds from the start of the song).
type Word struct {
	Start float64
	End   *float64
	Text  string
}

// Line is a lyric line. Words, when present, add up exactly to Text (spaces included).
type Line struct {
	Start float64
	End   *float64
	Text  string
	Words []Word
}

// Lyrics are a song's lyrics as the server has them.
type Lyrics struct {
	Synced bool
	Lang   string
	Lines  []Line
}

type structured struct {
	Kind   string  `json:"kind"`
	Lang   string  `json:"lang"`
	Synced bool    `json:"synced"`
	Offset float64 `json:"offset"`
	Line   []struct {
		Start *float64 `json:"start"`
		End   *float64 `json:"end"`
		Value string   `json:"value"`
	} `json:"line"`
	CueLine []struct {
		Index int      `json:"index"`
		Start *float64 `json:"start"`
		End   *float64 `json:"end"`
		Value string   `json:"value"`
		Cue   []struct {
			Start     float64  `json:"start"`
			End       *float64 `json:"end"`
			Value     string   `json:"value"`
			ByteStart *int     `json:"byteStart"`
			ByteEnd   *int     `json:"byteEnd"`
		} `json:"cue"`
	} `json:"cueLine"`
}

// Lyrics finds a song's lyrics on the server: OpenSubsonic structured lyrics when the server has the songLyrics
// extension (with word cues when it has version 2), else the old getLyrics by artist and title (plain text).
// nil means the server has none.
func (c *Client) Lyrics(ctx context.Context, s Song) (*Lyrics, error) {
	if vs, ok := c.Extensions(ctx)["songLyrics"]; ok {
		q := url.Values{"id": {s.ID}}
		for _, v := range vs {
			if v >= 2 {
				q.Set("enhanced", "true")
			}
		}
		var r struct {
			List struct {
				Structured []structured `json:"structuredLyrics"`
			} `json:"lyricsList"`
		}
		if err := c.call(ctx, "getLyricsBySongId", q, &r); err != nil {
			return nil, err
		}
		return pickStructured(r.List.Structured), nil
	}
	var r struct {
		Lyrics struct {
			Value string `json:"value"`
		} `json:"lyrics"`
	}
	if err := c.call(ctx, "getLyrics", url.Values{"artist": {s.Artist}, "title": {s.Title}}, &r); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(txt(r.Lyrics.Value))
	if text == "" {
		return nil, nil
	}
	l := &Lyrics{}
	for _, ln := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l.Lines = append(l.Lines, Line{Text: strings.TrimSpace(ln)})
	}
	return l, nil
}

// pickStructured chooses the main lyrics: synced over unsynced, with word cues over without.
func pickStructured(list []structured) *Lyrics {
	best, score := -1, -1
	for i, s := range list {
		if s.Kind != "" && s.Kind != "main" || len(s.Line) == 0 {
			continue
		}
		sc := 0
		if s.Synced {
			sc += 2
		}
		if len(s.CueLine) > 0 {
			sc++
		}
		if sc > score {
			best, score = i, sc
		}
	}
	if best < 0 {
		return nil
	}
	return convert(list[best])
}

// convert turns structured lyrics into lines in seconds. `offset` (ms) is subtracted: a positive offset shows the
// lyrics sooner, as in LRC files.
func convert(s structured) *Lyrics {
	l := &Lyrics{Synced: s.Synced, Lang: s.Lang}
	sec := func(ms float64) float64 { return max(0, (ms-s.Offset)/1000) }
	secPtr := func(ms *float64) *float64 {
		if ms == nil {
			return nil
		}
		v := sec(*ms)
		return &v
	}
	for _, ln := range s.Line {
		o := Line{Text: ln.Value}
		if s.Synced {
			if ln.Start == nil {
				continue // a synced line without a time can't be placed
			}
			o.Start = sec(*ln.Start)
			o.End = secPtr(ln.End)
		}
		l.Lines = append(l.Lines, o)
	}
	if !s.Synced {
		return l
	}
	// word cues: each cueLine names its line by index; a word runs from its cue's byteStart to the next cue's
	// (the first from the start of the line), so the words add up to the line with its spaces
	for _, cl := range s.CueLine {
		if cl.Index < 0 || cl.Index >= len(l.Lines) || len(cl.Cue) == 0 {
			continue
		}
		line := &l.Lines[cl.Index]
		value := cl.Value
		if value == "" {
			value = line.Text
		}
		if value != line.Text {
			continue
		}
		cues := cl.Cue
		sort.SliceStable(cues, func(i, j int) bool { return byteStart(cues[i].ByteStart) < byteStart(cues[j].ByteStart) })
		var words []Word
		ok := true
		for i, cue := range cues {
			if cue.ByteStart == nil {
				ok = false
				break
			}
			from := *cue.ByteStart
			if i == 0 {
				from = 0
			}
			to := len(value)
			if i+1 < len(cues) {
				if cues[i+1].ByteStart == nil {
					ok = false
					break
				}
				to = *cues[i+1].ByteStart
			}
			if from < 0 || to > len(value) || from >= to || !utf8.RuneStart(value[from]) || (to < len(value) && !utf8.RuneStart(value[to])) {
				ok = false
				break
			}
			words = append(words, Word{Start: sec(cue.Start), End: secPtr(cue.End), Text: value[from:to]})
		}
		if ok && len(words) > 0 {
			line.Words = words
			line.Start = words[0].Start
		}
	}
	sort.SliceStable(l.Lines, func(i, j int) bool { return l.Lines[i].Start < l.Lines[j].Start })
	return l
}

func byteStart(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}
