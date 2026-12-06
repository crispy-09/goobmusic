// Command gaplesscheck measures gapless joins on a real server: it finds albums of each format (FLAC, MP3, ...),
// plays two consecutive songs through GoobMusic's player into a PCM file (mpv's ao=pcm, no sound), decodes the
// original files with ffmpeg and finds where each song sits in the output. A join is gapless when the second song
// starts exactly where the first one ends. It only reads from the server (album lists, albums, download, stream)
// and prints numbers, never titles or the server's address.
//
//	gaplesscheck -creds <file of NV_URL=, NV_USER=, NV_PASS= lines> -out <scratch folder> [-formats flac,mp3] [-local]
//
// -local also plays the two downloaded files from disk (as offline playback does) instead of the stream.
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"goobmusic/internal/player"
	"goobmusic/internal/subsonic"
)

func main() {
	creds := flag.String("creds", "", "file with NV_URL, NV_USER and NV_PASS lines")
	out := flag.String("out", "", "folder for the downloaded files and the recordings")
	formats := flag.String("formats", "flac,mp3", "suffixes to look for")
	local := flag.Bool("local", false, "also play the downloaded files from disk")
	pairs := flag.Int("pairs", 1, "joins to measure per format")
	analyze := flag.Bool("analyze", false, "only compare: gaplesscheck -analyze <song 1> <song 2> <recording.wav>")
	flag.Parse()
	if *analyze {
		a := flag.Args()
		rate, ch := probe(a[0])
		report("analyze", rate, ch, [2][]float32{decode(a[0], ch), decode(a[1], ch)}, readFloatWav(a[2]))
		return
	}
	if *creds == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	v := readCreds(*creds)
	auth, err := subsonic.NewAuth(v["NV_URL"], v["NV_USER"], v["NV_PASS"])
	if err != nil {
		fail("login: bad server address")
	}
	cl := subsonic.New(auth)
	ctx := context.Background()
	if err := cl.Ping(ctx); err != nil {
		fail("couldn't sign in")
	}
	os.MkdirAll(*out, 0o700)
	for _, f := range strings.Split(*formats, ",") {
		found := findPairs(ctx, cl, f, *pairs)
		if len(found) == 0 {
			fmt.Printf("%s: no album with two consecutive songs of this format found\n", f)
			continue
		}
		for i, p := range found {
			measure(ctx, cl, *out, fmt.Sprintf("%s-%d", f, i+1), p, false)
			if *local {
				measure(ctx, cl, *out, fmt.Sprintf("%s-%d-local", f, i+1), p, true)
			}
		}
	}
}

func readCreds(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		fail("can't read the credentials file")
	}
	defer f.Close()
	v := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, val, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok {
			v[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(val), `"'`)
		}
	}
	return v
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "gaplesscheck:", msg)
	os.Exit(1)
}

// findPairs looks through random albums for consecutive tracks (same disc) of the format.
func findPairs(ctx context.Context, cl *subsonic.Client, suffix string, n int) [][2]subsonic.Song {
	var found [][2]subsonic.Song
	seen := map[string]bool{}
	for round := 0; round < 30 && len(found) < n; round++ {
		albums, err := cl.AlbumList(ctx, "random", 100, 0)
		if err != nil {
			fail("couldn't list albums")
		}
		for _, a := range albums {
			if seen[a.ID] || len(found) >= n {
				continue
			}
			seen[a.ID] = true
			_, songs, err := cl.Album(ctx, a.ID)
			if err != nil || len(songs) < 3 {
				continue
			}
			for i := 1; i+1 < len(songs); i++ { // not the first: a hidden pregap would be no join
				s, t := songs[i], songs[i+1]
				if strings.EqualFold(s.Suffix, suffix) && strings.EqualFold(t.Suffix, suffix) && s.Disc == t.Disc && t.Track == s.Track+1 {
					found = append(found, [2]subsonic.Song{s, t})
					break
				}
			}
		}
	}
	return found
}

type rec struct{ ch chan player.Event }

func (r *rec) on(e player.Event) { r.ch <- e }

func (r *rec) wait(kind player.EventKind, uid uint64, d time.Duration) bool {
	t := time.After(d)
	for {
		select {
		case e := <-r.ch:
			if e.Kind == kind && (uid == 0 || e.UID == uid) {
				return true
			}
		case <-t:
			return false
		}
	}
}

func measure(ctx context.Context, cl *subsonic.Client, dir, name string, p [2]subsonic.Song, local bool) {
	var files [2]string
	var dec [2][]float32
	rate, ch := 0, 0
	for i, s := range p {
		files[i] = filepath.Join(dir, fmt.Sprintf("%s-%d.%s", strings.TrimSuffix(name, "-local"), i, s.Suffix))
		if _, err := os.Stat(files[i]); err != nil {
			if err := download(ctx, cl, s.ID, files[i]); err != nil {
				fmt.Printf("%s: download failed\n", name)
				return
			}
		}
		r, c := probe(files[i])
		if i == 0 {
			rate, ch = r, c
		} else if r != rate || c != ch {
			fmt.Printf("%s: the two songs differ in format (%d Hz/%d ch, %d Hz/%d ch): skipped\n", name, rate, ch, r, c)
			return
		}
		dec[i] = decode(files[i], ch)
	}
	outWav := filepath.Join(dir, name+".wav")
	os.Remove(outWav)
	r := &rec{ch: make(chan player.Event, 1000)}
	pl, err := player.New(player.Options{AudioOutput: "pcm", PCMFile: outWav, Volume: 1, Gapless: true, Extra: map[string]string{
		"audio-format": "float", "audio-samplerate": strconv.Itoa(rate), "audio-channels": strconv.Itoa(ch),
	}}, r.on)
	if err != nil {
		fail("player: " + err.Error())
	}
	url := func(i int) string {
		if local {
			return files[i]
		}
		return cl.StreamURL(p[i].ID)
	}
	pl.Load(player.Entry{UID: 1, URL: url(0)}, &player.Entry{UID: 2, URL: url(1)}, 0, false)
	if !r.wait(player.Started, 2, 20*time.Minute) {
		fmt.Printf("%s: the second song never started\n", name)
	}
	pl.SetNext(nil)
	r.wait(player.Idle, 0, 20*time.Minute)
	pl.Close()
	outData := readFloatWav(outWav)
	report(name, rate, ch, dec, outData)
}

func download(ctx context.Context, cl *subsonic.Client, id, path string) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, cl.URL("download", map[string][]string{"id": {id}}), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach the server")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func probe(path string) (rate, ch int) {
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=sample_rate,channels", "-of", "csv=p=0", path).Output()
	if err != nil {
		fail("ffprobe failed")
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	rate, _ = strconv.Atoi(parts[0])
	ch, _ = strconv.Atoi(parts[1])
	return
}

func decode(path string, ch int) []float32 {
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:a:0", "-f", "f32le", "-ac", strconv.Itoa(ch), "-").Output()
	if err != nil {
		fail("ffmpeg failed")
	}
	return floats(out)
}

func floats(b []byte) []float32 {
	s := make([]float32, len(b)/4)
	for i := range s {
		s[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return s
}

func readFloatWav(path string) []float32 {
	b, err := os.ReadFile(path)
	if err != nil {
		fail("no recording")
	}
	for i := 12; i+8 <= len(b); {
		id, n := string(b[i:i+4]), int(binary.LittleEndian.Uint32(b[i+4:]))
		if id == "data" {
			end := min(len(b), i+8+n)
			if n == 0 || n == -1 || uint32(n) == 0xffffffff {
				end = len(b)
			}
			return floats(b[i+8 : end])
		}
		i += 8 + n
	}
	return floats(b[44:])
}

// find returns where (in frames) sig starts in out, found by its first clearly audible stretch, searching from
// frame from; -1 when it isn't there.
func find(out, sig []float32, ch, from int) (int, int) {
	k := 0
	for k < len(sig)/ch && quiet(sig[k*ch:(k+1)*ch]) {
		k++
	}
	const run = 256
	if (k+run)*ch > len(sig) {
		return -1, k
	}
	frames := len(out) / ch
	for at := max(0, from); at+run < frames; at++ {
		ok := true
		for j := 0; j < run*ch && ok; j++ {
			ok = math.Abs(float64(out[at*ch+j]-sig[k*ch+j])) < 1e-6
		}
		if ok && at >= k {
			return at - k, k
		}
	}
	return -1, k
}

func quiet(f []float32) bool {
	for _, x := range f {
		if math.Abs(float64(x)) > 1e-2 {
			return false
		}
	}
	return true
}

func report(name string, rate, ch int, dec [2][]float32, out []float32) {
	la, lb := len(dec[0])/ch, len(dec[1])/ch
	startA, _ := find(out, dec[0], ch, 0)
	if startA < 0 {
		fmt.Printf("%s: %d Hz, %d ch: the first song's sound isn't in the output (transcoded stream?)\n", name, rate, ch)
		return
	}
	startB, _ := find(out, dec[1], ch, startA+la-rate) // within a second before the expected join
	if startB < 0 {
		fmt.Printf("%s: %d Hz, %d ch: the second song isn't in the output where expected\n", name, rate, ch)
		return
	}
	gap := startB - (startA + la)
	// every frame of both songs against the output
	diff, worst := 0, 0.0
	cmp := func(sig []float32, at int) {
		for i := 0; i < len(sig); i++ {
			j := at*ch + i
			if j < 0 || j >= len(out) {
				diff++
				continue
			}
			d := math.Abs(float64(out[j] - sig[i]))
			worst = max(worst, d)
			if d >= 1e-6 {
				diff++
			}
		}
	}
	cmp(dec[0], startA)
	cmp(dec[1], startB)
	fmt.Printf("%s: %d Hz, %d ch; song 1 %d frames, song 2 %d frames; output %d frames, leading %d; join: song 2 starts %+d frames (%+.2f ms) from the end of song 1; %d of %d samples differ from the decoded originals (largest %.2g)\n",
		name, rate, ch, la, lb, len(out)/ch, startA, gap, float64(gap)*1000/float64(rate), diff/1, (la+lb)*ch, worst)
}
