package core

import (
	"context"
	"time"

	ms "goobkit/mediasource"
	"goobmusic/internal/queue"
	"goobmusic/internal/subsonic"
)

// Track turns a song into the contract's track.
func Track(s subsonic.Song, duration float64) ms.Track {
	if duration <= 0 {
		duration = s.Duration
	}
	t := ms.Track{ID: s.ID, Title: s.Title, Artist: s.Artist, Album: s.Album, AlbumArtist: s.AlbumArtist,
		TrackNumber: s.Track, DiscNumber: s.Disc, Year: s.Year}
	if duration > 0 { // unknown stays null: a consumer must not clamp the position to 0
		d := duration
		t.Duration = &d
	}
	if s.CoverArt != "" {
		t.Artwork = &ms.ArtworkRef{ID: s.CoverArt, Mime: "image/jpeg"}
	}
	ext := map[string]string{}
	if len(s.ISRC) > 0 && s.ISRC[0] != "" {
		ext["isrc"] = s.ISRC[0]
	}
	if s.MBID != "" {
		ext["musicbrainz"] = s.MBID
	}
	if len(ext) > 0 {
		t.External = ext
	}
	return t
}

// NowPlaying is what the window shows of the player.
type NowPlaying struct {
	Playback   string         `json:"playback"` // playing, paused, stopped, buffering
	Song       *subsonic.Song `json:"song"`
	UID        uint64         `json:"uid"`
	Index      int            `json:"index"`
	Position   float64        `json:"position"`
	PositionAt int64          `json:"positionAt"` // Unix ms; the window runs the clock as consumers do
	Duration   float64        `json:"duration"`
	Rate       float64        `json:"rate"`
	Volume     float64        `json:"volume"`
	Shuffle    bool           `json:"shuffle"`
	Repeat     string         `json:"repeat"`
	CanNext    bool           `json:"canNext"`
	CanPrev    bool           `json:"canPrevious"`
	// Problem is set while playback is stopped because songs couldn't be played (a short sentence to show).
	Problem string `json:"problem"`
}

// NowPlaying is the player's state.
func (c *Core) NowPlaying() NowPlaying {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nowPlayingLocked()
}

func (c *Core) nowPlayingLocked() NowPlaying {
	s := c.p.Status()
	np := NowPlaying{Playback: ms.Stopped, Index: c.q.Index(), Rate: s.Rate, Volume: s.Volume,
		Shuffle: c.q.Shuffle(), Repeat: c.q.Repeat(), PositionAt: s.PositionAt.UnixMilli(), Problem: c.problem}
	it, ok := c.q.Current()
	if !ok {
		return np
	}
	song := it.Song
	np.Song, np.UID = &song, it.UID
	np.Duration = song.Duration
	np.CanNext = c.q.NextIndex() >= 0
	np.CanPrev = true
	switch {
	case !s.Loaded || s.UID != it.UID:
		// chosen but not loaded (or still being opened)
		np.Playback = ms.Paused
		if c.loadedUID == it.UID && !s.Paused {
			np.Playback = ms.Buffering
		}
		np.Position = 0
		np.PositionAt = time.Now().UnixMilli()
	case s.Paused:
		np.Playback = ms.Paused
	case s.Buffering:
		np.Playback = ms.Buffering
	default:
		np.Playback = ms.Playing
	}
	if s.Loaded && s.UID == it.UID {
		np.Position = s.Position
		if s.Duration > 0 {
			np.Duration = s.Duration
		}
	}
	if np.Playback == ms.Paused || np.Playback == ms.Buffering {
		// an unmoving position: anchor it now. While the file opens, it is where it will start.
		np.Position = s.PositionNow(time.Now())
		if !s.Loaded || s.UID != it.UID {
			np.Position = c.resumeAt // nothing loaded: where Play will resume
			if c.loadedUID == it.UID {
				np.Position = c.loadStart
			}
		}
		np.PositionAt = time.Now().UnixMilli()
	}
	return np
}

// contractState is the media source state.
func (c *Core) contractState() ms.State {
	c.mu.Lock()
	np := c.nowPlayingLocked()
	last := c.lastActive
	var liked bool
	if np.Song != nil {
		liked = c.likedLocked(*np.Song)
	}
	c.mu.Unlock()
	lat := 0.0 // mpv's time-pos already is what is heard (it accounts for audio still in the output)
	st := ms.State{Playback: np.Playback, Position: np.Position, PositionAt: np.PositionAt, Rate: np.Rate,
		OutputLatency: &lat, Shuffle: &np.Shuffle, Repeat: np.Repeat, Volume: &np.Volume, LastActive: last.UnixMilli()}
	if np.Rate == 0 {
		st.Rate = 1
	}
	if np.Song != nil {
		t := Track(*np.Song, np.Duration)
		t.Liked = &liked // known for every song: the server sends `starred` with each, and changes made here win
		st.Track = &t
		st.Can = ms.Can{Play: np.Playback != ms.Playing, Pause: np.Playback == ms.Playing || np.Playback == ms.Buffering,
			Next: np.CanNext, Previous: true, Seek: np.Duration > 0}
	}
	if last.IsZero() {
		st.LastActive = 0
	}
	return st
}

// publishState tells the window and the consumers about the player.
func (c *Core) publishState() {
	c.changed("state")
	if src := c.source(); src != nil {
		src.PublishState(c.contractState())
		c.kickLevels()
	}
}

// QueueView is the queue as the window shows it.
type QueueView struct {
	Revision int64        `json:"revision"`
	Index    int          `json:"index"`
	Items    []queue.Item `json:"items"`
	Shuffle  bool         `json:"shuffle"`
	Repeat   string       `json:"repeat"`
	// Origin is the album, playlist or artist the queue was started from, while the song playing is one of its
	// songs; null when unknown.
	Origin *Origin `json:"origin"`
}

// QueueLength is how many songs the queue holds.
func (c *Core) QueueLength() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.q.Len()
}

// Queue is the whole queue.
func (c *Core) Queue() QueueView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return QueueView{Revision: c.q.Revision(), Index: c.q.Index(), Items: c.q.Items(), Shuffle: c.q.Shuffle(), Repeat: c.q.Repeat(), Origin: c.origin}
}

func (c *Core) contractQueue() ms.QueueSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	items := c.q.Items()
	snap := ms.QueueSnapshot{Revision: c.q.Revision(), Items: make([]ms.Track, len(items))}
	for i, it := range items {
		snap.Items[i] = Track(it.Song, 0)
	}
	if i := c.q.Index(); i >= 0 {
		snap.Current = &i
	}
	return snap
}

func (c *Core) publishQueue() {
	if src := c.source(); src != nil {
		src.PublishQueue(c.contractQueue())
	}
}

// --- lyrics ---

// LyricsView is what the window shows: the contract's lyrics for the current item.
type LyricsView struct {
	UID     uint64     `json:"uid"`
	Loading bool       `json:"loading"`
	Lyrics  *ms.Lyrics `json:"lyrics"`
	// Unavailable: they couldn't be fetched (the server unreachable or failing); Lyrics is nil.
	Unavailable bool `json:"unavailable"`
}

// Lyrics are the current item's lyrics.
func (c *Core) Lyrics() LyricsView {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.q.Current()
	if !ok {
		return LyricsView{}
	}
	l, have := c.lyrics[it.Song.ID]
	if !have {
		if c.lyricsMissed == it.UID {
			return LyricsView{UID: it.UID, Unavailable: true}
		}
		return LyricsView{UID: it.UID, Loading: true}
	}
	cl := contractLyrics(it.Song.ID, l)
	return LyricsView{UID: it.UID, Lyrics: &cl}
}

func contractLyrics(songID string, l *subsonic.Lyrics) ms.Lyrics {
	out := ms.Lyrics{TrackID: songID, Lines: []ms.LyricLine{}}
	if l == nil {
		return out
	}
	out.Synced = l.Synced
	for _, ln := range l.Lines {
		o := ms.LyricLine{T: ln.Start, End: ln.End, Text: ln.Text}
		for _, w := range ln.Words {
			o.Words = append(o.Words, ms.Word{T: w.Start, End: w.End, Text: w.Text})
		}
		out.Lines = append(out.Lines, o)
	}
	return out
}

// loadLyrics publishes the current item's lyrics: at once from memory, else empty first and the server's when
// they arrive.
func (c *Core) loadLyrics() {
	c.mu.Lock()
	it, ok := c.q.Current()
	if !ok {
		c.lyricsFor = 0
		c.mu.Unlock()
		c.changed("lyrics")
		return
	}
	if c.lyricsFor == it.UID {
		c.mu.Unlock()
		return
	}
	c.lyricsFor = it.UID
	l, have := c.lyrics[it.Song.ID]
	cl := c.client
	c.mu.Unlock()
	c.changed("lyrics")
	if have {
		c.publishLyrics(contractLyrics(it.Song.ID, l))
		return
	}
	if c.opts.Offline != nil { // kept with a downloaded song
		if l, ok := c.opts.Offline.Lyrics(it.Song.ID); ok {
			c.mu.Lock()
			c.lyrics[it.Song.ID] = l
			c.mu.Unlock()
			c.changed("lyrics")
			c.publishLyrics(contractLyrics(it.Song.ID, l))
			return
		}
	}
	c.publishLyrics(contractLyrics(it.Song.ID, nil)) // the track changed: none yet
	if cl == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		l, err := cl.Lyrics(ctx, it.Song)
		c.NetResult(err)
		if err != nil {
			c.opts.Logf("lyrics: %v", err)
			// none to show now (the window stops "looking"); not cached: asked again when the song plays next
			c.mu.Lock()
			c.lyricsMissed = it.UID
			still := c.lyricsFor == it.UID
			c.mu.Unlock()
			if still {
				c.changed("lyrics")
			}
			return
		}
		c.mu.Lock()
		if len(c.lyrics) > 500 {
			c.lyrics = map[string]*subsonic.Lyrics{}
		}
		c.lyrics[it.Song.ID] = l
		still := c.lyricsFor == it.UID
		c.mu.Unlock()
		if still {
			c.changed("lyrics")
			c.publishLyrics(contractLyrics(it.Song.ID, l))
		}
	}()
}

func (c *Core) publishLyrics(l ms.Lyrics) {
	if src := c.source(); src != nil {
		src.PublishLyrics(l)
	}
}

func (c *Core) publishAll() {
	c.publishQueue()
	c.publishState()
	c.mu.Lock()
	it, ok := c.q.Current()
	l := c.lyrics[it.Song.ID]
	c.mu.Unlock()
	if ok {
		c.publishLyrics(contractLyrics(it.Song.ID, l))
	} else {
		c.publishLyrics(ms.Lyrics{Lines: []ms.LyricLine{}})
	}
}

// --- scrobbling ---

type listening struct {
	seq       uint64 // the play instance (a repeated song is a new one)
	listened  float64
	started   time.Time
	nowSent   bool
	submitted bool
}

// countListening adds time actually playing; reports "now playing" once and the play after half the song or
// 4 minutes (songs over 30 s), as Last.fm counts: to the server (which may pass it on) if its switch is on, and to
// Options.Plays (ListenBrainz, Last.fm directly) when that is active. Both hear of the same plays, by this one rule.
func (c *Core) countListening(dt time.Duration) {
	var plays PlayReporter
	if b := c.plays.Load(); b != nil && b.r != nil && b.r.Active() {
		plays = b.r
	}
	s := c.p.Status()
	c.mu.Lock()
	it, ok := c.q.Current()
	cl := c.client
	toServer := c.scrobble
	if !ok || cl == nil || !(toServer || plays != nil) || dt > 2*time.Second {
		c.mu.Unlock()
		return
	}
	if c.listen.seq != c.playSeq {
		c.listen = listening{seq: c.playSeq}
	}
	if !s.Loaded || s.UID != it.UID || s.Paused || s.Buffering {
		c.mu.Unlock()
		return
	}
	if c.listen.listened == 0 {
		c.listen.started = time.Now().Add(-dt)
	}
	c.listen.listened += dt.Seconds()
	sendNow := !c.listen.nowSent
	c.listen.nowSent = true
	need := min(max(it.Song.Duration, 31)/2, 240)
	submit := !c.listen.submitted && it.Song.Duration > 30 && c.listen.listened >= need
	if submit {
		c.listen.submitted = true
	}
	started := c.listen.started
	online, off := c.online, c.opts.Offline
	c.mu.Unlock()
	if plays != nil {
		if sendNow {
			go plays.NowPlaying(it.Song)
		}
		if submit {
			go plays.Listened(it.Song, started)
		}
	}
	if !toServer {
		return
	}
	if sendNow && online {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			c.NetResult(cl.Scrobble(ctx, it.Song.ID, false, time.Now()))
		}()
	}
	if submit {
		go func() {
			if !online && off != nil {
				off.QueueScrobble(cl.Auth(), it.Song.ID, started) // sent when the server answers again
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := cl.Scrobble(ctx, it.Song.ID, true, started)
			c.NetResult(err)
			if err != nil {
				c.opts.Logf("scrobble: %v", err)
				if !subsonic.IsInvalidItem(err) && off != nil { // no answer, the login refused, a 5xx: kept for later
					off.QueueScrobble(cl.Auth(), it.Song.ID, started)
				}
			}
		}()
	}
}
