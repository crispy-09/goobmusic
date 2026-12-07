package core

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	ms "goobkit/mediasource"
	"goobmusic/internal/player"
	"goobmusic/internal/subsonic"
)

// Capabilities are everything the core can do (sound levels where the player can measure them); `show` is added
// when the app has a window to bring forward (Options.ShowWindow).
var Capabilities = func() []string {
	caps := []string{ms.CapPlay, ms.CapPause, ms.CapNext, ms.CapPrevious, ms.CapSeek, ms.CapQueue, ms.CapLyrics,
		ms.CapArtwork, ms.CapPlayItems, ms.CapShuffle, ms.CapRepeat, ms.CapVolume, ms.CapRate, ms.CapLike, ms.CapQueueEdit}
	if player.LevelsSupported {
		caps = append(caps, ms.CapLevels)
	}
	return caps
}()

// SourceOptions override how the source serves (tests: a folder and a checker for unsigned builds).
type SourceOptions struct {
	Folder    string
	Checker   ms.Checker
	Consumers map[string]string
}

// StartSource serves GoobMusic as a media source. On failure the reason is kept for the settings (SourceProblem).
func (c *Core) StartSource(o SourceOptions) error {
	c.srcMu.Lock()
	defer c.srcMu.Unlock()
	if !devBuild {
		o.Checker = nil // a release build always checks signatures
	}
	c.mu.Lock()
	if c.src != nil {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	caps := Capabilities
	if c.opts.ShowWindow != nil {
		caps = append(append([]string{}, caps...), ms.CapShow)
	}
	src, err := ms.Serve(ms.Config{ID: SourceID, Name: "GoobMusic", Kind: ms.KindLibrary, Capabilities: caps,
		Handler: handler{c}, Folder: o.Folder, Checker: o.Checker, Consumers: o.Consumers, Logf: c.opts.Logf,
		LevelsListening: c.levelsListening,
		ConsumersChanged: func(list []ms.ConsumerInfo) {
			c.mu.Lock()
			c.consumers = list
			c.mu.Unlock()
			c.changed("consumers")
		}})
	c.mu.Lock()
	c.src, c.srcErr = src, err
	c.mu.Unlock()
	c.changed("consumers")
	if err != nil {
		return err
	}
	c.applyLevels() // a consumer may have subscribed before the source was recorded
	c.publishAll()
	return nil
}

// StopSource stops serving: consumers see GoobMusic go.
func (c *Core) StopSource() {
	c.srcMu.Lock()
	defer c.srcMu.Unlock()
	c.mu.Lock()
	src := c.src
	c.src, c.srcErr, c.consumers = nil, nil, nil
	c.levelsWanted = false
	c.mu.Unlock()
	if src != nil {
		src.Close()
	}
	c.applyLevels() // nobody can listen any more: the analysis leaves the filter chain (and a late call can't bring it back)
	c.changed("consumers")
}

func (c *Core) source() *ms.Source {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.src
}

// SourceStatus is what the settings show.
type SourceStatus struct {
	Serving   bool              `json:"serving"`
	Problem   string            `json:"problem"`
	Consumers []ms.ConsumerInfo `json:"consumers"`
}

// SourceStatus says whether GoobMusic is being shown, where, and if not, why.
func (c *Core) SourceStatus() SourceStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := SourceStatus{Serving: c.src != nil, Consumers: c.consumers}
	if c.srcErr != nil {
		st.Problem = c.srcErr.Error()
	}
	if st.Consumers == nil {
		st.Consumers = []ms.ConsumerInfo{}
	}
	return st
}

// handler carries out consumers' commands.
type handler struct{ c *Core }

func (h handler) Command(ctx context.Context, cmd ms.Command) (map[string]any, error) {
	c := h.c
	switch cmd.Type {
	case "play":
		c.Play()
	case "pause":
		c.Pause()
	case "togglePlay":
		c.TogglePlay()
	case "next":
		c.Next() // at the end of the queue (repeat off) nothing changes, as with the window's button; can.next says so
	case "previous":
		c.Previous()
	case "seek":
		c.Seek(cmd.Position)
	case "setShuffle":
		c.SetShuffle(cmd.On)
	case "setRepeat":
		c.SetRepeat(cmd.Mode)
	case "setVolume":
		c.SetVolume(cmd.Volume)
	case "setRate":
		c.SetRate(cmd.Rate)
	case "playQueueItem":
		return nil, c.playQueueItem(cmd.Index, cmd.ItemID)
	case "setLiked":
		return nil, c.setLikedCommand(cmd.Liked, cmd.TrackID)
	case "moveQueueItem":
		return nil, c.editQueueItem(cmd.Index, cmd.ItemID, func(uid uint64) error { return c.MoveItem(uid, cmd.To) }, cmd.To)
	case "removeQueueItem":
		return nil, c.editQueueItem(cmd.Index, cmd.ItemID, c.RemoveItem, -1)
	case "clearQueue":
		c.ClearUpcoming()
	case "show":
		if c.opts.ShowWindow == nil {
			return nil, ms.Errorf(ms.CodeUnsupported, "Not supported")
		}
		c.opts.ShowWindow(cmd.Toggle)
	case "playItems":
		r, err := c.PlayItems(ctx, *cmd.PlayItems)
		if err != nil {
			return nil, err
		}
		return ms.PlayItemsReply(r), nil
	default:
		return nil, ms.Errorf(ms.CodeUnsupported, "Not supported")
	}
	return nil, nil
}

// playQueueItem plays the item at index if it still is itemID; else `stale`.
func (c *Core) playQueueItem(index int, itemID string) error {
	c.mu.Lock()
	it, ok := c.q.At(index)
	if !ok || it.Song.ID != itemID {
		c.mu.Unlock()
		return ms.Errorf(ms.CodeStale, "The queue has changed")
	}
	c.q.Jump(index)
	c.freshLocked()
	c.loadLocked(0, false)
	c.mu.Unlock()
	c.trackChanged()
	return nil
}

// setLikedCommand likes or unlikes the song playing; with trackID, only if that is still the song playing.
func (c *Core) setLikedCommand(liked bool, trackID string) error {
	c.mu.Lock()
	it, ok := c.q.Current()
	c.mu.Unlock()
	if !ok {
		return ms.Errorf(ms.CodeInvalid, "Nothing is playing")
	}
	if trackID != "" && it.Song.ID != trackID {
		return ms.Errorf(ms.CodeStale, "The song has changed")
	}
	if _, err := c.SetLiked(it.Song.ID, liked); err != nil {
		if errors.Is(err, errSignedOut) {
			return ms.Errorf(ms.CodeNotFound, "GoobMusic isn't signed in to a server")
		}
		return ms.Errorf(ms.CodeInternal, err.Error())
	}
	return nil
}

// editQueueItem runs edit on the item at index if it still is itemID (`stale` if not; `invalid` for a `to`
// outside the queue). The window's own edits do the work, by the item's uid.
func (c *Core) editQueueItem(index int, itemID string, edit func(uid uint64) error, to int) error {
	c.mu.Lock()
	it, ok := c.q.At(index)
	n := c.q.Len()
	c.mu.Unlock()
	if !ok || it.Song.ID != itemID {
		return ms.Errorf(ms.CodeStale, "The queue has changed")
	}
	if to != -1 && (to < 0 || to >= n) {
		return ms.Errorf(ms.CodeInvalid, "That place isn't in the queue")
	}
	if err := edit(it.UID); err != nil {
		return ms.Errorf(ms.CodeStale, "The queue has changed")
	}
	return nil
}

// Artwork fetches cover art from the server and fits it into maxSize pixels and the contract's 512 KB. Fitted
// pictures are kept (per cover and size) so several consumers asking for the same cover cost one fetch.
// Artwork is the cover with that id, at most maxSize pixels (600 when 0), as consumers get it: from the art cache,
// the downloads or the server. Also used for MPRIS on Linux.
func (c *Core) Artwork(ctx context.Context, id string, maxSize int) (*ms.Artwork, error) {
	return handler{c}.Artwork(ctx, id, maxSize)
}

func (h handler) Artwork(ctx context.Context, id string, maxSize int) (*ms.Artwork, error) {
	c := h.c
	cl := c.Client()
	if cl == nil {
		return nil, ms.Errorf(ms.CodeNotFound, "Not signed in")
	}
	if maxSize <= 0 || maxSize > 1200 {
		maxSize = 600
	}
	key := id + "\n" + strconv.Itoa(maxSize)
	if a, ok := c.art.get(key); ok {
		return a, nil
	}
	var data []byte
	var mime string
	var err error
	if kept, ok := c.keptCover(id); ok && maxSize <= 600 {
		data, mime = kept, http.DetectContentType(kept) // kept with a download: shown with the server unreachable
	} else {
		data, mime, err = cl.Cover(ctx, id, maxSize)
		c.NetResult(err)
		if err != nil && subsonic.IsUnreachable(err) {
			if kept, ok := c.keptCover(id); ok {
				data, mime, err = kept, http.DetectContentType(kept), nil
			}
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ms.Errorf(ms.CodeNotFound, "No such artwork")
	}
	a, err := FitArtwork(ctx, data, mime, maxSize)
	if err != nil {
		return nil, err
	}
	c.art.put(key, a)
	return a, nil
}

// keptCover is a cover kept with downloads.
func (c *Core) keptCover(id string) ([]byte, bool) {
	if c.opts.Offline == nil {
		return nil, false
	}
	return c.opts.Offline.Cover(id)
}

// artCache keeps fitted artwork, the least recently used going first beyond 8 MB.
type artCache struct {
	mu    sync.Mutex
	items map[string]*artItem
	bytes int
}

type artItem struct {
	a    *ms.Artwork
	used time.Time
}

func (ac *artCache) get(k string) (*ms.Artwork, bool) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	it, ok := ac.items[k]
	if !ok {
		return nil, false
	}
	it.used = time.Now()
	return it.a, true
}

func (ac *artCache) put(k string, a *ms.Artwork) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	if ac.items == nil {
		ac.items = map[string]*artItem{}
	}
	if old, ok := ac.items[k]; ok {
		ac.bytes -= len(old.a.Data)
	}
	ac.items[k] = &artItem{a: a, used: time.Now()}
	ac.bytes += len(a.Data)
	for ac.bytes > 8<<20 && len(ac.items) > 1 {
		var oldK string
		var oldT time.Time
		for k2, v := range ac.items {
			if k2 != k && (oldK == "" || v.used.Before(oldT)) {
				oldK, oldT = k2, v.used
			}
		}
		ac.bytes -= len(ac.items[oldK].a.Data)
		delete(ac.items, oldK)
	}
}

// FitArtwork scales an image down to maxSize pixels on its longer side and re-encodes it as JPEG until it is at
// most 512 KB. An image that already fits is passed on as it is. The full-size picture is scaled once; later
// steps work on the small copy, and ctx is checked between them.
func FitArtwork(ctx context.Context, data []byte, mime string, maxSize int) (*ms.Artwork, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ms.Errorf(ms.CodeNotFound, "The artwork couldn't be read")
	}
	if cfg.Width <= maxSize && cfg.Height <= maxSize && len(data) <= ms.MaxArtworkBytes && (mime == "image/jpeg" || mime == "image/png") {
		return &ms.Artwork{Mime: mime, Width: cfg.Width, Height: cfg.Height, Data: data}, nil
	}
	if cfg.Width*cfg.Height > 40_000_000 {
		return nil, ms.Errorf(ms.CodeNotFound, "The artwork is too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ms.Errorf(ms.CodeNotFound, "The artwork couldn't be read")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	work := scale(img, maxSize)
	size := maxSize
	for quality := 88; ; {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var buf bytes.Buffer
		jpeg.Encode(&buf, work, &jpeg.Options{Quality: quality})
		if buf.Len() <= ms.MaxArtworkBytes {
			b := work.Bounds()
			return &ms.Artwork{Mime: "image/jpeg", Width: b.Dx(), Height: b.Dy(), Data: buf.Bytes()}, nil
		}
		if quality > 60 {
			quality -= 14
		} else {
			size = size * 3 / 4
			if size < 32 {
				return nil, ms.Errorf(ms.CodeInternal, "The artwork couldn't be made small enough")
			}
			work = scale(work, size)
		}
	}
}

// scale fits img into size×size by averaging the source pixels under each target pixel. JPEG (YCbCr) and RGBA
// pictures are read directly; others through the generic interface.
func scale(img image.Image, size int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= size && h <= size {
		if r, ok := img.(*image.RGBA); ok {
			return r
		}
		size = max(w, h)
	}
	f := math.Max(float64(w), float64(h)) / float64(size)
	nw, nh := max(1, int(float64(w)/f)), max(1, int(float64(h)/f))
	px := pixelReader(img)
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+int(float64(y)*f), b.Min.Y+max(int(float64(y+1)*f), int(float64(y)*f)+1)
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+int(float64(x)*f), b.Min.X+max(int(float64(x+1)*f), int(float64(x)*f)+1)
			var r, g, bl, a, n uint32
			for sy := y0; sy < min(y1, b.Max.Y); sy++ {
				for sx := x0; sx < min(x1, b.Max.X); sx++ {
					cr, cg, cb, ca := px(sx, sy)
					r, g, bl, a, n = r+cr, g+cg, bl+cb, a+ca, n+1
				}
			}
			if n == 0 {
				continue
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return out
}

// pixelReader returns 8-bit RGBA for a pixel, with fast paths for the types decoders produce.
func pixelReader(img image.Image) func(x, y int) (r, g, b, a uint32) {
	switch m := img.(type) {
	case *image.YCbCr:
		return func(x, y int) (uint32, uint32, uint32, uint32) {
			yi, ci := m.YOffset(x, y), m.COffset(x, y)
			r, g, b := color.YCbCrToRGB(m.Y[yi], m.Cb[ci], m.Cr[ci])
			return uint32(r), uint32(g), uint32(b), 255
		}
	case *image.RGBA:
		return func(x, y int) (uint32, uint32, uint32, uint32) {
			i := m.PixOffset(x, y)
			return uint32(m.Pix[i]), uint32(m.Pix[i+1]), uint32(m.Pix[i+2]), uint32(m.Pix[i+3])
		}
	case *image.NRGBA:
		return func(x, y int) (uint32, uint32, uint32, uint32) {
			i := m.PixOffset(x, y)
			a := uint32(m.Pix[i+3])
			return uint32(m.Pix[i]) * a / 255, uint32(m.Pix[i+1]) * a / 255, uint32(m.Pix[i+2]) * a / 255, a
		}
	case *image.Gray:
		return func(x, y int) (uint32, uint32, uint32, uint32) {
			v := uint32(m.Pix[m.PixOffset(x, y)])
			return v, v, v, 255
		}
	}
	return func(x, y int) (uint32, uint32, uint32, uint32) {
		r, g, b, a := img.At(x, y).RGBA()
		return r >> 8, g >> 8, b >> 8, a >> 8
	}
}

// --- hand-over ---

// lookup is one hand-over item's search: known once it finished, song nil when nothing matched.
type lookup struct {
	song  *subsonic.Song
	known bool
}

// PlayItems is the contract's hand-over: find each item in the library (by id when the items are ours, else by
// external ids, else by title, artist, album and duration), replace the queue with what was found, shuffle off,
// and start at the start item (or the next one found, or the last one before it). Playback starts as soon as the
// start item is found; items still being looked up then are added in their place when found. The reply comes once
// the start item is open and able to play (or failed to open).
func (c *Core) PlayItems(ctx context.Context, req ms.PlayItems) (ms.PlayItemsResult, error) {
	received := time.Now()
	cl := c.Client()
	if cl == nil {
		return ms.PlayItemsResult{}, ms.Errorf(ms.CodeNotFound, "GoobMusic isn't signed in to a server")
	}
	n := len(req.Items)
	results := make([]lookup, n)
	var mu sync.Mutex
	done := make([]chan struct{}, n)
	for i := range done {
		done[i] = make(chan struct{})
	}
	lookCtx, cancelLook := context.WithTimeout(context.Background(), 60*time.Second)
	sem := make(chan struct{}, 6)
	// the start item first, then the rest in order
	order := []int{req.Start}
	for i := 0; i < n; i++ {
		if i != req.Start {
			order = append(order, i)
		}
	}
	var wg sync.WaitGroup
	for _, i := range order {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer close(done[i])
			sem <- struct{}{}
			defer func() { <-sem }()
			s := c.findItem(lookCtx, cl, req.Items[i], req.OwnIDs)
			mu.Lock()
			results[i] = lookup{song: s, known: true}
			mu.Unlock()
		}(i)
	}
	all := make(chan struct{})
	go func() { wg.Wait(); close(all); cancelLook() }()

	// the start item; if it isn't in the library, the rest (a fallback is needed). Keep time for opening.
	budget, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()
	select {
	case <-done[req.Start]:
	case <-budget.Done():
	}
	mu.Lock()
	startFound := results[req.Start].song != nil
	mu.Unlock()
	if !startFound {
		select {
		case <-all:
		case <-budget.Done():
		}
	}
	if ctx.Err() != nil {
		return ms.PlayItemsResult{}, ctx.Err()
	}

	mu.Lock()
	snapshot := append([]lookup(nil), results...)
	mu.Unlock()
	var songs []subsonic.Song
	var idx []int // items index of each found song
	found, missing, pending := 0, 0, 0
	for i, r := range snapshot {
		switch {
		case !r.known:
			pending++
		case r.song == nil:
			missing++
		default:
			found++
			songs = append(songs, *r.song)
			idx = append(idx, i)
		}
	}
	if found == 0 {
		if pending > 0 {
			return ms.PlayItemsResult{}, ms.Errorf(ms.CodeBusy, "Still looking for these songs")
		}
		return ms.PlayItemsResult{}, ms.Errorf(ms.CodeNotFound, "None of these songs is in the library")
	}
	// where to start
	started, startAt := -1, 0
	for k, i := range idx {
		if i == req.Start {
			started, startAt = i, k
		}
	}
	position := req.Position
	if started < 0 {
		position = 0
		for k, i := range idx {
			if i > req.Start {
				started, startAt = i, k
				break
			}
		}
		if started < 0 {
			started, startAt = idx[len(idx)-1], len(idx)-1
		}
	} else if !req.Paused {
		// the old player kept playing while the song was looked up: catch up with it
		position += time.Since(received).Seconds()
	}
	if d := songs[startAt].Duration; d > 0 && position >= d {
		position = 0
	}
	c.mu.Lock()
	c.q.SetInOrder(songs, startAt)
	c.queueGen++
	c.setOriginLocked(nil, nil) // a hand-over has no known origin
	gen := c.queueGen
	uids := map[int]uint64{} // items index → queue uid, for placing late finds
	for k, it := range c.q.Items() {
		uids[idx[k]] = it.UID
	}
	startUID := uids[started]
	opened := make(chan error, 1)
	c.openWait[startUID] = opened
	c.freshLocked()
	c.loadLocked(position, req.Paused)
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
	if pending > 0 {
		go c.placeLate(gen, snapshot, done, &mu, results, uids)
	}
	// reply when the start item is open, within the request's deadline
	wait, cancelWait := context.WithTimeout(ctx, 14*time.Second-time.Since(received))
	defer cancelWait()
	var openErr error
	select {
	case openErr = <-opened:
	case <-wait.Done():
	}
	c.mu.Lock()
	delete(c.openWait, startUID)
	c.mu.Unlock()
	if openErr != nil {
		return ms.PlayItemsResult{}, ms.Errorf(ms.CodeInternal, "The song couldn't be played")
	}
	return ms.PlayItemsResult{Found: found, Missing: missing, Pending: pending, Started: started}, nil
}

// placeLate adds items found after playback started, in their hand-over order: after the nearest earlier item
// still in the queue, else before the nearest later one, else at the end. It gives up as soon as the queue is
// replaced (by the user or another hand-over).
func (c *Core) placeLate(gen uint64, snapshot []lookup, done []chan struct{}, mu *sync.Mutex, results []lookup, uids map[int]uint64) {
	for i, r := range snapshot {
		if r.known {
			continue
		}
		<-done[i]
		mu.Lock()
		s := results[i].song
		mu.Unlock()
		if s == nil {
			continue
		}
		c.mu.Lock()
		if c.queueGen != gen {
			c.mu.Unlock()
			return
		}
		at := -1
		for j := i - 1; j >= 0 && at < 0; j-- {
			if u, ok := uids[j]; ok {
				if k := c.q.IndexOf(u); k >= 0 {
					at = k + 1
				}
			}
		}
		for j := i + 1; j < len(snapshot) && at < 0; j++ {
			if u, ok := uids[j]; ok {
				if k := c.q.IndexOf(u); k >= 0 {
					at = k
				}
			}
		}
		if at < 0 {
			at = c.q.Len()
		}
		uids[i] = c.q.InsertAt(at, *s)
		c.followLocked()
		c.mu.Unlock()
		c.queueChanged()
	}
}

// findItem looks one hand-over item up in the library.
func (c *Core) findItem(ctx context.Context, cl *subsonic.Client, it ms.PlayItem, ownIDs bool) *subsonic.Song {
	if ownIDs && it.ID != "" {
		if s, err := cl.Song(ctx, it.ID); err == nil && s.ID != "" {
			return &s
		}
	}
	// the title as given, then without bracketed parts ("(Remastered)"), then the artist's songs
	queries := []string{it.Title}
	if plain := strings.TrimSpace(bracketed.ReplaceAllString(it.Title, "")); alnum(plain) != "" && plain != it.Title {
		queries = append(queries, plain)
	}
	if it.Artist != "" {
		queries = append(queries, it.Artist)
	}
	var best *subsonic.Song
	bestScore := 0
	for _, q := range queries {
		res, err := cl.Search(ctx, q, 40, 0, 0, 0)
		if err != nil {
			return best
		}
		for i := range res.Songs {
			s := &res.Songs[i]
			if score := matchScore(it, s); score > bestScore {
				best, bestScore = s, score
			}
		}
		if bestScore >= 10 { // at least the title matched
			return best
		}
	}
	return nil
}

// matchScore: an external id that agrees decides; else the title must match, and artist, album and duration add.
// Anything given that disagrees rules the song out.
func matchScore(it ms.PlayItem, s *subsonic.Song) int {
	if isrc := it.External["isrc"]; isrc != "" {
		for _, x := range s.ISRC {
			if strings.EqualFold(x, isrc) {
				return 1000
			}
		}
	}
	if mb := it.External["musicbrainz"]; mb != "" && strings.EqualFold(mb, s.MBID) {
		return 1000
	}
	if norm(it.Title) != norm(s.Title) {
		return 0
	}
	score := 10
	if it.Artist != "" {
		if !sameArtist(it.Artist, s.Artist) {
			return 0
		}
		score += 5
	}
	if it.Album != "" && norm(it.Album) == norm(s.Album) {
		score += 3
	}
	if it.Duration != nil && s.Duration > 0 {
		if math.Abs(*it.Duration-s.Duration) > 5 {
			return 0
		}
		score += 2
	}
	return score
}

var (
	bracketed   = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
	artistSplit = regexp.MustCompile(`(?i)\s*(,|&|;|/| and | feat\.? | ft\.? | x )\s*`)
)

// norm lowercases, drops bracketed parts ("(Remastered)") and everything but letters and digits. A title that is
// only a bracketed part ("(Intro)") keeps it, so such titles don't all match each other.
func norm(s string) string {
	low := strings.ToLower(s)
	if out := alnum(bracketed.ReplaceAllString(low, "")); out != "" {
		return out
	}
	if out := alnum(low); out != "" {
		return out
	}
	return strings.TrimSpace(low)
}

func alnum(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sameArtist: equal after norm, or one names the other among several ("A & B", "A, B", "A feat. B").
func sameArtist(a, b string) bool {
	if norm(a) == norm(b) {
		return true
	}
	pa, pb := artistSplit.Split(a, -1), artistSplit.Split(b, -1)
	for _, x := range pa {
		for _, y := range pb {
			if norm(x) != "" && norm(x) == norm(y) {
				return true
			}
		}
	}
	return false
}
