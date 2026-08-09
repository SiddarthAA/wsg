package cli

import (
	"os"
	"path/filepath"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageDelete = `usage: wsg delete <branch> [--force] [--remote]

Removes the folder and the local branch.

Refuses if there are uncommitted changes or unpushed commits, and refuses on
the base branch. If you are standing in the folder, moves you out first.

  --force    delete anyway, discarding uncommitted and unpushed work
  --remote   also delete the branch on origin
`

func cmdDelete(args []string) error {
	fs := flagSet("delete")
	force := fs.Bool("force", false, "delete despite uncommitted or unpushed work")
	remote := fs.Bool("remote", false, "also delete the branch on origin")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return wsgerr.Misusef("delete takes exactly one branch name")
	}
	branch := pos[0]

	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	if branch == w.Base() {
		return wsgerr.Misusef("refusing to delete the base branch %s", branch).
			WithHint("change 'base' in %s if you meant to move it",
				filepath.Join(workspace.MetaDir, workspace.ConfigFile))
	}

	t, hasTree := w.TreeFor(branch)
	if !hasTree && !gitx.LocalBranchExists(w.GitDir(), branch) {
		return wsgerr.Errorf("no folder or local branch named %s", branch)
	}

	if hasTree && t.Locked {
		// git will refuse the removal; say why in wsg's own terms rather
		// than surfacing a bare porcelain error.
		msg := wsgerr.Blockedf("%s is locked", t.Dir)
		if t.LockNote != "" {
			msg = wsgerr.Blockedf("%s is locked: %s", t.Dir, t.LockNote)
		}
		return msg.WithHint("unlock it first: git -C %s worktree unlock %s", w.GitDir(), t.Path)
	}

	if hasTree && !t.Prunable && !*force {
		// LoadStatus fills in place, so hand it a slice we keep a pointer into.
		loaded := []workspace.Tree{*t}
		w.LoadStatus(loaded)
		t = &loaded[0]

		if t.Dirty > 0 {
			return wsgerr.Blockedf("%s has %d uncommitted change%s", t.Dir, t.Dirty, ui.Plural(t.Dirty)).
				WithHint("commit them, or delete anyway with --force")
		}
		if n, ref := w.UnpushedCommits(t); n > 0 {
			return wsgerr.Blockedf("%s has %d commit%s not on %s", branch, n, ui.Plural(n), ref).
				WithHint("push them, or delete anyway with --force")
		}
	}

	// Move out before removing, so the user is not left in a deleted folder.
	if hasTree && !t.Prunable {
		if err := stepOutOf(w, t); err != nil {
			return err
		}
	}

	if hasTree {
		rmArgs := []string{"worktree", "remove", t.Path}
		if *force || t.Prunable {
			rmArgs = []string{"worktree", "remove", "--force", t.Path}
		}
		if err := gitx.Quiet(w.GitDir(), rmArgs...); err != nil {
			if !t.Prunable {
				return wsgerr.Errorf("removing folder %s: %s", t.Dir, firstLine(gitx.Stderr(err)))
			}
			// The folder is already gone from disk; clearing the metadata
			// is all that is left to do.
			_ = gitx.Quiet(w.GitDir(), "worktree", "prune")
		}
	}

	if gitx.LocalBranchExists(w.GitDir(), branch) {
		if err := gitx.Quiet(w.GitDir(), "branch", "-D", branch); err != nil {
			return wsgerr.Errorf("deleting branch %s: %s", branch, firstLine(gitx.Stderr(err)))
		}
	}
	removed := "branch removed"
	if hasTree {
		removed = "folder and branch removed"
	}

	if *remote {
		step := ui.Start("deleting " + branch + " on " + workspace.Remote)
		if err := gitx.Quiet(w.GitDir(), "push", workspace.Remote, "--delete", branch); err != nil {
			step.Stop()
			return wsgerr.Errorf("deleting %s on %s: %s", branch, workspace.Remote, firstLine(gitx.Stderr(err)))
		}
		step.Stop()
		removed += ", and on " + workspace.Remote
	}

	ui.Printf("%s %s  %s\n", ui.Green(ui.SymOK), ui.Bold(ui.Pad(branch, 12)), ui.Dim(removed))
	return nil
}

// stepOutOf moves the process, and the user's shell, out of a folder that is
// about to be removed. It prefers the base branch's folder and falls back to
// the workspace root.
func stepOutOf(w *workspace.Workspace, t *workspace.Tree) error {
	cwd, err := os.Getwd()
	if err != nil {
		return nil // cannot be inside anything we can identify
	}
	inside, ok := w.TreeContaining(cwd)
	if !ok || inside.Path != t.Path {
		return nil
	}

	dest := w.Root
	if base, ok := w.TreeFor(w.Base()); ok && !base.Prunable {
		dest = base.Path
	}
	if err := os.Chdir(dest); err != nil {
		return wsgerr.Errorf("leaving %s: %v", t.Dir, err)
	}
	shell.RequestCD(dest)
	if !shell.HookInstalled() {
		ui.Hintf("you were in the deleted folder; cd %s", dest)
	}
	return nil
}
