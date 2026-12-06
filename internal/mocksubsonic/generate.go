package mocksubsonic

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// dataVersion changes whenever the generated files would come out
// differently; a data folder stamped with another version is regenerated.
const dataVersion = "goobmock-data-1"

const amplitude = 0.2

var formats = map[string]string{
	"wav":  "audio/wav",
	"flac": "audio/flac",
	"mp3":  "audio/mpeg",
}

// generate writes every track's audio and every album's artwork into
// dataDir, reusing files that are already there.
func generate(dataDir string, lib *library) error {
	audioDir := filepath.Join(dataDir, "audio")
	artDir := filepath.Join(dataDir, "art")
	stamp := filepath.Join(dataDir, "VERSION")
	if b, err := os.ReadFile(stamp); err == nil && strings.TrimSpace(string(b)) != dataVersion {
		os.RemoveAll(audioDir)
		os.RemoveAll(artDir)
	}
	for _, d := range []string{audioDir, artDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		// Leftovers of an interrupted run.
		tmps, _ := filepath.Glob(filepath.Join(d, ".tmp-*"))
		for _, t := range tmps {
			os.Remove(t)
		}
	}

	ffmpeg, _ := exec.LookPath("ffmpeg")
	if os.Getenv("GOOBMOCK_NO_FFMPEG") != "" {
		ffmpeg = ""
	}
	if ffmpeg == "" {
		log.Printf("mocksubsonic: ffmpeg not found; serving WAV for every track (no FLAC or MP3)")
	}

	type job struct {
		s   *song
		ext string
	}
	var jobs []job
	for _, s := range lib.songs {
		ext := "wav"
		if ffmpeg != "" && s.Album.encode != "" {
			ext = s.Album.encode
		}
		jobs = append(jobs, job{s, ext})
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		fellBack = map[string]bool{}
	)
	sem := make(chan struct{}, max(2, runtime.NumCPU()))
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(s *song, ext string) {
			defer wg.Done()
			defer func() { <-sem }()
			err := makeTrack(audioDir, s, ext, ffmpeg)
			if err != nil && ext != "wav" {
				mu.Lock()
				fellBack[s.Album.Name+" ("+ext+")"] = true
				mu.Unlock()
				err = makeTrack(audioDir, s, "wav", "")
			}
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}(j.s, j.ext)
	}
	for _, a := range lib.albums {
		wg.Add(1)
		sem <- struct{}{}
		go func(a *album) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := makeArt(artDir, a.ID); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}(a)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	for name := range fellBack {
		log.Printf("mocksubsonic: ffmpeg could not encode %s; serving WAV instead", name)
	}
	return os.WriteFile(stamp, []byte(dataVersion+"\n"), 0o644)
}

func wavSize(frames int64) int64 { return 44 + frames*4 }

// makeTrack makes (or reuses) the file for one song in format ext and fills
// in the song's file fields.
func makeTrack(dir string, s *song, ext, ffmpeg string) error {
	final := filepath.Join(dir, s.ID+"."+ext)
	fi, err := os.Stat(final)
	ok := err == nil && fi.Size() > 0
	if ok && ext == "wav" {
		ok = fi.Size() == wavSize(s.Frames)
	}
	if !ok {
		if ext == "wav" {
			if err := writeWAV(final, s); err != nil {
				return err
			}
		} else {
			src := filepath.Join(dir, ".tmp-"+s.ID+"-src.wav")
			tmp := filepath.Join(dir, ".tmp-"+s.ID+"."+ext)
			defer os.Remove(src)
			defer os.Remove(tmp)
			if err := writeWAV(src, s); err != nil {
				return err
			}
			args := []string{"-nostdin", "-hide_banner", "-v", "error", "-y", "-i", src}
			if ext == "flac" {
				args = append(args, "-c:a", "flac", "-compression_level", "5")
			} else {
				args = append(args, "-c:a", "libmp3lame", "-b:a", "192k")
			}
			args = append(args, tmp)
			if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
				return fmt.Errorf("ffmpeg %s: %v: %s", s.ID, err, out)
			}
			if err := os.Rename(tmp, final); err != nil {
				return err
			}
		}
		if fi, err = os.Stat(final); err != nil {
			return err
		}
	}
	s.File = final
	s.Suffix = ext
	s.ContentType = formats[ext]
	s.Size = fi.Size()
	secs := float64(s.Frames) / SampleRate
	if ext == "wav" {
		s.BitRate = SampleRate * 2 * 16 / 1000
	} else {
		s.BitRate = int(math.Round(float64(s.Size*8) / secs / 1000))
	}
	return nil
}

// sampleAt returns the left and right samples of a song at frame i.
func sampleAt(s *song, i int64) (l, r int16) {
	if s.Kind == audioGapless {
		return gaplessSample(int64(s.GaplessIndex)*GaplessFrames + i)
	}
	var v float64
	if s.Kind == audioSweep {
		secs := float64(s.Frames) / SampleRate
		k := math.Log(SweepTo / SweepFrom)
		v = amplitude * math.Sin(2*math.Pi*SweepFrom*secs/k*(math.Exp(k*float64(i)/SampleRate/secs)-1))
	} else {
		v = amplitude * math.Sin(2*math.Pi*s.Freq*float64(i)/SampleRate)
	}
	// 10 ms fades so tracks start and end at silence.
	const fade = SampleRate / 100
	if i < fade {
		v *= float64(i) / fade
	} else if rem := s.Frames - 1 - i; rem < fade {
		v *= float64(rem) / fade
	}
	q := quantize(v)
	return q, q
}

// gaplessSample is the Gapless Suite's signal at global frame g: a 441 Hz
// sine on the left (exactly 100 samples per period) and on the right a
// sawtooth that ramps from -0.2 to 0.2 every 4410 frames.
func gaplessSample(g int64) (l, r int16) {
	left := amplitude * math.Sin(2*math.Pi*float64(g%100)/100)
	right := (float64(g%4410)*2/4410 - 1) * amplitude
	return quantize(left), quantize(right)
}

func quantize(v float64) int16 {
	x := math.Round(v * 32767)
	return int16(max(-32768, min(32767, x)))
}

// writeWAV writes s as 16-bit stereo PCM WAV, atomically.
func writeWAV(path string, s *song) error {
	tmp := filepath.Join(filepath.Dir(path), ".tmp-"+filepath.Base(path))
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	w := bufio.NewWriterSize(f, 1<<16)
	if err := writeWAVTo(w, s); err != nil {
		f.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func writeWAVTo(w io.Writer, s *song) error {
	data := uint32(s.Frames * 4)
	var h [44]byte
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], 36+data)
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 2) // stereo
	binary.LittleEndian.PutUint32(h[24:], SampleRate)
	binary.LittleEndian.PutUint32(h[28:], SampleRate*4)
	binary.LittleEndian.PutUint16(h[32:], 4)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], data)
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	buf := make([]byte, 4*4096)
	for i := int64(0); i < s.Frames; {
		n := 0
		for ; n < 4096 && i < s.Frames; n, i = n+1, i+1 {
			l, r := sampleAt(s, i)
			binary.LittleEndian.PutUint16(buf[n*4:], uint16(l))
			binary.LittleEndian.PutUint16(buf[n*4+2:], uint16(r))
		}
		if _, err := w.Write(buf[:n*4]); err != nil {
			return err
		}
	}
	return nil
}
