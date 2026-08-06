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
	// LevelTrue is 24-bit colour, which renders the brand orange exactly.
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

// The brand orange, sampled from the project logo: #EF7629. Terminals that
// cannot show it fall back to the nearest xterm-256 orange, then to plain
// yellow, so the splash still reads on a 16-colour tty over ssh.
const (
	accentTrue    = "\x1b[38;2;239;118;41m"
	accent256     = "\x1b[38;5;208m"
	accentDimTrue = "\x1b[38;2;158;78;27m"
	accentDim256  = "\x1b[38;5;130m"
)

// Accent paints text in the brand orange.
func Accent(s string) string {
	if s == "" {
		return s
	}
	switch level {
	case LevelTrue:
		return accentTrue + s + string(reset)
	case Level256:
		return accent256 + s + string(reset)
	case LevelBasic:
		return string(yellow) + s + string(reset)
	default:
		return s
	}
}

// AccentDim paints text in a muted orange, for supporting detail that should
// still read as part of the brand.
func AccentDim(s string) string {
	if s == "" {
		return s
	}
	switch level {
	case LevelTrue:
		return accentDimTrue + s + string(reset)
	case Level256:
		return accentDim256 + s + string(reset)
	case LevelBasic:
		return string(dim) + s + string(reset)
	default:
		return s
	}
}

// AccentBold paints text in the brand orange, emboldened. Used for the
// wordmark, which is the one thing on the splash that should shout.
func AccentBold(s string) string {
	if s == "" || level == LevelNone {
		return s
	}
	return string(bold) + Accent(s)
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
