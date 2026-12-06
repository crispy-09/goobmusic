// Package mocksubsonic is a mock Subsonic/OpenSubsonic server with a made-up
// library and generated audio and artwork. It is meant for automated tests and
// for running the app by hand without a real server. Everything in it
// (artists, albums, titles, lyrics, credentials) is invented.
package mocksubsonic

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// SampleRate is the sample rate of every generated track.
const SampleRate = 44100

// GaplessFrames is the length of one Gapless Suite track in frames (2.0 s).
const GaplessFrames = 88200

// gaplessTracks is the number of tracks on the Gapless Suite.
const gaplessTracks = 240

type audioKind int

const (
	audioTone    audioKind = iota // a quiet sine at freq
	audioGapless                  // part of the continuous gapless signal
	audioSweep                    // a sine sweeping from SweepFrom to SweepTo Hz (sound levels)
)

// The Test Tones album's sweep: an exponential sine sweep over the song's length, for checking sound levels.
const (
	SweepFrom = 40.0
	SweepTo   = 16000.0
	SweepSecs = 8
)

type artist struct {
	ID, Name string
	albums   []*album
}

type album struct {
	ID, Name string
	Artist   *artist
	Year     int
	Genre    string
	Created  time.Time
	MBID     string
	Songs    []*song
	// encode is the format this album is encoded to when ffmpeg exists
	// ("flac", "mp3" or "" for WAV).
	encode string
}

type song struct {
	ID, Title string
	Album     *album
	Track     int
	Disc      int
	Frames    int64
	Kind      audioKind
	Freq      float64
	// GaplessIndex is the 0-based position on the Gapless Suite.
	GaplessIndex int
	ISRC         []string
	MBID         string
	Lyrics       *lyricsDef

	// Filled in by generation.
	Suffix      string
	ContentType string
	File        string // absolute path of the served file
	Size        int64
	BitRate     int
}

// DurationSeconds is the whole-second duration Subsonic reports.
func (s *song) DurationSeconds() int { return int(s.Frames / SampleRate) }

type lyricsDef struct {
	Lang   string
	Synced bool
	Cues   bool // word cues available with enhanced=true
	Lines  []lyricLine
}

type lyricLine struct {
	Start, End int // ms
	Text       string
	Words      []cueWord
}

type cueWord struct {
	Start, End         int // ms
	Text               string
	ByteStart, ByteEnd int // byte offsets in the line text, end exclusive
}

type playlist struct {
	ID, Name, Comment string
	Owner             string // empty: the login's user
	Created           time.Time
	Entries           []*song
}

type library struct {
	artists   []*artist
	albums    []*album
	songs     []*song
	playlists []*playlist

	artistByID   map[string]*artist
	albumByID    map[string]*album
	songByID     map[string]*song
	playlistByID map[string]*playlist

	gapless *album
	sweep   *song
}

var baseTime = time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

// longTitle is about 350 bytes of plain English words.
const longTitle = "This Is An Extremely Long Track Title Written Only To Check How A Player " +
	"Handles Text That Keeps Going Well Past Any Reasonable Width For A Single Line, " +
	"So That It Has To Wrap, Scroll Or Be Cut Off With An Ellipsis Somewhere Sensible, " +
	"And Then It Simply Carries On For A While Longer With More Plain Words Just To Be " +
	"Quite Sure That Nothing Breaks"

func buildLibrary() *library {
	lib := &library{
		artistByID:   map[string]*artist{},
		albumByID:    map[string]*album{},
		songByID:     map[string]*song{},
		playlistByID: map[string]*playlist{},
	}
	addArtist := func(name string) *artist {
		a := &artist{ID: fmt.Sprintf("ar-%d", len(lib.artists)+1), Name: name}
		lib.artists = append(lib.artists, a)
		lib.artistByID[a.ID] = a
		return a
	}
	addAlbum := func(ar *artist, name string, year int, genre string) *album {
		n := len(lib.albums) + 1
		al := &album{ID: fmt.Sprintf("al-%d", n), Name: name, Artist: ar, Year: year, Genre: genre,
			Created: baseTime.Add(time.Duration(n) * 36 * time.Hour)}
		lib.albums = append(lib.albums, al)
		lib.albumByID[al.ID] = al
		ar.albums = append(ar.albums, al)
		return al
	}
	addSong := func(al *album, title string, seconds int, freq float64) *song {
		s := &song{ID: fmt.Sprintf("tr-%04d", len(lib.songs)+1), Title: title, Album: al,
			Track: len(al.Songs) + 1, Disc: 1, Frames: int64(seconds) * SampleRate, Kind: audioTone, Freq: freq}
		al.Songs = append(al.Songs, s)
		lib.songs = append(lib.songs, s)
		lib.songByID[s.ID] = s
		return s
	}

	fixtures := addArtist("The Fixtures")
	unit := addArtist("Instrumental Unit")
	tokyo := addArtist("東京サンプル")
	ondine := addArtist("Ondine Partials")
	null := addArtist("Null Choir")
	qex := addArtist("Q. Example")

	// 1. Sample Data
	sample := addAlbum(fixtures, "Sample Data", 2019, "Electronic")
	sample.MBID = "a1b2c3d4-0000-4000-8000-000000000001"
	t1 := addSong(sample, "Bracket Weather", 26, 330)
	t1.ISRC = []string{"XX0000000001"}
	t1.MBID = "f0e1d2c3-0000-4000-8000-000000000101"
	t1.Lyrics = englishLyrics(26, true, []string{
		"paper lanterns count the hallway",
		"a kettle hums in borrowed blue",
		"seven buttons on a quiet coat",
		"the stairs remember every step",
		"we fold the map along the river",
		"a pocket full of tidy echoes",
		"goodnight to the test pattern",
	})
	t2 := addSong(sample, "Calibrated Morning", 29, 392)
	t2.ISRC = []string{"XX0000000002", "XX0000000003"}
	t2.Lyrics = englishLyrics(29, true, []string{
		"the toaster sings a minor scale",
		"socks agree on nothing new",
		"a pigeon reads the bus timetable",
		"clouds rehearse their little shapes",
		"we count to four and start again",
		"the window hums a borrowed tune",
		"a spoon is tapping out the time",
		"and morning files its paperwork",
	})
	t3 := addSong(sample, "Placeholder Garden", 24, 440)
	t3.Lyrics = englishLyrics(24, true, []string{
		"lorem flowers in a tidy row",
		"the hedge is made of sample text",
		"a gnome holds up a question mark",
		"watering cans in perfect sync",
		"the gate swings on a dotted line",
		"and every leaf is labelled green",
	})
	t4 := addSong(sample, "Dummy Variable", 22, 494)
	t4.Lyrics = englishLyrics(22, false, []string{
		"x is waiting by the door",
		"y has gone to fetch the milk",
		"zero sits upon the stair",
		"one and one are holding hands",
		"the function hums and then returns",
		"null is all that we have left",
	})

	// 2. Long Titles
	long := addAlbum(unit, "Long Titles", 2020, "Ambient")
	lt := addSong(long, longTitle, 12, 262)
	lt.Lyrics = &lyricsDef{Lang: "eng", Lines: []lyricLine{
		{Text: "these words have no timing at all"},
		{Text: "they simply sit here one by one"},
		{Text: "read them at whatever pace you like"},
	}}
	addSong(long, "Untitled Hum", 10, 277)

	// 3. Japanese album
	jp := addAlbum(tokyo, "夜明けの試験信号", 2022, "J-Test")
	j1 := addSong(jp, "第一信号", 18, 349)
	j1.Lyrics = japaneseLyrics(18, [][]string{
		{"朝", "の", "信号", "が", "窓", "を", "叩く"},
		{"小さな", "音", "は", "どこ", "へ", "行く"},
		{"白い", "線", "が", "空", "に", "伸びる"},
		{"試験", "は", "まだ", "終わら", "ない"},
	})
	j2 := addSong(jp, "朝の周波数", 16, 370)
	j2.Lyrics = &lyricsDef{Lang: "jpn", Lines: []lyricLine{
		{Text: "時計の針がゆっくり回る"},
		{Text: "誰もいない駅で待っている"},
	}}
	addSong(jp, "静かな試験", 14, 415)

	// 4. Gapless Suite
	gap := addAlbum(unit, "Gapless Suite", 2021, "Test Signal")
	gap.encode = "flac"
	for i := 0; i < gaplessTracks; i++ {
		s := addSong(gap, fmt.Sprintf("Movement %d", i+1), 2, 0)
		s.Kind = audioGapless
		s.GaplessIndex = i
		s.Frames = GaplessFrames
	}
	lib.gapless = gap

	// 5. Filler albums
	fillerArtists := []*artist{ondine, null, qex}
	genres := []string{"Ambient", "Drone", "Chiptune", "Minimal"}
	adjectives := []string{"Quiet", "Low", "Tidy", "Pale", "Round", "Thin", "Soft", "Warm", "Square", "Brief", "Hollow", "Even"}
	nouns := []string{"Partial", "Hum", "Study", "Signal", "Murmur", "Pattern", "Drift", "Figure", "Interval"}
	k := 0
	for i := 1; i <= 12; i++ {
		al := addAlbum(fillerArtists[(i-1)%3], fmt.Sprintf("Filler Album %d", i), 2000+i*2, genres[i%len(genres)])
		if i == 1 {
			al.encode = "mp3"
		}
		n := 2 + i%2
		for j := 0; j < n; j++ {
			title := adjectives[k%len(adjectives)] + " " + nouns[(k*5)%len(nouns)]
			addSong(al, title, 5+k%4, 220*math.Pow(2, float64(k%24)/12))
			k++
		}
	}

	// 6. Test Tones: a sine sweep, low to high
	tones := addAlbum(unit, "Test Tones", 2022, "Test Signal")
	sw := addSong(tones, "Sweep", SweepSecs, 0)
	sw.Kind = audioSweep
	lib.sweep = sw

	// Playlists
	addPlaylist := func(name, comment string, entries []*song) {
		p := &playlist{ID: fmt.Sprintf("pl-%d", len(lib.playlists)+1), Name: name, Comment: comment,
			Created: baseTime.Add(time.Duration(len(lib.playlists)+40) * 24 * time.Hour), Entries: entries}
		lib.playlists = append(lib.playlists, p)
		lib.playlistByID[p.ID] = p
	}
	byID := func(ids ...string) []*song {
		var out []*song
		for _, id := range ids {
			out = append(out, lib.songByID[id])
		}
		return out
	}
	addPlaylist("Test Mix", "Ten songs from across the library, one of them twice",
		byID("tr-0001", "tr-0005", "tr-0007", "tr-0012", "tr-0250", "tr-0003", "tr-0255", "tr-0001", "tr-0008", "tr-0270"))
	longList := append([]*song{}, gap.Songs...)
	longList = append(longList, byID("tr-0002", "tr-0009", "tr-0260")...)
	addPlaylist("Long Playlist", "The whole Gapless Suite plus a few others", longList)
	addPlaylist("Empty Playlist", "", nil)
	// a long list for scrolling: the whole library five times over
	var huge []*song
	for range 5 {
		huge = append(huge, lib.songs...)
	}
	addPlaylist("Everything Five Times", "Every song in the library, five times over", huge)
	return lib
}

// lineStarts returns n start times (ms) beginning at 1 s, alternating 3 s and
// 4 s apart.
func lineStarts(n int) []int {
	starts := make([]int, n)
	t := 1000
	for i := range starts {
		starts[i] = t
		if i%2 == 0 {
			t += 3000
		} else {
			t += 4000
		}
	}
	return starts
}

// breakLine is the index of the line followed by an instrumental break (or
// the second-to-last line when there are fewer lines): its end comes 1.2 s
// after its start, so the gap to the next line is >= 1.8 s.
const breakLine = 3

func timedLines(seconds int, texts []string, words [][]string, sep string) []lyricLine {
	starts := lineStarts(len(texts))
	brk := min(breakLine, len(texts)-2)
	lines := make([]lyricLine, len(texts))
	for i, text := range texts {
		start := starts[i]
		var end int
		switch {
		case i == brk:
			end = start + 1200
		case i+1 < len(texts):
			end = starts[i+1] - 300
		default:
			end = min(start+3000, seconds*1000-500)
		}
		lines[i] = lyricLine{Start: start, End: end, Text: text, Words: wordCues(start, end, words[i], sep)}
	}
	return lines
}

// wordCues spreads a line's time over its words in proportion to their
// length in runes and records each word's byte range in the joined line.
func wordCues(start, end int, words []string, sep string) []cueWord {
	total := 0
	for _, w := range words {
		total += len([]rune(w))
	}
	cues := make([]cueWord, len(words))
	pos, acc := 0, 0
	for i, w := range words {
		ws := start + (end-start)*acc/total
		acc += len([]rune(w))
		we := start + (end-start)*acc/total
		cues[i] = cueWord{Start: ws, End: we, Text: w, ByteStart: pos, ByteEnd: pos + len(w)}
		pos += len(w) + len(sep)
	}
	return cues
}

func englishLyrics(seconds int, cues bool, texts []string) *lyricsDef {
	words := make([][]string, len(texts))
	for i, t := range texts {
		words[i] = strings.Fields(t)
	}
	return &lyricsDef{Lang: "eng", Synced: true, Cues: cues, Lines: timedLines(seconds, texts, words, " ")}
}

func japaneseLyrics(seconds int, words [][]string) *lyricsDef {
	texts := make([]string, len(words))
	for i, w := range words {
		texts[i] = strings.Join(w, "")
	}
	return &lyricsDef{Lang: "jpn", Synced: true, Cues: true, Lines: timedLines(seconds, texts, words, "")}
}
