package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/SiddarthAA/wsg/internal/logo"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
)

// logoCols is how wide the logo is drawn. Braille packs a 2x4 pixel grid into
// every cell, so twenty columns carry forty by eighty pixels of detail — enough
// for the artwork to read at a glance without the splash filling the screen.
const logoCols = 20

// wordmark is "wsg" drawn in block characters, with the g's descender hanging
// below the baseline. Every row is padded to the same width so the block stays
// rectangular and text lays out beside it cleanly.
var wordmark = []string{
	`                   ▄▄`,
	`▀█▄ █▄ ██▀▄██▀█ ▄████`,
	` ██▄██▄██ ▀███▄ ██ ██`,
	`  ▀██▀██▀█▄▄██▀▄▀████`,
	`                   ██`,
	`                 ▀▀▀ `,
}

// versionRow is the wordmark line the version string is appended to: the one
// carrying the most ink, which is the visual baseline rather than a descender.
var versionRow = densestRow(wordmark)

func densestRow(block []string) int {
	best, bestInk := 0, -1
	for i, l := range block {
		ink := 0
		for _, r := range l {
			if r != ' ' {
				ink++
			}
		}
		if ink > bestInk {
			best, bestInk = i, ink
		}
	}
	return best
}

// featured is the short list the splash shows. The full set is behind --help;
// a welcome screen that lists all eleven commands teaches nothing about which
// ones matter.
var featured = [][2]string{
	{"init", "set up a workspace here"},
	{"switch", "jump to a branch's folder"},
	{"ls", "list every worktree"},
	{"sync", "catch everything up"},
	{"path", "print a folder's path"},
	{"delete", "remove a folder"},
}

const tagline = "one folder per branch. work on everything at once."

// splash renders the welcome screen shown for a bare `wsg`.
//
// It goes to stdout and exits zero: this is the output the user asked for, not
// a complaint about a missing argument.
func splash() error {
	art := glowArt(logo.RenderCells(logoCols))
	lines := sideBySide(art, logoCols, textBlock(), 3)
	fmt.Fprintln(ui.Out, strings.Join(lines, "\n"))
	return nil
}

// glowArt shades each row by ink density, so the artwork reads with depth
// rather than as a flat silhouette.
//
// Cells of equal brightness are emitted as one run, which turns what would be
// one escape sequence per character into a handful per line.
func glowArt(rows [][]logo.Cell) []string {
	out := make([]string, len(rows))
	var b strings.Builder
	for i, row := range rows {
		b.Reset()
		for j := 0; j < len(row); {
			bucket := ui.GlowBucket(row[j].Level)
			k := j
			for k < len(row) && ui.GlowBucket(row[k].Level) == bucket {
				k++
			}
			run := make([]rune, 0, k-j)
			for _, c := range row[j:k] {
				run = append(run, c.R)
			}
			b.WriteString(ui.Glow(bucket, string(run)))
			j = k
		}
		out[i] = b.String()
	}
	return out
}

// textBlock is everything that sits to the right of the logo.
//
// The commands run in a single column rather than two. The logo is portrait, so
// the text has height to spare and no need to buy it back by going wide — and
// two columns pushed the whole splash past eighty characters.
func textBlock() []string {
	out := make([]string, 0, len(wordmark)+len(featured)+6)
	for i, l := range wordmark {
		line := ui.Bright(l)
		if i == versionRow {
			line += "  " + ui.Dim(versionShort())
		}
		out = append(out, line)
	}
	out = append(out, "", ui.Dim(tagline), "")

	nameW := 0
	for _, c := range featured {
		nameW = max(nameW, len(c[0]))
	}
	for _, c := range featured {
		out = append(out, ui.Pad(ui.Bold(c[0]), nameW)+"  "+ui.Dim(c[1]))
	}

	return append(out,
		"",
		contextLine(),
		ui.Dim("wsg <command> --help")+ui.Dim("  ·  ")+
			ui.Dim(fmt.Sprintf("%d commands in total", len(commands()))),
	)
}

// sideBySide lays the text out to the right of the artwork, centring the
// shorter of the two blocks against the taller one.
//
// Every line of art is exactly leftWidth runes wide — braille pads with U+2800
// rather than leaving lines short — so the text column starts at a fixed offset
// without any measuring.
func sideBySide(left []string, leftWidth int, right []string, gap int) []string {
	pad := strings.Repeat(" ", gap)
	blank := strings.Repeat(string(logo.Blank), leftWidth)

	height := max(len(left), len(right))
	leftTop := (height - len(left)) / 2
	rightTop := (height - len(right)) / 2

	out := make([]string, 0, height+2)
	out = append(out, "")
	for i := 0; i < height; i++ {
		l, r := blank, ""
		if j := i - leftTop; j >= 0 && j < len(left) {
			l = left[j]
		}
		if j := i - rightTop; j >= 0 && j < len(right) {
			r = right[j]
		}
		out = append(out, trimRight("  "+l+pad+r))
	}
	return append(out, "")
}

// contextLine tells the user where they are standing. Inside a workspace that
// is a live summary; outside one it is the command that creates a workspace.
//
// Every lookup here is best-effort: the splash must still render in a broken or
// half-built workspace rather than turning a welcome screen into an error.
func contextLine() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ui.Dim("wsg init <url>") + ui.Dim("   to create a workspace")
	}
	w, err := workspace.Open(cwd)
	if err != nil {
		return ui.Dim("no workspace here — ") + ui.Bright("wsg init <url>") + ui.Dim(" to make one")
	}

	trees, err := w.Trees()
	if err != nil || len(trees) == 0 {
		return ui.Bright(w.Name()) + ui.Dim(" · no worktrees yet")
	}

	parts := []string{
		ui.Bright(w.Name()),
		ui.Dim(fmt.Sprintf("%d worktree%s", len(trees), ui.Plural(len(trees)))),
	}
	if cur, ok := w.TreeContaining(cwd); ok {
		loaded := []workspace.Tree{*cur}
		w.LoadStatus(loaded)
		t := &loaded[0]
		state := "clean"
		if t.Dirty > 0 {
			state = fmt.Sprintf("%d changed", t.Dirty)
		}
		parts = append(parts, ui.Dim("on ")+ui.Bold(t.Dir)+ui.Dim(" ("+state+")"))
	}
	return strings.Join(parts, ui.Dim(" · "))
}
