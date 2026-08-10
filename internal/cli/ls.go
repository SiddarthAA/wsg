package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageLs = `usage: wsg ls [--json]

Lists every worktree with its branch, uncommitted file count, ahead/behind
counts and last commit age. A dot marks the folder you are in.

  --json   structured output on stdout, human text on stderr
`

type jsonTree struct {
	Dir          string `json:"dir"`
	Branch       string `json:"branch"`
	Path         string `json:"path"`
	Current      bool   `json:"current"`
	Dirty        int    `json:"dirty"`
	Ahead        int    `json:"ahead"`
	Behind       int    `json:"behind"`
	Upstream     string `json:"upstream,omitempty"`
	UpstreamGone bool   `json:"upstream_gone"`
	Detached     bool   `json:"detached"`
	Prunable     bool   `json:"prunable"`
	LastCommit   string `json:"last_commit,omitempty"`
}

type jsonLs struct {
	Workspace string     `json:"workspace"`
	Root      string     `json:"root"`
	Base      string     `json:"base"`
	Worktrees []jsonTree `json:"worktrees"`
}

func cmdLs(args []string) error {
	fs := flagSet("ls")
	asJSON := fs.Bool("json", false, "structured output")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return wsgerr.Misusef("ls takes no arguments")
	}

	// Read-only: no lock.
	w, err := open()
	if err != nil {
		return err
	}
	trees, err := w.Trees()
	if err != nil {
		return err
	}
	w.LoadStatus(trees)

	cwd, _ := os.Getwd()
	current, hasCurrent := w.TreeContaining(cwd)

	if *asJSON {
		out := jsonLs{Workspace: w.Name(), Root: w.Root, Base: w.Base(), Worktrees: []jsonTree{}}
		for i := range trees {
			t := &trees[i]
			jt := jsonTree{
				Dir: t.Dir, Branch: t.Branch, Path: t.Path,
				Current: hasCurrent && current.Path == t.Path,
				Dirty:   t.Dirty, Ahead: t.Ahead, Behind: t.Behind,
				Upstream: t.Upstream, UpstreamGone: t.UpstreamGone,
				Detached: t.Detached, Prunable: t.Prunable,
			}
			if !t.LastCommit.IsZero() {
				jt.LastCommit = t.LastCommit.UTC().Format(time.RFC3339)
			}
			out.Worktrees = append(out.Worktrees, jt)
		}
		return writeJSON(out)
	}

	if len(trees) == 0 {
		ui.Printf("%s · no worktrees yet\n", ui.Bold(w.Name()))
		ui.Hintf("create one with: wsg switch -c <branch>")
		return nil
	}
	renderTable(w, trees, current, hasCurrent)
	return nil
}

func renderTable(w *workspace.Workspace, trees []workspace.Tree, current *workspace.Tree, hasCurrent bool) {
	type row struct{ mark, dir, status, sync, age string }
	rows := make([]row, 0, len(trees))

	for i := range trees {
		t := &trees[i]
		r := row{mark: " ", dir: t.Dir, age: ui.Age(t.LastCommit)}
		if hasCurrent && current.Path == t.Path {
			r.mark = ui.Green(ui.SymCurrent)
		}

		switch {
		case t.Prunable:
			r.status = ui.Red("missing")
		case t.StatusErr != nil:
			r.status = ui.Red("unreadable")
		case t.Dirty == 0:
			r.status = ui.Dim("clean")
		default:
			r.status = ui.Yellow(fmt.Sprintf("%d changed", t.Dirty))
		}

		switch {
		case t.Detached:
			r.sync = ui.Dim("detached")
		case t.UpstreamGone:
			r.sync = ui.Red("gone")
		case t.Ahead > 0 && t.Behind > 0:
			r.sync = ui.Yellow(fmt.Sprintf("↑%d↓%d", t.Ahead, t.Behind))
		case t.Ahead > 0:
			r.sync = ui.Green(fmt.Sprintf("↑%d", t.Ahead))
		case t.Behind > 0:
			r.sync = ui.Blue(fmt.Sprintf("↓%d", t.Behind))
		}
		rows = append(rows, r)
	}

	wDir, wStatus, wSync, wAge := 0, 0, 0, 0
	for _, r := range rows {
		wDir = max(wDir, ui.Width(r.dir))
		wStatus = max(wStatus, ui.Width(r.status))
		wSync = max(wSync, ui.Width(r.sync))
		wAge = max(wAge, ui.Width(r.age))
	}

	// mark + space + dir + gap + status + gap + sync + gap + age
	total := 2 + wDir + 2 + wStatus + 2 + wSync + 2 + wAge

	left := fmt.Sprintf("%s · %d worktree%s", ui.Bold(w.Name()), len(trees), ui.Plural(len(trees)))
	right := ui.Bold(w.Base()) + ui.Dim(" ← base")
	gap := total - 2 - ui.Width(left) - ui.Width(right)
	if gap < 2 {
		gap = 2
	}
	ui.Printf("  %s%*s%s\n\n", left, gap, "", right)

	for _, r := range rows {
		line := fmt.Sprintf("%s %s  %s  %s  %s",
			r.mark,
			ui.Pad(r.dir, wDir),
			ui.Pad(r.status, wStatus),
			ui.Pad(r.sync, wSync),
			ui.PadLeft(r.age, wAge),
		)
		ui.Println(trimRight(line))
	}
}

func trimRight(s string) string {
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
	}
	return s
}

// writeJSON emits a value as indented JSON on stdout, the machine-readable
// stream. Shared by every command that takes --json.
func writeJSON(v any) error {
	enc := json.NewEncoder(ui.Out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return wsgerr.Errorf("writing json: %v", err)
	}
	return nil
}
