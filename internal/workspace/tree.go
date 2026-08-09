package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// Tree is one worktree folder in a workspace.
type Tree struct {
	Path     string // absolute path to the folder
	Dir      string // folder name, relative to the workspace root
	Branch   string // short branch name; empty when detached
	Head     string
	Detached bool

	// Prunable means git's metadata still references a folder that is gone
	// from disk — someone deleted it by hand. `wsg sync` clears these.
	Prunable  bool
	PruneNote string

	// Locked marks a worktree pinned with `git worktree lock`, typically one
	// on removable media. git refuses to remove it until it is unlocked.
	Locked   bool
	LockNote string

	// Filled in by LoadStatus.
	Dirty        int
	Ahead        int
	Behind       int
	Upstream     string // short form, e.g. "origin/main"
	UpstreamGone bool   // upstream configured but the remote-tracking ref is gone
	LastCommit   time.Time
	StatusErr    error
}

// HasUpstream reports whether the branch tracks a remote branch that still exists.
func (t *Tree) HasUpstream() bool { return t.Upstream != "" && !t.UpstreamGone }

// Diverged reports whether both sides have commits the other lacks, which
// means the upstream was rewritten and no fast-forward is possible.
func (t *Tree) Diverged() bool { return t.Ahead > 0 && t.Behind > 0 }

// Clean reports whether the folder has no uncommitted changes.
func (t *Tree) Clean() bool { return t.Dirty == 0 }

// FolderName maps a branch name to its folder name. Only "/" is rewritten;
// git already forbids the other characters that would cause trouble.
func FolderName(branch string) string {
	return strings.ReplaceAll(branch, "/", "-")
}

// Trees lists the workspace's worktree folders, excluding the bare repository
// itself, sorted by folder name.
func (w *Workspace) Trees() ([]Tree, error) {
	raw, err := gitx.ListWorktrees(w.GitDir())
	if err != nil {
		return nil, wsgerr.Errorf("listing worktrees: %v", err)
	}
	var res []Tree
	for _, r := range raw {
		if r.Bare {
			continue
		}
		path := r.Path
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		dir, err := filepath.Rel(w.Root, path)
		if err != nil {
			dir = filepath.Base(path)
		}
		// Whether a folder exists is a filesystem fact, so check it rather
		// than relying on git to volunteer it. Older git does not report
		// `prunable` in --porcelain at all, and without this wsg would treat
		// a deleted folder as live: ls calls it unreadable, sync claims it
		// was skipped for having no upstream, and switch reports success
		// while sending the shell into a directory that is not there.
		prunable, pruneNote := r.Prunable, r.PruneNote
		if _, err := os.Stat(path); err != nil {
			prunable = true
			if pruneNote == "" {
				pruneNote = "folder deleted by hand"
			}
		}

		res = append(res, Tree{
			Path:      path,
			Dir:       dir,
			Branch:    r.Branch,
			Head:      r.Head,
			Detached:  r.Detached,
			Prunable:  prunable,
			PruneNote: pruneNote,
			Locked:    r.Locked,
			LockNote:  r.LockNote,
		})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Dir < res[j].Dir })
	return res, nil
}

// TreeFor returns the worktree checked out on the given branch.
func (w *Workspace) TreeFor(branch string) (*Tree, bool) {
	trees, err := w.Trees()
	if err != nil {
		return nil, false
	}
	for i := range trees {
		if trees[i].Branch == branch {
			return &trees[i], true
		}
	}
	return nil, false
}

// TreeContaining returns the worktree that dir sits inside, if any. Used to
// notice that the user is standing in the folder they just asked to delete.
func (w *Workspace) TreeContaining(dir string) (*Tree, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, false
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	trees, err := w.Trees()
	if err != nil {
		return nil, false
	}
	for i := range trees {
		if abs == trees[i].Path || strings.HasPrefix(abs, trees[i].Path+string(filepath.Separator)) {
			return &trees[i], true
		}
	}
	return nil, false
}

// ResolveFolder decides which folder a new worktree for branch should occupy.
//
// When dirOverride is empty the name is derived from the branch. If that name
// is taken — by another branch's worktree or by an unrelated directory — wsg
// reports the collision instead of guessing a variant.
func (w *Workspace) ResolveFolder(branch, dirOverride string) (string, error) {
	name := dirOverride
	if name == "" {
		name = FolderName(branch)
	}
	if name == "" || name == "." || name == ".." || strings.ContainsRune(name, filepath.Separator) {
		return "", wsgerr.Misusef("invalid folder name %q", name)
	}
	if name == MetaDir {
		return "", wsgerr.Misusef("folder name %q is reserved by wsg", MetaDir)
	}

	path := filepath.Join(w.Root, name)
	trees, err := w.Trees()
	if err != nil {
		return "", err
	}
	for _, t := range trees {
		if t.Path != path {
			continue
		}
		if t.Branch == branch {
			return path, nil // already ours
		}
		return "", wsgerr.Errorf("folder %s/ is already the worktree for branch %s", name, t.Branch).
			WithHint("pick another folder: wsg switch %s --dir <name>", branch)
	}
	if _, err := os.Lstat(path); err == nil {
		return "", wsgerr.Errorf("%s/ already exists and is not a wsg worktree", name).
			WithHint("move it aside, or pick another folder: wsg switch %s --dir <name>", branch)
	}
	return path, nil
}

// LoadStatus fills in the dirty count, ahead/behind, upstream state and last
// commit time for each tree. Work is spread across the CPUs because each tree
// costs several git invocations and a workspace can hold a dozen folders.
func (w *Workspace) LoadStatus(trees []Tree) {
	limit := runtime.NumCPU()
	if limit > 8 {
		limit = 8
	}
	if limit < 1 {
		limit = 1
	}
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range trees {
		wg.Add(1)
		go func(t *Tree) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			w.loadOne(t)
		}(&trees[i])
	}
	wg.Wait()
}

func (w *Workspace) loadOne(t *Tree) {
	if t.Prunable {
		// The folder is gone; every command below would fail on a missing cwd.
		return
	}
	if n, err := gitx.DirtyCount(t.Path); err != nil {
		t.StatusErr = err
	} else {
		t.Dirty = n
	}
	if ts, err := gitx.LastCommitUnix(t.Path); err == nil && ts > 0 {
		t.LastCommit = time.Unix(ts, 0)
	}
	if t.Branch == "" {
		return
	}

	t.Upstream = gitx.Upstream(t.Path, t.Branch)
	if t.Upstream == "" {
		return
	}
	if !gitx.HasRef(w.GitDir(), "refs/remotes/"+t.Upstream) {
		t.UpstreamGone = true
		return
	}
	if ahead, behind, err := gitx.AheadBehind(t.Path, t.Upstream, "HEAD"); err == nil {
		t.Ahead, t.Behind = ahead, behind
	}
}

// UnpushedCommits reports how many commits the branch holds that its upstream
// does not. A branch that was never pushed is measured against the base branch
// instead, so a fresh empty branch is not reported as unpushed work.
func (w *Workspace) UnpushedCommits(t *Tree) (int, string) {
	if t.Branch == "" {
		return 0, ""
	}
	if t.HasUpstream() {
		return t.Ahead, t.Upstream
	}
	base := w.Base()
	if t.Branch == base {
		return 0, ""
	}
	// Prefer the remote base, which is what "pushed" actually means; fall
	// back to the local one when the workspace has never fetched.
	ref := Remote + "/" + base
	if !gitx.HasRef(w.GitDir(), "refs/remotes/"+ref) {
		ref = base
		if !gitx.LocalBranchExists(w.GitDir(), ref) {
			return 0, ""
		}
	}
	n, err := gitx.CountCommits(t.Path, ref, "HEAD")
	if err != nil {
		return 0, ""
	}
	return n, ref
}
