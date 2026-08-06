package ui

import (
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

// The brand orange must degrade rather than disappear: 24-bit terminals get
// the exact logo colour, 256-colour terminals the nearest orange, 16-colour
// terminals plain yellow, and everything else no escapes at all.
func TestAccentDegradesByLevel(t *testing.T) {
	defer SetColor(false)

	cases := []struct {
		level Level
		want  string
	}{
		{LevelTrue, "\x1b[38;2;239;118;41m"},
		{Level256, "\x1b[38;5;208m"},
		{LevelBasic, "\x1b[33m"},
	}
	for _, tc := range cases {
		SetLevel(tc.level)
		got := Accent("wsg")
		if !strings.HasPrefix(got, tc.want) {
			t.Errorf("level %d: Accent = %q, want prefix %q", tc.level, got, tc.want)
		}
		if !strings.HasSuffix(got, "\x1b[0m") {
			t.Errorf("level %d: Accent did not reset: %q", tc.level, got)
		}
		if Width(got) != 3 {
			t.Errorf("level %d: Accent changed visible width to %d", tc.level, Width(got))
		}
	}

	SetLevel(LevelNone)
	if got := Accent("wsg"); got != "wsg" {
		t.Errorf("LevelNone emitted escapes: %q", got)
	}
	if got := AccentBold("wsg"); got != "wsg" {
		t.Errorf("LevelNone AccentBold emitted escapes: %q", got)
	}
}
