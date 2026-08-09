package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Column padding must measure visible characters, not bytes: a colorized cell
// carries invisible escape sequences, and a branch name may be non-ASCII.
func TestWidthIgnoresAnsiAndCountsRunes(t *testing.T) {
	SetColor(true)
	defer SetColor(false)

	if got := Width(Green("ok")); got != 2 {
		t.Errorf("Width of a colorized string = %d, want 2", got)
	}
	if got := Width("↑2↓4"); got != 4 {
		t.Errorf("Width of multi-byte runes = %d, want 4", got)
	}
	if got := Width("plain"); got != 5 {
		t.Errorf("Width = %d, want 5", got)
	}
}

func TestPadUsesVisibleWidth(t *testing.T) {
	SetColor(true)
	defer SetColor(false)

	padded := Pad(Green("ok"), 5)
	if !strings.HasSuffix(padded, "   ") {
		t.Errorf("Pad did not add 3 trailing spaces: %q", padded)
	}
	if Width(padded) != 5 {
		t.Errorf("padded visible width = %d, want 5", Width(padded))
	}
}

func TestNoColorDisablesEscapes(t *testing.T) {
	SetColor(false)
	if got := Green("ok"); got != "ok" {
		t.Errorf("colour emitted while disabled: %q", got)
	}
}

func TestAge(t *testing.T) {
	now := time.Now()
	cases := []struct {
		when time.Time
		want string
	}{
		{time.Time{}, ""},
		{now.Add(-30 * time.Second), "just now"},
		{now.Add(-12 * time.Minute), "12m ago"},
		{now.Add(-3 * time.Hour), "3h ago"},
		{now.Add(-2 * 24 * time.Hour), "2d ago"},
	}
	for _, tc := range cases {
		if got := Age(tc.when); got != tc.want {
			t.Errorf("Age(%v) = %q, want %q", tc.when, got, tc.want)
		}
	}
}

func TestPlural(t *testing.T) {
	if Plural(1) != "" {
		t.Error("1 should not be pluralised")
	}
	for _, n := range []int{0, 2, 12} {
		if Plural(n) != "s" {
			t.Errorf("%d should be pluralised", n)
		}
	}
}

// The artwork's shading must degrade rather than disappear: 24-bit terminals
// get a full grey ramp, 256-colour terminals xterm's greyscale cube, 16-colour
// terminals plain and bold white, and everything else no escapes at all.
func TestGlowDegradesByLevel(t *testing.T) {
	defer SetColor(false)

	for _, tc := range []struct {
		level Level
		want  string
	}{
		{LevelTrue, "\x1b[38;2;"},
		{Level256, "\x1b[38;5;"},
		{LevelBasic, "\x1b[37m"},
	} {
		SetLevel(tc.level)
		got := Glow(0, "art")
		if !strings.HasPrefix(got, tc.want) {
			t.Errorf("level %d: Glow = %q, want prefix %q", tc.level, got, tc.want)
		}
		if Width(got) != 3 {
			t.Errorf("level %d: Glow changed visible width to %d", tc.level, Width(got))
		}
	}

	// Brightness must actually increase across the ramp, or the "glow" is a
	// flat fill with extra escape sequences.
	SetLevel(LevelTrue)
	var last int
	for b := 0; b < GlowSteps; b++ {
		var r, g, bl int
		if _, err := fmt.Sscanf(Glow(b, "x"), "\x1b[38;2;%d;%d;%dm", &r, &g, &bl); err != nil {
			t.Fatalf("bucket %d: unparseable escape %q", b, Glow(b, "x"))
		}
		if b > 0 && r <= last {
			t.Errorf("bucket %d is no brighter than %d (%d vs %d)", b, b-1, r, last)
		}
		last = r
	}

	SetLevel(LevelNone)
	if got := Glow(4, "art"); got != "art" {
		t.Errorf("LevelNone emitted escapes: %q", got)
	}
	if got := Bright("wsg"); got != "wsg" {
		t.Errorf("LevelNone Bright emitted escapes: %q", got)
	}
}

func TestGlowBucketCoversTheRange(t *testing.T) {
	if got := GlowBucket(0); got != 0 {
		t.Errorf("GlowBucket(0) = %d, want 0", got)
	}
	if got := GlowBucket(255); got != GlowSteps-1 {
		t.Errorf("GlowBucket(255) = %d, want %d", got, GlowSteps-1)
	}
	prev := -1
	for v := 0; v < 256; v++ {
		b := GlowBucket(uint8(v))
		if b < prev {
			t.Fatalf("GlowBucket is not monotonic at %d", v)
		}
		if b < 0 || b >= GlowSteps {
			t.Fatalf("GlowBucket(%d) = %d, out of range", v, b)
		}
		prev = b
	}
}
