// Package logo draws the project logo as terminal art.
//
// The image itself is embedded and rendered at run time rather than baked into
// a string constant, so replacing logo.jpg and rebuilding is all it takes to
// change the artwork. Nothing about the picture is assumed: the ink threshold
// is derived from the image, and whether the drawing is light-on-dark or
// dark-on-light is detected rather than configured.
package logo

import (
	"bytes"
	_ "embed"
	"image"
	"image/jpeg"
)

//go:embed logo.jpg
var source []byte

// Blank is the braille cell with no dots set. It occupies one column and
// renders as empty space.
const Blank = '⠀'

// Cell is one rendered character: the braille glyph, plus how much ink fell
// inside it. Level drives the glow — dense strokes burn bright, sparse edges
// fade out — which is what stops the art reading as a flat silhouette.
type Cell struct {
	R     rune
	Level uint8
}

// braille dot bits, in Unicode's order rather than the visual one: dots 1-6
// fill the top three rows column by column, and dots 7-8 are the fourth row.
var dots = [8]struct{ dx, dy, bit int }{
	{0, 0, 0x01}, {0, 1, 0x02}, {0, 2, 0x04}, {1, 0, 0x08},
	{1, 1, 0x10}, {1, 2, 0x20}, {0, 3, 0x40}, {1, 3, 0x80},
}

// Render draws the logo cols characters wide as plain text, for callers that
// cannot colour it.
func Render(cols int) []string {
	rows := RenderCells(cols)
	if rows == nil {
		return nil
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		line := make([]rune, len(row))
		for j, c := range row {
			line[j] = c.R
		}
		out[i] = string(line)
	}
	return out
}

// RenderCells draws the logo cols characters wide, using braille to pack a 2x4
// grid of pixels into every cell. Every row is exactly cols cells, so the block
// stays rectangular and text can be laid out beside it.
//
// Braille dots and terminal cells share an aspect ratio: a cell is roughly
// twice as tall as it is wide and holds 2x4 dots, which makes each dot square.
// That is why the row count is simply cols x (height/width) / 2.
func RenderCells(cols int) [][]Cell {
	if cols < 1 {
		return nil
	}
	gray, w, h := decode()
	if w == 0 || h == 0 {
		return nil
	}
	pen := classify(gray, w, h)
	gray, w, h = trim(gray, w, h, pen)

	rows := int(float64(cols)*(float64(h)/float64(w))/2 + 0.5)
	if rows < 1 {
		rows = 1
	}
	small := downsample(gray, w, h, cols*2, rows*4)

	// Convert tone to ink coverage, then dither it into dots.
	//
	// The scale has to be taken from the reduced image, not the original.
	// Stippled artwork is very nearly pure black and pure white at full size,
	// so a threshold measured there says nothing useful about the continuous
	// midtones that averaging produces. Stretching the reduced image's own
	// range is what keeps the shading.
	level := stretch(small, cols*2, rows*4, pen.dark)

	// A hard cut is right for a flat stencil and wrong for anything shaded: it
	// discards every midtone and leaves the picture in pieces. Diffusing the
	// error turns tone into dot density instead — which is how stippled art
	// represents shading to begin with.
	on := dither(level, cols*2, rows*4)

	out := make([][]Cell, rows)
	for r := 0; r < rows; r++ {
		out[r] = make([]Cell, cols)
		for c := 0; c < cols; c++ {
			v, sum := 0, 0
			for _, d := range dots {
				y, x := r*4+d.dy, c*2+d.dx
				if on[y][x] {
					v |= d.bit
				}
				sum += int(level[y][x])
			}
			out[r][c] = Cell{R: rune(0x2800 + v), Level: uint8(sum / len(dots))}
		}
	}
	return out
}

// stretch maps the reduced image's own tonal range onto a full 0-255 ink
// scale, with 0 at the background end.
//
// Percentiles rather than the outright min and max, so a single stray pixel at
// either extreme cannot flatten everything between them.
func stretch(small [][]uint8, w, h int, inkIsDark bool) [][]uint8 {
	var hist [256]int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			hist[small[y][x]]++
		}
	}
	lo, hi := percentile(hist, w*h, 0.02), percentile(hist, w*h, 0.98)
	if hi <= lo {
		lo, hi = 0, 255
	}

	out := make([][]uint8, h)
	span := int(hi) - int(lo)
	for y := 0; y < h; y++ {
		out[y] = make([]uint8, w)
		for x := 0; x < w; x++ {
			v := int(small[y][x])
			if v < int(lo) {
				v = int(lo)
			}
			if v > int(hi) {
				v = int(hi)
			}
			n := (v - int(lo)) * 255 / span
			if inkIsDark {
				n = 255 - n
			}
			out[y][x] = uint8(n)
		}
	}
	return out
}

func percentile(hist [256]int, total int, p float64) uint8 {
	want := int(float64(total) * p)
	acc := 0
	for i, n := range hist {
		acc += n
		if acc >= want {
			return uint8(i)
		}
	}
	return 255
}

// dither converts an ink-coverage map into individual dots by Floyd-Steinberg
// error diffusion, so a half-lit region becomes half its dots rather than
// rounding wholesale to on or off.
func dither(level [][]uint8, w, h int) [][]bool {
	buf := make([][]float64, h)
	for y := 0; y < h; y++ {
		buf[y] = make([]float64, w)
		for x := 0; x < w; x++ {
			buf[y][x] = float64(level[y][x])
		}
	}
	out := make([][]bool, h)
	for y := 0; y < h; y++ {
		out[y] = make([]bool, w)
		for x := 0; x < w; x++ {
			old := buf[y][x]
			lit := old >= 128
			out[y][x] = lit
			var new float64
			if lit {
				new = 255
			}
			err := old - new
			spill(buf, w, h, x+1, y, err*7/16)
			spill(buf, w, h, x-1, y+1, err*3/16)
			spill(buf, w, h, x, y+1, err*5/16)
			spill(buf, w, h, x+1, y+1, err*1/16)
		}
	}
	return out
}

func spill(buf [][]float64, w, h, x, y int, err float64) {
	if x < 0 || x >= w || y < 0 || y >= h {
		return
	}
	buf[y][x] += err
}

// pen decides which side of the threshold counts as drawing rather than
// background, so a logo can be light-on-dark or dark-on-light without the
// renderer being told which.
type pen struct {
	threshold uint8
	dark      bool // true when the drawing is the darker of the two tones
}

func (p pen) is(v uint8) bool {
	if p.dark {
		return v < p.threshold
	}
	return v >= p.threshold
}

// level scales a pixel by how far it sits from the background, giving 0 at the
// background tone and 255 at the furthest extreme of the ink.
func (p pen) level(v uint8) uint8 {
	var num, den int
	if p.dark {
		num, den = int(p.threshold)-int(v), int(p.threshold)
	} else {
		num, den = int(v)-int(p.threshold), 255-int(p.threshold)
	}
	if num <= 0 || den <= 0 {
		return 0
	}
	if num >= den {
		return 255
	}
	return uint8(num * 255 / den)
}

// classify picks the ink threshold and works out which tone is the background.
//
// The threshold comes from Otsu's method, which finds the cut that best
// separates the image into two tonal groups — so a stippled drawing and a flat
// stencil both land sensibly without a hand-tuned constant. The border tells us
// which group is the background, since no sane logo runs its subject all the
// way to the edge on every side.
func classify(gray [][]uint8, w, h int) pen {
	var hist [256]int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			hist[gray[y][x]]++
		}
	}
	t := otsu(hist, w*h)

	sum, n := 0, 0
	for x := 0; x < w; x++ {
		sum += int(gray[0][x]) + int(gray[h-1][x])
		n += 2
	}
	for y := 0; y < h; y++ {
		sum += int(gray[y][0]) + int(gray[y][w-1])
		n += 2
	}
	borderIsDark := sum/n < int(t)

	// Ink is whichever side the border is not.
	return pen{threshold: t, dark: !borderIsDark}
}

// otsu returns the threshold maximising between-class variance.
func otsu(hist [256]int, total int) uint8 {
	if total == 0 {
		return 128
	}
	sum := 0
	for i, n := range hist {
		sum += i * n
	}
	var sumB, wB int
	best, bestVar := 128, -1.0
	for t := 0; t < 256; t++ {
		wB += hist[t]
		if wB == 0 {
			continue
		}
		wF := total - wB
		if wF == 0 {
			break
		}
		sumB += t * hist[t]
		mB := float64(sumB) / float64(wB)
		mF := float64(sum-sumB) / float64(wF)
		if v := float64(wB) * float64(wF) * (mB - mF) * (mB - mF); v > bestVar {
			bestVar, best = v, t
		}
	}
	return uint8(best)
}

func decode() ([][]uint8, int, int) {
	img, err := jpeg.Decode(bytes.NewReader(source))
	if err != nil {
		return nil, 0, 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	gray := make([][]uint8, h)

	// Reading pixels through image.Image costs an interface call and a colour
	// conversion each time, which dominates the whole render for a picture
	// this size. JPEG decodes to YCbCr, whose Y plane is already the luma we
	// want, so the common case copies rows straight out of it.
	switch src := img.(type) {
	case *image.YCbCr:
		for y := 0; y < h; y++ {
			off := src.YOffset(b.Min.X, b.Min.Y+y)
			gray[y] = append([]uint8(nil), src.Y[off:off+w]...)
		}
	case *image.Gray:
		for y := 0; y < h; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			gray[y] = append([]uint8(nil), src.Pix[off:off+w]...)
		}
	default:
		for y := 0; y < h; y++ {
			gray[y] = make([]uint8, w)
			for x := 0; x < w; x++ {
				gray[y][x] = luma(img, b.Min.X+x, b.Min.Y+y)
			}
		}
	}
	return gray, w, h
}

func luma(img image.Image, x, y int) uint8 {
	r, g, bl, _ := img.At(x, y).RGBA()
	// Rec. 601 luma, on the 16-bit values At returns.
	return uint8((299*int(r>>8) + 587*int(g>>8) + 114*int(bl>>8)) / 1000)
}

// trim crops away the background margin so the drawing fills the space it is
// given.
func trim(gray [][]uint8, w, h int, p pen) ([][]uint8, int, int) {
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !p.is(gray[y][x]) {
				continue
			}
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < minX || maxY < minY {
		return gray, w, h // no ink at all; leave it alone
	}
	nw, nh := maxX-minX+1, maxY-minY+1
	out := make([][]uint8, nh)
	for y := 0; y < nh; y++ {
		out[y] = gray[minY+y][minX : maxX+1]
	}
	return out, nw, nh
}

// downsample area-averages into the target grid.
//
// Averaging rather than sampling is what makes stippled artwork survive: the
// dots that make up a stroke are averaged back into the tone they were meant to
// represent, instead of being sampled at random and turning to noise.
func downsample(src [][]uint8, w, h, tw, th int) [][]uint8 {
	dst := make([][]uint8, th)
	for y := 0; y < th; y++ {
		dst[y] = make([]uint8, tw)
		y0, y1 := y*h/th, (y+1)*h/th
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < tw; x++ {
			x0, x1 := x*w/tw, (x+1)*w/tw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			sum, n := 0, 0
			for yy := y0; yy < y1 && yy < h; yy++ {
				for xx := x0; xx < x1 && xx < w; xx++ {
					sum += int(src[yy][xx])
					n++
				}
			}
			if n > 0 {
				dst[y][x] = uint8(sum / n)
			}
		}
	}
	return dst
}
