package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
)

// The two cats from the project logo: a bat-eared one with the emblem on its
// chest, and one wearing a bow.
//
// This is drawn by hand rather than traced from the logo. The artwork is
// stippled — its lines are made of scattered dots — so every downscale to
// terminal size averages into grey mush, whatever the dithering. A deliberate
// 26-column drawing reads at a glance where a faithful one does not.
var catArt = []string{
	`   /\    /\       /\_/\   `,
	`  /  \__/  \   ⋈ ( ◉ᴥ◉ )  `,
	` ( ◉   ᴥ   ◉ )    > ‿ <   `,
	`  \    ‿    /    /|   |\  `,
	`  /|‾‾(▼)‾‾|\   (_|   |_) `,
	` (_|_______|_)            `,
}

// wordmark is "wsg" in a block face, sized to stand beside the cats.
var wordmark = []string{
	`██╗    ██╗███████╗ ██████╗ `,
	`██║    ██║██╔════╝██╔════╝ `,
	`██║ █╗ ██║███████╗██║  ███╗`,
	`██║███╗██║╚════██║██║   ██║`,
	`╚███╔███╔╝███████║╚██████╔╝`,
	` ╚══╝╚══╝ ╚══════╝ ╚═════╝ `,
}

// featured is the short list the splash shows. The full set is behind --help;
// a welcome screen that lists all eleven commands teaches nothing about which
// ones matter.
//
// Ordered so the two rendered columns each read top-to-bottom: the left column
// is the things that make and move folders, the right is the things that
// inspect and tidy them.
var featured = [][2]string{
	{"init", "set up a workspace here"},
	{"switch", "jump to a branch's folder"},
	{"path", "print a folder's path"},

	{"ls", "list every worktree"},
	{"sync", "catch everything up"},
	{"delete", "remove a folder"},
}

const tagline = "one folder per branch. work on everything at once."

// splash renders the welcome screen shown for a bare `wsg`.
//
// It goes to stdout and exits zero: this is the output the user asked for, not
// a complaint about a missing argument.
func splash() error {
	var b strings.Builder

	for i := range catArt {
		b.WriteString("  ")
		b.WriteString(ui.Accent(catArt[i]))
		b.WriteString("  ")
		b.WriteString(ui.AccentBold(wordmark[i]))
		b.WriteString("\n")
	}

	b.WriteString("\n  ")
	b.WriteString(ui.Dim(tagline))
	b.WriteString(ui.Dim("  ·  "))
	b.WriteString(ui.AccentDim(versionShort()))
	b.WriteString("\n\n")

	// Two columns, so the six commands read as one compact block.
	nameW, descW := 0, 0
	for _, c := range featured {
		nameW = max(nameW, len(c[0]))
		descW = max(descW, len(c[1]))
	}
	half := (len(featured) + 1) / 2
	for i := 0; i < half; i++ {
		line := "  " + commandCell(featured[i], nameW, descW)
		if j := i + half; j < len(featured) {
			line += "   " + commandCell(featured[j], nameW, descW)
		}
		b.WriteString(trimRight(line))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(contextLine())
	b.WriteString("\n  ")
	b.WriteString(ui.Dim("wsg <command> --help") + ui.Dim("  ·  ") + ui.Dim("11 commands in total"))
	b.WriteString("\n")

	fmt.Fprint(ui.Out, b.String())
	return nil
}

func commandCell(c [2]string, nameW, descW int) string {
	return ui.Pad(ui.Bold(c[0]), nameW) + "  " + ui.Pad(ui.Dim(c[1]), descW)
}

// contextLine tells the user where they are standing. Inside a workspace that
// is a live summary; outside one it is the command that creates a workspace.
//
// Every lookup here is best-effort: the splash must still render in a broken or
// half-built workspace rather than turning a welcome screen into an error.
func contextLine() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "  " + ui.Dim("wsg init <url>") + ui.Dim("   to create a workspace")
	}
	w, err := workspace.Open(cwd)
	if err != nil {
		return "  " + ui.Dim("no workspace here — ") + ui.Accent("wsg init <url>") + ui.Dim(" to make one")
	}

	trees, err := w.Trees()
	if err != nil || len(trees) == 0 {
		return "  " + ui.Accent(w.Name()) + ui.Dim(" · no worktrees yet")
	}

	parts := []string{
		ui.Accent(w.Name()),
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
	return "  " + strings.Join(parts, ui.Dim(" · "))
}
