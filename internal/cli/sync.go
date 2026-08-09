package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageFetch = `usage: wsg fetch

Downloads refs from origin and prunes remote-tracking branches whose
counterparts are gone. Changes no working files. You will rarely run this
directly — 'wsg sync' and 'wsg switch' fetch as needed.
`

const usagePull = `usage: wsg pull [branch | --all]

Updates working folders with what has already been fetched. Fast-forward only:
never merges, never rebases. Folders with uncommitted changes are skipped
rather than failing.

With no argument, updates the folder you are in.

  --all    update every folder
`

const usageSync = `usage: wsg sync [--json]

Runs fetch, then pull --all. This is the one you will type.

Also clears the git metadata left behind by folders you deleted by hand.

  --json   structured output on stdout, human text on stderr

Exits 4 if any folder has diverged.
`

func cmdFetch(args []string) error {
	fs := flagSet("fetch")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return wsgerr.Misusef("fetch takes no arguments")
	}
	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	if err := w.Fetch(); err != nil {
		return err
	}
	return nil
}

func cmdPull(args []string) error {
	fs := flagSet("pull")
	all := fs.Bool("all", false, "update every folder")
	asJSON := fs.Bool("json", false, "structured output")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return wsgerr.Misusef("pull takes at most one branch name")
	}
	if *all && len(pos) == 1 {
		return wsgerr.Misusef("--all and a branch name are mutually exclusive")
	}

	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	trees, err := selectTrees(w, pos, *all)
	if err != nil {
		return err
	}
	w.LoadStatus(trees)
	return report(w, w.PullAll(trees), false, *asJSON)
}

func cmdSync(args []string) error {
	fs := flagSet("sync")
	asJSON := fs.Bool("json", false, "structured output")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return wsgerr.Misusef("sync takes no arguments")
	}

	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	if err := w.Fetch(); err != nil {
		return err
	}
	trees, err := w.Trees()
	if err != nil {
		return err
	}
	w.LoadStatus(trees)
	return report(w, w.PullAll(trees), true, *asJSON)
}

// selectTrees resolves pull's target: an explicit branch, every folder, or the
// folder the user is standing in.
func selectTrees(w *workspace.Workspace, pos []string, all bool) ([]workspace.Tree, error) {
	if all {
		return w.Trees()
	}
	if len(pos) == 1 {
		t, ok := w.TreeFor(pos[0])
		if !ok {
			return nil, wsgerr.Errorf("no folder for branch %s", pos[0]).
				WithHint("create it with: wsg switch %s", pos[0])
		}
		return []workspace.Tree{*t}, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, wsgerr.Errorf("reading working directory: %v", err)
	}
	t, ok := w.TreeContaining(cwd)
	if !ok {
		return nil, wsgerr.Misusef("not inside a worktree folder").
			WithHint("name a branch, or use --all")
	}
	return []workspace.Tree{*t}, nil
}

type jsonSync struct {
	Fetched bool                   `json:"fetched"`
	Results []workspace.PullResult `json:"results"`
	Summary map[string]int         `json:"summary"`
}

// report renders a pull or sync report and decides the exit code. Divergence is
// the only outcome that fails: a skipped folder and a deleted upstream are
// findings, not errors, and a script that treats them as failures would break
// on a perfectly healthy workspace.
func report(w *workspace.Workspace, res []workspace.PullResult, fetched, asJSON bool) error {
	updated, skipped, pruned, attention := workspace.Tally(res)

	if asJSON {
		out := jsonSync{
			Fetched: fetched,
			Results: res,
			Summary: map[string]int{
				"updated": updated, "skipped": skipped,
				"pruned": pruned, "attention": attention,
			},
		}
		if out.Results == nil {
			out.Results = []workspace.PullResult{}
		}
		enc := json.NewEncoder(ui.Out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return wsgerr.Errorf("writing json: %v", err)
		}
	} else {
		wDir := 0
		for _, r := range res {
			wDir = max(wDir, ui.Width(r.Dir))
		}
		for _, r := range res {
			ui.Printf("%s %s  %s\n", colorSymbol(r.Status), ui.Pad(r.Dir, wDir), detailText(r))
		}
		if len(res) > 0 {
			ui.Println()
		}
		ui.Printf("%s\n", summaryLine(updated, skipped, pruned, attention))
	}

	// The report above already named every diverged folder and what to do
	// about it. Return the exit code without restating it.
	if workspace.CountDiverged(res) > 0 {
		return quietExit(wsgerr.Diverged)
	}
	return nil
}

func colorSymbol(s workspace.PullStatus) string {
	switch s {
	case workspace.PullUpdated:
		return ui.Green(s.Symbol())
	case workspace.PullSkipped:
		return ui.Dim(s.Symbol())
	case workspace.PullDiverged:
		return ui.Yellow(s.Symbol())
	case workspace.PullPruned:
		return ui.Dim(s.Symbol())
	default:
		return ui.Red(s.Symbol())
	}
}

func detailText(r workspace.PullResult) string {
	switch r.Status {
	case workspace.PullUpdated:
		if r.Commits == 0 {
			return ui.Dim(r.Detail)
		}
		return r.Detail
	case workspace.PullSkipped:
		return ui.Dim(fmt.Sprintf("skipped (%s)", r.Detail))
	case workspace.PullPruned:
		return ui.Dim(fmt.Sprintf("pruned (%s)", r.Detail))
	default:
		return r.Detail
	}
}

// verb agrees with the count, so a single folder does not "need attention".
func verb(n int) string {
	if n == 1 {
		return "needs"
	}
	return "need"
}

func summaryLine(updated, skipped, pruned, attention int) string {
	parts := []string{fmt.Sprintf("%d updated", updated)}
	if skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", skipped))
	}
	if pruned > 0 {
		parts = append(parts, fmt.Sprintf("%d pruned", pruned))
	}
	if attention > 0 {
		parts = append(parts, ui.Yellow(fmt.Sprintf("%d %s attention", attention, verb(attention))))
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += ui.Dim(" · ") + p
	}
	return out
}
