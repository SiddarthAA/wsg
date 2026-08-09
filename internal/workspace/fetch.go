package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// FetchFreshness is how recently the workspace must have fetched for `switch`
// to skip the network. Short enough that a branch a teammate pushed minutes ago
// resolves, long enough that a burst of switches costs one round trip.
const FetchFreshness = 60 * time.Second

// LastFetch reports when the workspace last fetched, derived from FETCH_HEAD's
// modification time rather than from any bookkeeping of our own.
func (w *Workspace) LastFetch() time.Time {
	st, err := os.Stat(filepath.Join(w.GitDir(), "FETCH_HEAD"))
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// Fetch downloads refs from origin and prunes remote-tracking branches whose
// counterparts are gone. It changes no working files.
//
// Pruning is not optional: sync's "upstream gone" report depends on a stale
// origin/* ref actually disappearing.
func (w *Workspace) Fetch() error {
	if !w.Cloned() {
		return wsgerr.Errorf("workspace has no remote configured").
			WithHint("run 'wsg add <url>' first")
	}
	step := ui.Start("fetching " + Remote)
	err := gitx.Quiet(w.GitDir(), "fetch", "--prune", "--quiet", Remote)
	if err == nil {
		step.DoneAs("fetched "+Remote, "")
		return nil
	}
	step.Fail("")
	msg := firstLine(gitx.Stderr(err))
	if msg == "" {
		msg = err.Error()
	}
	return wsgerr.Errorf("fetching from %s: %s", Remote, msg)
}

// FetchIfStale fetches only when the last fetch is older than FetchFreshness.
// Failures are reported as warnings and not propagated: being offline should
// degrade `switch` to local-only resolution, not break it.
func (w *Workspace) FetchIfStale() {
	if !w.Cloned() {
		return
	}
	if time.Since(w.LastFetch()) < FetchFreshness {
		return
	}
	if err := w.Fetch(); err != nil {
		ui.Warnf("fetch failed, continuing with local refs: %v", err)
	}
}

// WarnFeatures checks the base branch for submodules and Git LFS, both of which
// interact badly with worktrees, and warns once at workspace setup.
func (w *Workspace) WarnFeatures(ref string) {
	files, err := gitx.Lines(w.GitDir(), "ls-tree", "--name-only", ref)
	if err != nil {
		return
	}
	for _, f := range files {
		if f == ".gitmodules" {
			ui.Warnf("this repo uses submodules, which interact badly with worktrees")
			ui.Hintf("each folder needs its own 'git submodule update --init' — consider adding it to post_create")
			break
		}
	}
	if attrs, err := gitx.Run(w.GitDir(), "show", ref+":.gitattributes"); err == nil {
		if strings.Contains(attrs, "filter=lfs") {
			ui.Warnf("this repo uses Git LFS, which interacts badly with worktrees")
			ui.Hintf("LFS objects are not shared between folders; expect extra disk use")
		}
	}
}
