package core

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	ms "goobkit/mediasource"
	"goobmusic/internal/subsonic"
)

// Capabilities are everything the core can do.
var Capabilities = []string{ms.CapPlay, ms.CapPause, ms.CapNext, ms.CapPrevious, ms.CapSeek, ms.CapQueue, ms.CapLyrics,
	ms.CapArtwork, ms.CapPlayItems, ms.CapShuffle, ms.CapRepeat, ms.CapVolume, ms.CapRate}

// SourceOptions override how the source serves (tests: a folder and a checker for unsigned builds).
type SourceOptions struct {
	Folder    string
	Checker   ms.Checker
	Consumers map[string]string
}

// StartSource serves GoobMusic as a media source. On failure the reason is kept for the settings (SourceProblem).
func (c *Core) StartSource(o SourceOptions) error {
	c.mu.Lock()
	if c.src != nil {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	src, err := ms.Serve(ms.Config{ID: SourceID, Name: "GoobMusic", Kind: ms.KindLibrary, Capabilities: Capabilities,
		Handler: handler{c}, Folder: o.Folder, Checker: o.Checker, Consumers: o.Consumers, Logf: c.opts.Logf,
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
	c.publishAll()
	return nil
}

// StopSource stops serving: consumers see GoobMusic go.
func (c *Core) StopSource() {
	c.mu.Lock()
	src := c.src
	c.src, c.srcErr, c.consumers = nil, nil, nil
	c.mu.Unlock()
	if src != nil {
		src.Close()
	}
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
		if !c.Next() {
			return nil, ms.Errorf(ms.CodeUnsupported, "This is the end of the queue")
		}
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
	c.loadLocked(0, false)
	c.mu.Unlock()
	c.trackChanged()
	return nil
}

// Artwork fetches cover art from the server and fits it into maxSize pixels and the contract's 512 KB.
func (h handler) Artwork(ctx context.Context, id string, maxSize int) (*ms.Artwork, error) {
	cl := h.c.Client()
	if cl == nil {
		return nil, ms.Errorf(ms.CodeNotFound, "Not signed in")
	}
	if maxSize <= 0 || maxSize > 1200 {
		maxSize = 600
	}
	data, mime, err := cl.Cover(ctx, id, maxSize)
	if err != nil {
		return nil, ms.Errorf(ms.CodeNotFound, "No such artwork")
	}
	return FitArtwork(data, mime, maxSize)
}

// FitArtwork scales an image down to maxSize pixels on its longer side and re-encodes it as JPEG until it is at
// most 512 KB. An image that already fits is passed on as it is.
func FitArtwork(data []byte, mime string, maxSize int) (*ms.Artwork, error) {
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
	size := maxSize
	for quality := 88; ; {
		scaled := scale(img, size)
		var buf bytes.Buffer
		jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: quality})
		if buf.Len() <= ms.MaxArtworkBytes {
			b := scaled.Bounds()
			return &ms.Artwork{Mime: "image/jpeg", Width: b.Dx(), Height: b.Dy(), Data: buf.Bytes()}, nil
		}
		if quality > 60 {
			quality -= 14
		} else {
			size = size * 3 / 4
		}
		if size < 32 {
			return nil, ms.Errorf(ms.CodeInternal, "The artwork couldn't be made small enough")
		}
	}
}

// scale fits img into size×size by averaging the source pixels under each target pixel.
func scale(img image.Image, size int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= size && h <= size {
		return img
	}
	f := math.Max(float64(w), float64(h)) / float64(size)
	nw, nh := max(1, int(float64(w)/f)), max(1, int(float64(h)/f))
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+int(float64(y)*f), b.Min.Y+max(int(float64(y+1)*f), int(float64(y)*f)+1)
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+int(float64(x)*f), b.Min.X+max(int(float64(x+1)*f), int(float64(x)*f)+1)
			var r, g, bl, a, n uint64
			for sy := y0; sy < min(y1, b.Max.Y); sy++ {
				for sx := x0; sx < min(x1, b.Max.X); sx++ {
					cr, cg, cb, ca := img.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			if n == 0 {
				continue
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r/n>>8), uint8(g/n>>8), uint8(bl/n>>8), uint8(a/n>>8)
		}
	}
	return out
}

// --- hand-over ---

// lookup is one hand-over item's search: known once it finished, song nil when nothing matched.
type lookup struct {
	song  *subsonic.Song
	known bool
}

// PlayItems is the contract's hand-over: find each item in the library (by id when the items are ours, else by
// external ids, else by title, artist, album and duration), replace the queue with what was found, shuffle off,
// and start at the start item (or the next one found, or the nearest before it). Items still being looked up
// when playback starts are added in their place later.
func (c *Core) PlayItems(ctx context.Context, req ms.PlayItems) (ms.PlayItemsResult, error) {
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
	go func() { wg.Wait(); cancelLook() }()

	// wait for the start item, then (if it wasn't found) for the rest; keep 2 s of the 15 s for loading
	budget, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	select {
	case <-done[req.Start]:
	case <-budget.Done():
	}
	mu.Lock()
	startFound := results[req.Start].song != nil
	mu.Unlock()
	// the rest: until all are found if the start item wasn't (a fallback is needed), else for a moment, so a quick
	// server gives a complete answer; whatever is still being looked up after that is added later
	all := make(chan struct{})
	go func() { wg.Wait(); close(all) }()
	grace := budget
	if startFound {
		var cancelGrace context.CancelFunc
		grace, cancelGrace = context.WithTimeout(budget, 1500*time.Millisecond)
		defer cancelGrace()
	}
	select {
	case <-all:
	case <-grace.Done():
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
	}
	if d := songs[startAt].Duration; d > 0 && position >= d {
		position = 0
	}
	c.mu.Lock()
	c.q.SetInOrder(songs, startAt)
	uids := map[int]uint64{} // items index → queue uid, for placing late finds
	for k, it := range c.q.Items() {
		uids[idx[k]] = it.UID
	}
	c.loadLocked(position, req.Paused)
	c.lastActive = time.Now()
	c.mu.Unlock()
	c.queueChanged()
	c.trackChanged()
	if pending > 0 {
		go c.placeLate(snapshot, done, &mu, results, uids)
	}
	return ms.PlayItemsResult{Found: found, Missing: missing, Pending: pending, Started: started}, nil
}

// placeLate adds items found after playback started, each after the nearest earlier item still in the queue.
func (c *Core) placeLate(snapshot []lookup, done []chan struct{}, mu *sync.Mutex, results []lookup, uids map[int]uint64) {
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
		at := 0
		for j := i - 1; j >= 0; j-- {
			if u, ok := uids[j]; ok {
				if k := c.q.IndexOf(u); k >= 0 {
					at = k + 1
					break
				}
			}
		}
		c.q.InsertAt(at, *s)
		if it, ok := c.q.At(at); ok {
			uids[i] = it.UID
		}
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
	if plain := strings.TrimSpace(bracketed.ReplaceAllString(it.Title, "")); plain != "" && plain != it.Title {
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

var bracketed = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)

// norm lowercases, drops bracketed parts ("(Remastered)") and everything but letters and digits.
func norm(s string) string {
	s = bracketed.ReplaceAllString(strings.ToLower(s), "")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return b.String()
}

// sameArtist: equal after norm, or one names the other among several ("A & B", "A, B", "A feat. B").
func sameArtist(a, b string) bool {
	if norm(a) == norm(b) {
		return true
	}
	split := regexp.MustCompile(`(?i)\s*(,|&|;|/| and | feat\.? | ft\.? | x )\s*`)
	pa, pb := split.Split(a, -1), split.Split(b, -1)
	for _, x := range pa {
		for _, y := range pb {
			if norm(x) != "" && norm(x) == norm(y) {
				return true
			}
		}
	}
	return false
}
