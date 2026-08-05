package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageClean = `usage: wsg clean [--yes]

Two jobs: clears git metadata for folders you deleted by hand, and finds
branches whose remote counterpart is gone — the merged PRs your host
auto-deleted.

Without --yes it prints what it would do and exits. Never prompts.

  --yes    apply the plan
`

// cleanKind distinguishes the two things clean deals with.
type cleanKind int

const (
	kindPrune cleanKind = iota // metadata for a folder that is gone from disk
	kindGone                   // branch whose upstream was deleted on the remote
	kindSkip                   // blocked by uncommitted changes
)

type cleanItem struct {
	kind    cleanKind
	dir     string
	branch  string
	path    string
	note    string
	commits int // commits not reachable from the base branch
}

func cmdClean(args []string) error {
	fs := flagSet("clean")
	yes := fs.Bool("yes", false, "apply the plan")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return wsgerr.Misusef("clean takes no arguments")
	}

	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	items, err := cleanPlan(w)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		ui.Okf("nothing to clean")
		return nil
	}

	if !*yes {
		printPlan(w, items)
		return nil
	}
	return applyPlan(w, items)
}

// cleanPlan works out what clean would do, without changing anything.
func cleanPlan(w *workspace.Workspace) ([]cleanItem, error) {
	trees, err := w.Trees()
	if err != nil {
		return nil, err
	}
	w.LoadStatus(trees)

	var items []cleanItem
	claimed := make(map[string]bool, len(trees))

	for i := range trees {
		t := &trees[i]
		claimed[t.Branch] = true

		if t.Prunable {
			note := t.PruneNote
			if note == "" {
				note = "folder deleted by hand"
			}
			items = append(items, cleanItem{kind: kindPrune, dir: t.Dir, branch: t.Branch, note: note})
			continue
		}
		if !t.UpstreamGone || t.Branch == w.Base() {
			continue
		}
		if t.Dirty > 0 {
			items = append(items, cleanItem{
				kind: kindSkip, dir: t.Dir, branch: t.Branch,
				note: fmt.Sprintf("%d uncommitted change%s", t.Dirty, ui.Plural(t.Dirty)),
			})
			continue
		}
		n, _ := w.UnpushedCommits(t)
		items = append(items, cleanItem{
			kind: kindGone, dir: t.Dir, branch: t.Branch, path: t.Path,
			note: "upstream " + t.Upstream + " gone", commits: n,
		})
	}

	// Local branches with no folder at all, whose upstream is also gone.
	branches, err := gitx.Lines(w.GitDir(), "for-each-ref", "--format=%(refname:short)\t%(upstream:short)", "refs/heads")
	if err != nil {
		return nil, wsgerr.Errorf("listing branches: %v", err)
	}
	for _, line := range branches {
		name, upstream, _ := strings.Cut(line, "\t")
		if name == "" || claimed[name] || name == w.Base() || upstream == "" {
			continue
		}
		if gitx.HasRef(w.GitDir(), "refs/remotes/"+upstream) {
			continue
		}
		n, _ := gitx.CountCommits(w.GitDir(), baseRef(w), name)
		items = append(items, cleanItem{
			kind: kindGone, branch: name,
			note: "upstream " + upstream + " gone, no folder", commits: n,
		})
	}
	return items, nil
}

func baseRef(w *workspace.Workspace) string {
	remote := workspace.Remote + "/" + w.Base()
	if gitx.HasRef(w.GitDir(), "refs/remotes/"+remote) {
		return remote
	}
	return w.Base()
}

func printPlan(w *workspace.Workspace, items []cleanItem) {
	if stale := time.Since(w.LastFetch()); stale > 5*time.Minute {
		ui.Warnf("last fetch was %s ago — run 'wsg fetch' first for an accurate picture", ui.Age(w.LastFetch()))
		ui.Println()
	}

	byKind := map[cleanKind][]cleanItem{}
	for _, it := range items {
		byKind[it.kind] = append(byKind[it.kind], it)
	}

	width := 0
	for _, it := range items {
		width = max(width, ui.Width(label(it)))
	}

	if pr := byKind[kindPrune]; len(pr) > 0 {
		ui.Printf("would prune metadata for %d folder%s:\n", len(pr), ui.Plural(len(pr)))
		for _, it := range pr {
			ui.Printf("  %s  %s\n", ui.Pad(label(it), width), ui.Dim(it.note))
		}
		ui.Println()
	}
	if gone := byKind[kindGone]; len(gone) > 0 {
		ui.Printf("would delete %d branch%s whose upstream is gone:\n", len(gone), ples(len(gone)))
		for _, it := range gone {
			note := ui.Dim(it.note)
			if it.commits > 0 {
				note = ui.Yellow(fmt.Sprintf("%d commit%s not on %s", it.commits, ui.Plural(it.commits), baseRef(w)))
			}
			ui.Printf("  %s  %s\n", ui.Pad(label(it), width), note)
		}
		ui.Println()
	}
	if sk := byKind[kindSkip]; len(sk) > 0 {
		ui.Printf("%s would skip:\n", ui.Dim(ui.SymSkip))
		for _, it := range sk {
			ui.Printf("  %s  %s\n", ui.Pad(label(it), width), ui.Dim(it.note))
		}
		ui.Println()
	}

	if anyCommits(byKind[kindGone]) {
		ui.Hintf("branches carrying commits are listed above; git keeps them recoverable via reflog for 30 days")
	}
	ui.Printf("run %s to apply\n", ui.Bold("wsg clean --yes"))
}

func applyPlan(w *workspace.Workspace, items []cleanItem) error {
	pruned, deleted, skipped := 0, 0, 0

	for _, it := range items {
		switch it.kind {
		case kindSkip:
			ui.Printf("%s %s  %s\n", ui.Dim(ui.SymSkip), it.dir, ui.Dim("skipped ("+it.note+")"))
			skipped++
		case kindPrune:
			pruned++
		case kindGone:
			if it.path != "" {
				if err := gitx.Quiet(w.GitDir(), "worktree", "remove", it.path); err != nil {
					ui.Warnf("could not remove %s: %s", it.dir, firstLine(gitx.Stderr(err)))
					skipped++
					continue
				}
			}
			if err := gitx.Quiet(w.GitDir(), "branch", "-D", it.branch); err != nil {
				ui.Warnf("could not delete %s: %s", it.branch, firstLine(gitx.Stderr(err)))
				skipped++
				continue
			}
			ui.Printf("%s %s  %s\n", ui.Green(ui.SymOK), label(it), ui.Dim("deleted"))
			deleted++
		}
	}

	if pruned > 0 {
		if err := gitx.Quiet(w.GitDir(), "worktree", "prune"); err != nil {
			return wsgerr.Errorf("pruning worktree metadata: %v", err)
		}
		ui.Printf("%s %s\n", ui.Green(ui.SymOK), fmt.Sprintf("pruned metadata for %d folder%s", pruned, ui.Plural(pruned)))
	}

	ui.Println()
	parts := []string{fmt.Sprintf("%d pruned", pruned), fmt.Sprintf("%d deleted", deleted)}
	if skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", skipped))
	}
	ui.Printf("%s\n", strings.Join(parts, ui.Dim(" · ")))
	return nil
}

func label(it cleanItem) string {
	if it.dir != "" {
		return it.dir
	}
	return it.branch
}

func anyCommits(items []cleanItem) bool {
	for _, it := range items {
		if it.commits > 0 {
			return true
		}
	}
	return false
}

// ples pluralises "branch".
func ples(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}
