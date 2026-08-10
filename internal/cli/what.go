package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageWhat = `usage: wsg what [--json]

Answers "where am I": the repository, the folder and branch you are standing
in, how that folder stands, and how the workspace around it looks.

  --json   structured output on stdout, human text on stderr
`

// whatLabel is the width of the label column. Wide enough for the longest
// label, narrow enough that the values still start near the left margin.
const whatLabel = 12

type jsonWhat struct {
	Workspace string `json:"workspace"`
	URL       string `json:"url,omitempty"`
	Root      string `json:"root"`
	Base      string `json:"base"`
	Worktrees int    `json:"worktrees"`
	InFolder  bool   `json:"in_folder"`

	Dir      string `json:"dir,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Dirty    int    `json:"dirty"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Upstream string `json:"upstream,omitempty"`
	Detached bool   `json:"detached"`

	LastFetch string `json:"last_fetch,omitempty"`
}

func cmdWhat(args []string) error {
	fs := flagSet("what")
	asJSON := fs.Bool("json", false, "structured output")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return wsgerr.Misusef("what takes no arguments")
	}

	// Read-only: no lock, so this stays instant while a switch is installing.
	w, err := open()
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()

	trees, err := w.Trees()
	if err != nil {
		return err
	}
	cur, inFolder := w.TreeContaining(cwd)
	if inFolder {
		loaded := []workspace.Tree{*cur}
		w.LoadStatus(loaded)
		cur = &loaded[0]
	}

	if *asJSON {
		return whatJSON(w, trees, cur, inFolder)
	}
	whatHuman(w, trees, cur, inFolder)
	return nil
}

func whatHuman(w *workspace.Workspace, trees []workspace.Tree, cur *workspace.Tree, inFolder bool) {
	ui.Println()
	title := "  " + ui.Bright(w.Name())
	if url := w.Config.Repo.URL; url != "" {
		title += "   " + ui.Dim(url)
	}
	ui.Println(title)
	ui.Println()

	if inFolder {
		row("here", ui.Bold(cur.Dir)+ui.Dim("  ·  branch ")+cur.Branch)
		row("state", verboseState(cur))
	} else {
		row("here", ui.Dim("at the workspace root, not in a folder"))
		row("", ui.Dim("wsg switch <branch>  to enter one"))
	}

	row("workspace", tilde(w.Root))
	row("", fmt.Sprintf("%d worktree%s", len(trees), ui.Plural(len(trees)))+
		ui.Dim("  ·  base ")+w.Base())

	if t := w.LastFetch(); !t.IsZero() {
		row("fetched", ui.Dim(ui.Age(t)))
	}
	ui.Println()
}

// verboseState spells out what the tight one-line form in switch abbreviates.
// A card has room to name the upstream, and "behind origin/feat/auth" answers
// the question that "↓2" only hints at.
func verboseState(t *workspace.Tree) string {
	var parts []string
	if t.Dirty > 0 {
		parts = append(parts, ui.Yellow(fmt.Sprintf("%d changed", t.Dirty)))
	} else {
		parts = append(parts, "clean")
	}

	switch {
	case t.Detached:
		parts = append(parts, ui.Dim("detached HEAD"))
	case t.Upstream == "":
		parts = append(parts, ui.Dim("no upstream — never pushed"))
	case t.UpstreamGone:
		parts = append(parts, ui.Red("upstream "+t.Upstream+" is gone"))
	case t.Ahead > 0 && t.Behind > 0:
		parts = append(parts, fmt.Sprintf("↑%d ahead, ↓%d behind ", t.Ahead, t.Behind)+ui.Dim(t.Upstream))
	case t.Ahead > 0:
		parts = append(parts, fmt.Sprintf("↑%d ahead of ", t.Ahead)+ui.Dim(t.Upstream))
	case t.Behind > 0:
		parts = append(parts, fmt.Sprintf("↓%d behind ", t.Behind)+ui.Dim(t.Upstream))
	default:
		parts = append(parts, ui.Dim("up to date with "+t.Upstream))
	}
	return strings.Join(parts, ui.Dim("  ·  "))
}

func row(label, value string) {
	ui.Printf("  %s  %s\n", ui.Dim(ui.Pad(label, whatLabel)), value)
}

// tilde shortens a path under the home directory, which is where workspaces
// almost always live and where the absolute form is pure noise.
func tilde(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return p
}

func whatJSON(w *workspace.Workspace, trees []workspace.Tree, cur *workspace.Tree, inFolder bool) error {
	out := jsonWhat{
		Workspace: w.Name(),
		URL:       w.Config.Repo.URL,
		Root:      w.Root,
		Base:      w.Base(),
		Worktrees: len(trees),
		InFolder:  inFolder,
	}
	if inFolder {
		out.Dir, out.Branch = cur.Dir, cur.Branch
		out.Dirty, out.Ahead, out.Behind = cur.Dirty, cur.Ahead, cur.Behind
		out.Upstream, out.Detached = cur.Upstream, cur.Detached
	}
	if t := w.LastFetch(); !t.IsZero() {
		out.LastFetch = t.UTC().Format("2006-01-02T15:04:05Z")
	}
	return writeJSON(out)
}
