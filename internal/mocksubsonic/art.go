package mocksubsonic

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// artSize is the size of the artwork files on disk and the default size served.
const artSize = 600

// maxArtSize caps the size parameter of getCoverArt.
const maxArtSize = 2000

func artPath(dir, albumID string) string { return filepath.Join(dir, albumID+".png") }

func makeArt(dir, albumID string) error {
	path := artPath(dir, albumID)
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
		return nil
	}
	b, err := encodeArt(albumID, artSize)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".tmp-"+albumID+".png")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func encodeArt(albumID string, size int) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, drawArt(albumID, size)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// drawArt draws an album's artwork at any size: a diagonal two-colour
// gradient in a hue derived from the album id, plus a simple shape. Drawing
// in normalised coordinates makes every size a scaled copy of the 600 px file.
func drawArt(albumID string, size int) image.Image {
	h := fnv.New32a()
	h.Write([]byte(albumID))
	sum := h.Sum32()
	hue := float64(sum % 360)
	c1 := hsv(hue, 0.55, 0.92)
	c2 := hsv(math.Mod(hue+40, 360), 0.75, 0.40)
	shapeCol := hsv(math.Mod(hue+180, 360), 0.25, 0.97)
	shape := (sum >> 9) % 3

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	den := float64(max(1, 2*(size-1)))
	for y := 0; y < size; y++ {
		fy := (float64(y) + 0.5) / float64(size)
		for x := 0; x < size; x++ {
			fx := (float64(x) + 0.5) / float64(size)
			var c color.RGBA
			if inShape(shape, fx, fy) {
				c = shapeCol
			} else {
				c = lerp(c1, c2, float64(x+y)/den)
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func inShape(shape uint32, x, y float64) bool {
	dx, dy := x-0.5, y-0.5
	switch shape {
	case 0: // circle
		return dx*dx+dy*dy < 0.22*0.22
	case 1: // square
		return math.Abs(dx) < 0.2 && math.Abs(dy) < 0.2
	default: // triangle pointing up
		return y > 0.3 && y < 0.7 && math.Abs(dx) < (y-0.3)*0.6
	}
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}

func hsv(h, s, v float64) color.RGBA {
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := v - c
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	f := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return color.RGBA{f(r), f(g), f(b), 255}
}
