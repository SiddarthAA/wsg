package logo

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// Text is laid out beside the logo, so every line must be exactly cols runes.
// A ragged block would skew the whole splash header.
func TestRenderIsRectangular(t *testing.T) {
	for _, cols := range []int{8, 16, 20, 28, 40} {
		art := Render(cols)
		if len(art) == 0 {
			t.Fatalf("Render(%d) returned nothing", cols)
		}
		for i, line := range art {
			if n := utf8.RuneCountInString(line); n != cols {
				t.Errorf("Render(%d) row %d has %d runes, want %d", cols, i, n, cols)
			}
		}
	}
}

// A braille dot and a terminal cell share an aspect ratio, so the rendered
// block should keep the source image's proportions rather than squashing it.
func TestRenderKeepsAspect(t *testing.T) {
	const cols = 20
	art := Render(cols)
	rows := len(art)
	// The logo is portrait, so it must come out taller than it is wide.
	if rows <= cols/2 {
		t.Errorf("portrait logo rendered %d rows for %d cols; looks squashed", rows, cols)
	}
	if rows > cols*3 {
		t.Errorf("portrait logo rendered %d rows for %d cols; looks stretched", rows, cols)
	}
}

// The point of the render is ink. A block of empty braille cells would pass
// every structural check above while showing nothing at all.
func TestRenderHasInk(t *testing.T) {
	art := Render(20)
	var ink, total int
	for _, line := range art {
		for _, r := range line {
			total++
			if r != Blank {
				ink++
			}
		}
	}
	if total == 0 {
		t.Fatal("no cells rendered")
	}
	ratio := float64(ink) / float64(total)
	if ratio < 0.25 || ratio > 0.9 {
		t.Errorf("ink coverage %.0f%% looks wrong for this logo", ratio*100)
	}
}

func TestRenderRejectsNonsenseWidths(t *testing.T) {
	for _, cols := range []int{0, -1, -100} {
		if art := Render(cols); art != nil {
			t.Errorf("Render(%d) = %v, want nil", cols, art)
		}
	}
}

// Rendering happens on every bare `wsg`, so it must stay cheap.
func BenchmarkRender(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Render(20)
	}
}

// TestDump prints the artwork so it can be eyeballed:
//
//	go test ./internal/logo -run TestDump -v
func TestDump(t *testing.T) {
	if os.Getenv("LOGO_DUMP") == "" && !testing.Verbose() {
		t.Skip("set -v or LOGO_DUMP=1 to see the artwork")
	}
	for _, cols := range []int{16, 20, 24} {
		art := Render(cols)
		t.Logf("%d cols x %d rows:\n%s", cols, len(art), strings.Join(art, "\n"))
	}
}

func BenchmarkDecode(b *testing.B) {
	for i := 0; i < b.N; i++ {
		decode()
	}
}

func BenchmarkClassify(b *testing.B) {
	gray, w, h := decode()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		classify(gray, w, h)
	}
}
