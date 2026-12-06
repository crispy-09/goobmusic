package offline

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

// Checking that a downloaded file is audio, of the kind asked for, and (for converted copies, which have no size
// to compare with) complete. Everything here reads headers and walks frame or box headers, never decodes audio,
// so it is cheap: a few hundred KB read for an hour of MP3, a few KB for the other containers.

// audio kinds, by container
const (
	kindFLAC = "flac"
	kindMP3  = "mp3"
	kindOgg  = "ogg"
	kindMP4  = "mp4"
	kindADTS = "adts" // raw AAC, as servers send "aac" conversions
	kindWAV  = "wav"
	kindAIFF = "aiff"
	kindAPE  = "ape"
	kindWV   = "wv"
	kindASF  = "asf"
	kindDSD  = "dsd"
	kindMKA  = "mka"
)

var errNotAudio = errors.New("the server sent something that isn't the song's audio")

// kindsForSuffix are the kinds a file with this suffix may be (nil: a suffix not known here, any audio will do).
func kindsForSuffix(suffix string) []string {
	switch strings.ToLower(suffix) {
	case "flac":
		return []string{kindFLAC}
	case "mp3":
		return []string{kindMP3}
	case "ogg", "oga", "opus", "spx":
		return []string{kindOgg}
	case "m4a", "m4b", "mp4", "alac", "m4p":
		return []string{kindMP4}
	case "aac":
		return []string{kindADTS, kindMP4}
	case "wav", "wave":
		return []string{kindWAV}
	case "aif", "aiff", "aifc":
		return []string{kindAIFF}
	case "ape":
		return []string{kindAPE}
	case "wv":
		return []string{kindWV}
	case "wma", "asf":
		return []string{kindASF}
	case "dsf", "dff":
		return []string{kindDSD}
	case "mka", "webm":
		return []string{kindMKA}
	}
	return nil
}

// extForKind is the file extension a converted copy of this kind gets.
func extForKind(kind string) string {
	switch kind {
	case kindADTS:
		return "aac"
	case kindMP4:
		return "m4a"
	}
	return kind
}

// sniff says what kind of audio the file starting with head is ("" when it doesn't look like audio). An ID3v2
// tag in front is skipped (MP3, and sometimes FLAC or AAC, carry one).
func sniff(head []byte) string {
	if len(head) >= 10 && string(head[:3]) == "ID3" {
		skip := 10 + syncsafe(head[6:10])
		if head[5]&0x10 != 0 {
			skip += 10
		}
		if skip >= len(head) {
			return kindMP3 // a tag larger than what was read: MP3 is by far the likeliest
		}
		head = head[skip:]
	}
	if len(head) < 12 {
		return ""
	}
	switch {
	case string(head[:4]) == "fLaC":
		return kindFLAC
	case string(head[:4]) == "OggS":
		return kindOgg
	case string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		return kindWAV
	case string(head[:4]) == "FORM" && (string(head[8:12]) == "AIFF" || string(head[8:12]) == "AIFC"):
		return kindAIFF
	case string(head[4:8]) == "ftyp":
		return kindMP4
	case string(head[:4]) == "MAC ":
		return kindAPE
	case string(head[:4]) == "wvpk":
		return kindWV
	case string(head[:4]) == "DSD " || string(head[:4]) == "FRM8":
		return kindDSD
	case bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return kindMKA
	case bytes.Equal(head[:8], []byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11}):
		return kindASF
	case head[0] == 0xFF && head[1]&0xF6 == 0xF0:
		return kindADTS // sync, layer 00
	case head[0] == 0xFF && head[1]&0xE0 == 0xE0 && head[1]&0x06 != 0 && head[1]&0x18 != 0x08 && head[2]&0xF0 != 0xF0:
		return kindMP3 // MPEG audio: sync, a known version, a layer, a valid bitrate index
	}
	return ""
}

func syncsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

// audioInfo is what inspectAudio found: the kind, and the length in seconds when the container tells it (-1 when
// it doesn't).
type audioInfo struct {
	kind     string
	duration float64
}

// inspectAudio reads a downloaded file's kind and fails when it isn't audio. With whole (converted copies, which
// have no size to compare with) it also reads the length where it is cheap and fails when the container is cut
// short (frames or boxes running past the end, an Ogg stream without its last page).
func inspectAudio(path string, whole bool) (audioInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return audioInfo{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return audioInfo{}, err
	}
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	info := audioInfo{kind: sniff(head), duration: -1}
	size := fi.Size()
	if info.kind == "" {
		return info, errNotAudio
	}
	if !whole {
		return info, nil
	}
	switch info.kind {
	case kindMP3:
		info.duration, err = mp3Duration(f, size)
	case kindADTS:
		info.duration, err = adtsDuration(f, size)
	case kindOgg:
		info.duration, err = oggDuration(f, head, size)
	case kindMP4:
		info.duration, err = mp4Duration(f, size)
	case kindFLAC:
		info.duration = flacDuration(head)
	case kindWAV:
		if riff := int64(binary.LittleEndian.Uint32(head[4:8])) + 8; riff != size && riff+1 != size && riff != 8+0xFFFFFFFF {
			err = fmt.Errorf("the WAV file is cut short")
		}
	}
	return info, err
}

// id3End is where the audio starts after an ID3v2 tag (0 without one).
func id3End(r io.ReaderAt) int64 {
	h := make([]byte, 10)
	if _, err := r.ReadAt(h, 0); err != nil || string(h[:3]) != "ID3" {
		return 0
	}
	end := int64(10 + syncsafe(h[6:10]))
	if h[5]&0x10 != 0 {
		end += 10
	}
	return end
}

var mp3Rates = [3][16]int{ // kbps: MPEG-1, MPEG-2, MPEG-2.5 (layer III; layers I/II are rare enough to treat alike)
	{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0},
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},
}
var mp3Freqs = [3][4]int{{44100, 48000, 32000, 0}, {22050, 24000, 16000, 0}, {11025, 12000, 8000, 0}}

// mp3Frame reads an MPEG audio (layer III) frame header: its length in bytes and in samples.
func mp3Frame(h []byte) (length, samples int, ok bool) {
	if len(h) < 4 || h[0] != 0xFF || h[1]&0xE0 != 0xE0 {
		return 0, 0, false
	}
	ver := (h[1] >> 3) & 3 // 3: MPEG-1, 2: MPEG-2, 0: MPEG-2.5
	layer := (h[1] >> 1) & 3
	if ver == 1 || layer != 1 { // layer III only
		return 0, 0, false
	}
	v := map[byte]int{3: 0, 2: 1, 0: 2}[ver]
	rate := mp3Rates[v][h[2]>>4]
	freq := mp3Freqs[v][(h[2]>>2)&3]
	if rate == 0 || freq == 0 {
		return 0, 0, false
	}
	pad := int(h[2]>>1) & 1
	samples = 1152
	if v > 0 {
		samples = 576
	}
	length = samples/8*rate*1000/freq + pad
	return length, samples, length > 4
}

// mp3Duration walks the frames: they must run to the end (a tag after them is allowed), the last one whole.
func mp3Duration(f *os.File, size int64) (float64, error) {
	pos := id3End(f)
	r := io.NewSectionReader(f, 0, size)
	h := make([]byte, 4)
	var secs float64
	frames := 0
	for pos+4 <= size {
		if _, err := r.ReadAt(h, pos); err != nil {
			break
		}
		length, samples, ok := mp3Frame(h)
		if !ok {
			break
		}
		if pos+int64(length) > size {
			return 0, fmt.Errorf("the MP3 file is cut short")
		}
		freq := mp3Freqs[map[byte]int{3: 0, 2: 1, 0: 2}[(h[1]>>3)&3]][(h[2]>>2)&3]
		secs += float64(samples) / float64(freq)
		pos += int64(length)
		frames++
	}
	if frames == 0 {
		return 0, errNotAudio
	}
	if rest := size - pos; rest > 0 {
		tail := make([]byte, min(rest, 3))
		r.ReadAt(tail, pos)
		// what may follow the frames: an ID3v1 tag, APE or Lyrics3 tags (at most a few KB)
		if !(rest <= 128<<10 && (string(tail) == "TAG" || string(tail) == "APE" || string(tail) == "LYR")) {
			return 0, fmt.Errorf("the MP3 file has %d bytes that aren't frames at the end", rest)
		}
	}
	return secs, nil
}

var adtsFreqs = []int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// adtsDuration walks raw AAC frames: they must end exactly at the end of the file.
func adtsDuration(f *os.File, size int64) (float64, error) {
	pos := id3End(f)
	h := make([]byte, 7)
	var secs float64
	for pos < size {
		if _, err := f.ReadAt(h, pos); err != nil || h[0] != 0xFF || h[1]&0xF6 != 0xF0 {
			if string(h[:3]) == "TAG" && size-pos == 128 {
				break
			}
			return 0, fmt.Errorf("the AAC file is cut short or broken")
		}
		fi := int(h[2]>>2) & 0xF
		length := int64(h[3]&3)<<11 | int64(h[4])<<3 | int64(h[5]>>5)
		if fi >= len(adtsFreqs) || length < 7 || pos+length > size {
			return 0, fmt.Errorf("the AAC file is cut short")
		}
		blocks := int(h[6]&3) + 1
		secs += float64(1024*blocks) / float64(adtsFreqs[fi])
		pos += length
	}
	return secs, nil
}

// oggDuration reads the last page: it must end the stream and the file; its granule position gives the length
// (Opus: 48 kHz less the pre-skip; Vorbis: the rate in its first header; others: unknown).
func oggDuration(f *os.File, head []byte, size int64) (float64, error) {
	tailLen := min(size, 64<<10)
	tail := make([]byte, tailLen)
	if _, err := f.ReadAt(tail, size-tailLen); err != nil {
		return 0, err
	}
	i := bytes.LastIndex(tail, []byte("OggS"))
	if i < 0 || len(tail)-i < 27 {
		return 0, fmt.Errorf("the Ogg file is cut short")
	}
	p := tail[i:]
	nseg := int(p[26])
	if len(p) < 27+nseg {
		return 0, fmt.Errorf("the Ogg file is cut short")
	}
	body := 0
	for _, l := range p[27 : 27+nseg] {
		body += int(l)
	}
	if 27+nseg+body != len(p) {
		return 0, fmt.Errorf("the Ogg file is cut short")
	}
	if p[5]&4 == 0 {
		return 0, fmt.Errorf("the Ogg stream doesn't end")
	}
	granule := int64(binary.LittleEndian.Uint64(p[6:14]))
	// the first page's packet: the codec's header
	if len(head) < 28 {
		return -1, nil
	}
	seg := int(head[26])
	if len(head) < 27+seg+19 {
		return -1, nil
	}
	pkt := head[27+seg:]
	switch {
	case bytes.HasPrefix(pkt, []byte("OpusHead")):
		pre := int64(binary.LittleEndian.Uint16(pkt[10:12]))
		return float64(granule-pre) / 48000, nil
	case len(pkt) >= 16 && pkt[0] == 1 && string(pkt[1:7]) == "vorbis":
		if rate := binary.LittleEndian.Uint32(pkt[12:16]); rate > 0 {
			return float64(granule) / float64(rate), nil
		}
	}
	return -1, nil
}

// mp4Duration walks the top-level boxes: they must fill the file exactly and hold the movie header, whose length
// is the song's (0 in a fragmented file: unknown).
func mp4Duration(f *os.File, size int64) (float64, error) {
	var pos int64
	h := make([]byte, 16)
	dur := -1.0
	moov := false
	for pos < size {
		if _, err := f.ReadAt(h[:8], pos); err != nil {
			return 0, fmt.Errorf("the MP4 file is cut short")
		}
		boxLen := int64(binary.BigEndian.Uint32(h[:4]))
		typ := string(h[4:8])
		hdr := int64(8)
		switch boxLen {
		case 0:
			boxLen = size - pos
		case 1:
			if _, err := f.ReadAt(h[8:16], pos+8); err != nil {
				return 0, fmt.Errorf("the MP4 file is cut short")
			}
			boxLen, hdr = int64(binary.BigEndian.Uint64(h[8:16])), 16
		}
		if boxLen < hdr || pos+boxLen > size {
			return 0, fmt.Errorf("the MP4 file is cut short")
		}
		if typ == "moov" {
			moov = true
			if d, ok := mvhdDuration(f, pos+hdr, pos+boxLen); ok {
				dur = d
			}
		}
		pos += boxLen
	}
	if !moov {
		return 0, fmt.Errorf("the MP4 file has no movie header")
	}
	return dur, nil
}

func mvhdDuration(f *os.File, from, to int64) (float64, bool) {
	h := make([]byte, 8)
	for pos := from; pos+8 <= to; {
		if _, err := f.ReadAt(h, pos); err != nil {
			return 0, false
		}
		l := int64(binary.BigEndian.Uint32(h[:4]))
		if l < 8 {
			return 0, false
		}
		if string(h[4:8]) == "mvhd" {
			b := make([]byte, 32)
			if _, err := f.ReadAt(b, pos+8); err != nil {
				return 0, false
			}
			var scale, d uint64
			if b[0] == 1 {
				scale, d = uint64(binary.BigEndian.Uint32(b[20:24])), binary.BigEndian.Uint64(b[24:32])
			} else {
				scale, d = uint64(binary.BigEndian.Uint32(b[12:16])), uint64(binary.BigEndian.Uint32(b[16:20]))
			}
			if scale == 0 || d == 0 || d == math.MaxUint32 {
				return 0, false
			}
			return float64(d) / float64(scale), true
		}
		pos += l
	}
	return 0, false
}

// flacDuration is the length STREAMINFO gives (-1 when it doesn't).
func flacDuration(head []byte) float64 {
	if len(head) < 8+34 || string(head[:4]) != "fLaC" {
		return -1
	}
	si := head[8:]
	rate := int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
	total := int64(si[13]&0x0F)<<32 | int64(binary.BigEndian.Uint32(si[14:18]))
	if rate == 0 || total == 0 {
		return -1
	}
	return float64(total) / float64(rate)
}

// lengthMatches: a converted copy's length is the song's, give or take 2 s or 3 %.
func lengthMatches(got, want float64) bool {
	if got < 0 || want <= 0 {
		return true // not known: the container's completeness was still checked
	}
	return math.Abs(got-want) <= max(2, want*0.03)
}
