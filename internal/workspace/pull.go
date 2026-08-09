package workspace

import (
	"fmt"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/ui"
)

// PullStatus classifies what happened to one folder during a pull.
type PullStatus string

const (
	// PullUpdated means the folder fast-forwarded, or was already current.
	PullUpdated PullStatus = "updated"
	// PullSkipped means wsg declined to touch the folder — uncommitted
	// changes, or no upstream to pull from.
	PullSkipped PullStatus = "skipped"
	// PullDiverged means the upstream was rewritten and no fast-forward is
	// possible. Resolving this needs a human.
	PullDiverged PullStatus = "diverged"
	// PullGone means the upstream branch no longer exists on the remote.
	PullGone PullStatus = "gone"
	// PullPruned means the folder was deleted by hand and the leftover git
	// metadata has been cleared.
	PullPruned PullStatus = "pruned"
)

// Symbol returns the glyph the report uses for this status.
func (s PullStatus) Symbol() string {
	switch s {
	case PullUpdated:
		return ui.SymOK
	case PullSkipped:
		return ui.SymSkip
	case PullDiverged:
		return ui.SymWarn
	case PullPruned:
		return ui.SymPruned
	default:
		return ui.SymGone
	}
}

// PullResult is one line of a pull or sync report.
type PullResult struct {
	Dir     string     `json:"dir"`
	Branch  string     `json:"branch"`
	Status  PullStatus `json:"status"`
	Detail  string     `json:"detail"`
	Commits int        `json:"commits"`
}

// Pull fast-forwards a single worktree. It never merges and never rebases: a
// conflict raised in a folder you are not looking at is worse than being told
// to go look at it.
//
// The tree's status must already be loaded.
func (w *Workspace) Pull(t *Tree) PullResult {
	r := PullResult{Dir: t.Dir, Branch: t.Branch}

	switch {
	case t.Prunable:
		r.Status, r.Detail = PullPruned, "folder deleted by hand"
		return r
	case t.Detached || t.Branch == "":
		r.Status, r.Detail = PullSkipped, "detached HEAD"
		return r
	case t.Upstream == "":
		r.Status, r.Detail = PullSkipped, "no upstream"
		return r
	case t.UpstreamGone:
		r.Status, r.Detail = PullGone, "upstream gone (deleted on remote)"
		return r
	case t.Diverged():
		// Reported before the dirty check: divergence needs attention
		// whether or not the folder also has local edits.
		r.Status = PullDiverged
		r.Detail = "diverged — upstream rewritten, needs manual reset"
		r.Commits = t.Behind
		return r
	case t.Behind == 0:
		r.Status, r.Detail = PullUpdated, "already current"
		return r
	case t.Dirty > 0:
		r.Status = PullSkipped
		r.Detail = fmt.Sprintf("%d uncommitted change%s", t.Dirty, ui.Plural(t.Dirty))
		return r
	}

	if err := gitx.Quiet(t.Path, "merge", "--ff-only", "--quiet", t.Upstream); err != nil {
		r.Status = PullDiverged
		r.Detail = firstLine(gitx.Stderr(err))
		if r.Detail == "" {
			r.Detail = "fast-forward refused"
		}
		return r
	}

	r.Status = PullUpdated
	r.Commits = t.Behind
	r.Detail = fmt.Sprintf("updated %d commit%s", t.Behind, ui.Plural(t.Behind))
	// Reflect the new position so a caller reusing this tree sees the truth.
	t.Behind = 0
	return r
}

// PullAll fast-forwards every folder in the workspace, and clears the git
// metadata left behind by any folder that was deleted by hand.
//
// Pruning lives here rather than in a command of its own because sync already
// walks every folder: it is the one place that reliably notices, and a stale
// entry silently blocks recreating that branch's folder later.
func (w *Workspace) PullAll(trees []Tree) []PullResult {
	res := make([]PullResult, 0, len(trees))
	pruned := false
	for i := range trees {
		r := w.Pull(&trees[i])
		pruned = pruned || r.Status == PullPruned
		res = append(res, r)
	}
	if pruned {
		// Best-effort: the report has already told the user what happened,
		// and a failure here costs nothing they were relying on.
		_ = gitx.Quiet(w.GitDir(), "worktree", "prune")
	}
	return res
}

// Tally counts a report by status, for the summary line.
func Tally(res []PullResult) (updated, skipped, pruned, attention int) {
	for _, r := range res {
		switch r.Status {
		case PullUpdated:
			updated++
		case PullSkipped:
			skipped++
		case PullPruned:
			pruned++
		default:
			attention++
		}
	}
	return
}

// CountDiverged returns how many folders in the report diverged, which is what
// drives sync's exit code 4.
func CountDiverged(res []PullResult) int {
	n := 0
	for _, r := range res {
		if r.Status == PullDiverged {
			n++
		}
	}
	return n
}
