// Package ui handles all human-facing output. The rule everywhere in wsg is
// that human text goes to stderr and machine output (--json, wsg path) goes to
// stdout, so a script can consume stdout without filtering.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Status symbols used by sync, pull and clean reports.
const (
	SymOK      = "✓"
	SymSkip    = "⊘"
	SymWarn    = "⚠"
	SymGone    = "✗"
	SymCurrent = "●"
	SymPruned  = "·"
)

// Level is how much colour the destination terminal can take.
type Level int

const (
	// LevelNone emits no escape sequences at all.
	LevelNone Level = iota
	// LevelBasic is the 16 ANSI colours every terminal has had since 1979.
	LevelBasic
	// Level256 is the xterm-256 palette.
	Level256
	// LevelTrue is 24-bit colour, which gives the artwork a full grey ramp.
	LevelTrue
)

var (
	// Out is machine-readable output. Never colorized, never decorated.
	Out io.Writer = os.Stdout
	// Err is human-readable output.
	Err io.Writer = os.Stderr

	level Level
)

func init() { level = detectLevel() }

func detectLevel() Level {
	if os.Getenv("NO_COLOR") != "" {
		return LevelNone
	}
	term := os.Getenv("TERM")
	if term == "dumb" {
		return LevelNone
	}
	f, ok := Err.(*os.File)
	if !ok {
		return LevelNone
	}
	st, err := f.Stat()
	if err != nil {
		return LevelNone
	}
	// A character device is a terminal for our purposes. /dev/null also
	// qualifies, but nobody reads escape codes out of /dev/null.
	if st.Mode()&os.ModeCharDevice == 0 {
		return LevelNone
	}

	switch os.Getenv("COLORTERM") {
	case "truecolor", "24bit":
		return LevelTrue
	}
	if strings.Contains(term, "256") {
		return Level256
	}
	return LevelBasic
}

// SetColor forces colorization on or off, overriding terminal detection.
func SetColor(on bool) {
	if on {
		level = LevelBasic
		return
	}
	level = LevelNone
}

// SetLevel pins the colour depth, for tests and for a future --color flag.
func SetLevel(l Level) { level = l }

// CurrentLevel reports the colour depth in use.
func CurrentLevel() Level { return level }

// ColorEnabled reports whether any ANSI sequences are being emitted.
func ColorEnabled() bool { return level > LevelNone }

type style string

const (
	reset  style = "\x1b[0m"
	bold   style = "\x1b[1m"
	dim    style = "\x1b[2m"
	red    style = "\x1b[31m"
	green  style = "\x1b[32m"
	yellow style = "\x1b[33m"
	blue   style = "\x1b[34m"
	cyan   style = "\x1b[36m"
)

func paint(s style, text string) string {
	if level == LevelNone || text == "" {
		return text
	}
	return string(s) + text + string(reset)
}

func Bold(s string) string   { return paint(bold, s) }
func Dim(s string) string    { return paint(dim, s) }
func Red(s string) string    { return paint(red, s) }
func Green(s string) string  { return paint(green, s) }
func Yellow(s string) string { return paint(yellow, s) }
func Blue(s string) string   { return paint(blue, s) }
func Cyan(s string) string   { return paint(cyan, s) }

// Bright paints text in the strongest white the terminal has. Used for the
// wordmark and for the few words on the splash that should carry weight, so
// the whole screen stays in the monochrome register the artwork sets.
func Bright(s string) string {
	if s == "" || level == LevelNone {
		return s
	}
	switch level {
	case LevelTrue:
		return "\x1b[1;38;2;255;255;255m" + s + string(reset)
	case Level256:
		return "\x1b[1;38;5;255m" + s + string(reset)
	default:
		return "\x1b[1;37m" + s + string(reset)
	}
}

// GlowSteps is how many distinct shades Glow renders. Quantising lets the
// caller merge neighbouring cells of equal brightness into one escape
// sequence instead of one per character.
const GlowSteps = 8

// GlowBucket maps a 0-255 intensity onto one of GlowSteps shades.
func GlowBucket(intensity uint8) int {
	b := int(intensity) * GlowSteps / 256
	if b >= GlowSteps {
		b = GlowSteps - 1
	}
	return b
}

// Glow paints artwork in white, brightening with intensity so dense strokes
// burn out and faint ones fall away into the background. Passing a bucket from
// GlowBucket rather than a raw intensity keeps runs of equal shade together.
//
// The ramp is deliberately steep at the top: most of an image's cells sit in
// the middle, and letting them all render near-white flattens the picture.
func Glow(bucket int, s string) string {
	if s == "" || level == LevelNone {
		return s
	}
	if bucket < 0 {
		bucket = 0
	}
	if bucket >= GlowSteps {
		bucket = GlowSteps - 1
	}
	switch level {
	case LevelTrue:
		// 70 → 255 across the ramp, eased so the bright end separates.
		v := 70 + (185*bucket)/(GlowSteps-1)
		return "\x1b[38;2;" + itoa(v) + ";" + itoa(v) + ";" + itoa(min(255, v+6)) + "m" + s + string(reset)
	case Level256:
		// xterm's 24-step grayscale ramp runs 232 (near black) to 255 (white).
		v := 236 + (19*bucket)/(GlowSteps-1)
		return "\x1b[38;5;" + itoa(v) + "m" + s + string(reset)
	default:
		if bucket >= GlowSteps/2 {
			return "\x1b[1;37m" + s + string(reset)
		}
		return "\x1b[37m" + s + string(reset)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [3]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// Printf writes human output to stderr.
func Printf(format string, args ...any) {
	fmt.Fprintf(Err, format, args...)
}

// Println writes a human line to stderr.
func Println(args ...any) {
	fmt.Fprintln(Err, args...)
}

// Warnf prints a warning line prefixed with ⚠.
func Warnf(format string, args ...any) {
	fmt.Fprintf(Err, "%s %s\n", Yellow(SymWarn), fmt.Sprintf(format, args...))
}

// Errorf prints an error line prefixed with ✗.
func Errorf(format string, args ...any) {
	fmt.Fprintf(Err, "%s %s\n", Red(SymGone), fmt.Sprintf(format, args...))
}

// Okf prints a success line prefixed with ✓.
func Okf(format string, args ...any) {
	fmt.Fprintf(Err, "%s %s\n", Green(SymOK), fmt.Sprintf(format, args...))
}

// Hintf prints an indented suggestion under a preceding message.
func Hintf(format string, args ...any) {
	fmt.Fprintf(Err, "  %s\n", Dim(fmt.Sprintf(format, args...)))
}

// Width returns the visible width of s, ignoring ANSI escape sequences so that
// colorized cells still pad correctly.
func Width(s string) int {
	n, inEsc := 0, false
	for _, r := range s {
		switch {
		case inEsc:
			if r == 'm' {
				inEsc = false
			}
		case r == '\x1b':
			inEsc = true
		default:
			n++
		}
	}
	if n == 0 {
		return utf8.RuneCountInString(s)
	}
	return n
}

// Pad right-pads s with spaces to the given visible width.
func Pad(s string, w int) string {
	if d := w - Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// PadLeft left-pads s with spaces to the given visible width.
func PadLeft(s string, w int) string {
	if d := w - Width(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

// Age renders a duration the way `wsg ls` wants it: coarse, single-unit, and
// never wider than a few characters.
func Age(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return fmt.Sprintf("%dy ago", int(d.Hours()/24/365))
	}
}

// Plural returns "s" unless n is 1, for building "3 commits" / "1 commit".
func Plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Block prints captured sub-process output as clearly subordinate: indented,
// dimmed, and fenced so it cannot be mistaken for wsg's own voice.
//
// Long output is trimmed from the front — a failure explains itself at the end,
// and the first two hundred lines of a package manager warming up do not.
func Block(text string) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return
	}
	const maxLines = 40
	trimmed := 0
	if len(lines) > maxLines {
		trimmed = len(lines) - maxLines
		lines = lines[trimmed:]
	}
	rule := Dim("  " + strings.Repeat("─", 46))
	fmt.Fprintln(Err, rule)
	if trimmed > 0 {
		fmt.Fprintf(Err, "  %s\n", Dim(fmt.Sprintf("… %d earlier lines omitted", trimmed)))
	}
	for _, l := range lines {
		fmt.Fprintf(Err, "  %s\n", Dim(l))
	}
	fmt.Fprintln(Err, rule)
}
