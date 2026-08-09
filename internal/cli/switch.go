package cli

import (
	"fmt"
	"strings"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageSwitch = `usage: wsg switch <branch>            go to a branch that already exists
       wsg switch -c <new> [base]     create a branch, off base or the default

Without -c, switch never invents a branch. A name resolves in order:
  1. the folder already exists      -> move you there
  2. a local branch exists          -> create the folder
  3. the branch exists on origin    -> create the folder and track it
  4. nothing found                  -> error

With -c, an optional second name says what to branch off. It is looked up as
origin/<base>, then a local branch, then any revision — so a tag or a commit
works too. If it is not found, wsg fetches once and looks again.

  wsg switch feat-auth               go to it, or pull it down from origin
  wsg switch -c hotfix               new branch off the configured base
  wsg switch -c hotfix release-2.1   new branch off release-2.1
  wsg switch -c hotfix v1.4.0        a tag works as a base

flags:
  -c            create a new branch
  --dir <name>  folder name, when the derived one collides
  --no-fetch    skip the staleness fetch
  --no-hooks    skip post_create
`

func cmdSwitch(args []string) error {
	fs := flagSet("switch")
	create := fs.Bool("c", false, "create a new branch off the configured base")
	noFetch := fs.Bool("no-fetch", false, "skip the staleness fetch")
	noHooks := fs.Bool("no-hooks", false, "skip post_create")
	dir := fs.String("dir", "", "folder name override")
	pos, err := parse(fs, args, map[string]bool{"dir": true})
	if err != nil {
		return err
	}

	// A second name is the base to branch off, and is only meaningful when
	// creating. Requiring -c for it is what stops a stray word turning an
	// ordinary switch into a new branch nobody asked for.
	switch {
	case len(pos) == 0:
		return wsgerr.Misusef("switch needs a branch name").WithHint("see: wsg switch --help")
	case len(pos) > 2:
		return wsgerr.Misusef("switch takes at most two names, got %d", len(pos))
	case len(pos) == 2 && !*create:
		return wsgerr.Misusef("a base only applies when creating a branch").
			WithHint("did you mean: wsg switch -c %s %s", pos[0], pos[1])
	}

	branch := pos[0]
	if err := validBranch(branch); err != nil {
		return err
	}

	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	if !w.Cloned() {
		return wsgerr.Errorf("this workspace has no repository yet").
			WithHint("run 'wsg add <url>' first")
	}

	if *create {
		base := w.Base()
		if len(pos) == 2 {
			base = pos[1]
		}
		return switchCreate(w, branch, base, *dir, *noFetch, *noHooks)
	}
	return switchResolve(w, branch, *dir, *noFetch, *noHooks)
}

// switchResolve implements the documented four-step resolution for a single
// branch name.
//
// Steps 1 and 2 are answered from local state alone, so jumping back to a
// folder you already have never touches the network. The staleness fetch
// happens only when the answer might be on the remote, which is the case the
// 60-second window exists for.
func switchResolve(w *workspace.Workspace, branch, dir string, noFetch, noHooks bool) error {
	// 1. The folder already exists.
	if t, ok := w.TreeFor(branch); ok {
		if !t.Prunable {
			ui.Printf("%s %s  %s\n", ui.Cyan("→"), ui.Bold(ui.Pad(t.Dir, 12)), ui.Dim(treeState(w, t)))
			shell.RequestCD(t.Path)
			shell.HintIfMissing(t.Path)
			return nil
		}
		// The folder was deleted by hand; clear the stale metadata and
		// fall through to recreate it.
		_ = gitx.Quiet(w.GitDir(), "worktree", "prune")
	}

	// 2. A local branch exists but has no folder.
	if gitx.LocalBranchExists(w.GitDir(), branch) {
		return finishCreate(w, workspace.CreateOpts{
			Branch: branch, Dir: dir, NoHooks: noHooks,
		}, "folder created")
	}

	// 3. The branch exists on origin.
	if !noFetch {
		w.FetchIfStale()
	}
	if gitx.RemoteBranchExists(w.GitDir(), workspace.Remote, branch) {
		remoteRef := workspace.Remote + "/" + branch
		return finishCreate(w, workspace.CreateOpts{
			Branch:     branch,
			Dir:        dir,
			NewBranch:  true,
			StartPoint: remoteRef,
			Track:      remoteRef,
			NoHooks:    noHooks,
		}, "tracking "+remoteRef)
	}

	// 4. Nothing found.
	err := wsgerr.Errorf("branch %s not found locally or on %s", branch, workspace.Remote)
	if noFetch {
		return err.WithHint("you passed --no-fetch; the remote was not checked")
	}
	return err.WithHint("create it with: wsg switch -c %s", branch)
}

// switchCreate makes a new branch and its folder.
func switchCreate(w *workspace.Workspace, branch, base, dir string, noFetch, noHooks bool) error {
	if t, ok := w.TreeFor(branch); ok && !t.Prunable {
		return wsgerr.Errorf("branch %s already has a folder at %s/", branch, t.Dir).
			WithHint("jump to it with: wsg switch %s", branch)
	}
	if gitx.LocalBranchExists(w.GitDir(), branch) {
		return wsgerr.Errorf("branch %s already exists", branch).
			WithHint("create its folder with: wsg switch %s", branch)
	}

	// A new branch should start from an up-to-date base, so this fetch is
	// worth the wait even though nothing is being resolved remotely.
	if !noFetch {
		w.FetchIfStale()
	}

	start, label, err := resolveStart(w, base)
	if err != nil && !noFetch {
		// The staleness window can be seconds old and still miss a branch a
		// teammate pushed a minute ago. An unknown base is exactly the case
		// worth spending a round trip on, so fetch unconditionally and look
		// once more before giving up.
		ui.Printf("%s %s not found locally, fetching…\n", ui.Dim("·"), ui.Dim(base))
		if fetchErr := w.Fetch(); fetchErr == nil {
			start, label, err = resolveStart(w, base)
		}
	}
	if err != nil {
		return err
	}
	return finishCreate(w, workspace.CreateOpts{
		Branch:     branch,
		Dir:        dir,
		NewBranch:  true,
		StartPoint: start,
		NoHooks:    noHooks,
	}, "new branch off "+label)
}

// resolveStart turns a base name into a revision to branch from, preferring the
// remote-tracking ref so a new branch starts from what the team has, not from
// whatever your local base last fast-forwarded to.
func resolveStart(w *workspace.Workspace, base string) (rev, label string, err error) {
	git := w.GitDir()
	remoteRef := workspace.Remote + "/" + base
	if gitx.RemoteBranchExists(git, workspace.Remote, base) {
		return remoteRef, remoteRef, nil
	}
	if gitx.LocalBranchExists(git, base) {
		return base, base, nil
	}
	// Allow tags and commit ids as a base.
	if _, e := gitx.RevParse(git, base); e == nil {
		return base, base, nil
	}
	return "", "", wsgerr.Errorf("base %s not found locally or on %s", base, workspace.Remote).
		WithHint("check the name, or run 'wsg fetch' if it was just pushed")
}

// finishCreate builds the worktree, reports it, and asks the shell to move.
//
// A post_create failure still leaves a usable folder, so the user is moved into
// it either way — but the result line is only claimed when there is a result to
// claim. Printing a tick and then an error underneath it reads as though two
// different things happened.
func finishCreate(w *workspace.Workspace, opts workspace.CreateOpts, note string) error {
	path, createErr := w.Create(opts)
	if path == "" {
		return createErr
	}

	// Move into the folder either way — a half-set-up folder is exactly where
	// you want to be standing to fix it.
	shell.RequestCD(path)

	if createErr != nil {
		// The failing step and the error below already tell the story. A
		// result line here would be a third voice describing one event.
		return createErr
	}

	rel := relDir(w, path)
	detail := note
	if state := treeStateFor(w, opts.Branch); state != "" {
		detail += " · " + state
	}
	ui.Printf("%s %s  %s\n", ui.Green(ui.SymOK), ui.Bold(ui.Pad(rel, 12)), ui.Dim(detail))
	shell.HintIfMissing(path)
	return nil
}

// treeState summarises a folder in a few words: whether it is clean, and how it
// sits against its upstream. These are the things `wsg ls` would tell you, and
// they cost only local git calls.
func treeState(w *workspace.Workspace, t *workspace.Tree) string {
	loaded := []workspace.Tree{*t}
	w.LoadStatus(loaded)
	return describe(&loaded[0])
}

func treeStateFor(w *workspace.Workspace, branch string) string {
	t, ok := w.TreeFor(branch)
	if !ok {
		return ""
	}
	return treeState(w, t)
}

func describe(t *workspace.Tree) string {
	parts := []string{"clean"}
	if t.Dirty > 0 {
		parts[0] = fmt.Sprintf("%d changed", t.Dirty)
	}
	switch {
	case t.Detached:
		parts = append(parts, "detached")
	case t.UpstreamGone:
		parts = append(parts, "upstream gone")
	case t.Upstream == "":
		parts = append(parts, "no upstream")
	case t.Ahead > 0 && t.Behind > 0:
		parts = append(parts, fmt.Sprintf("↑%d↓%d", t.Ahead, t.Behind))
	case t.Ahead > 0:
		parts = append(parts, fmt.Sprintf("↑%d", t.Ahead))
	case t.Behind > 0:
		parts = append(parts, fmt.Sprintf("↓%d", t.Behind))
	}
	return strings.Join(parts, " · ")
}

func relDir(w *workspace.Workspace, path string) string {
	if t, ok := w.TreeContaining(path); ok {
		return t.Dir
	}
	return path
}

// validBranch rejects names git itself would refuse, so the failure is reported
// before any folder is created.
func validBranch(name string) error {
	if name == "" {
		return wsgerr.Misusef("empty branch name")
	}
	if strings.HasPrefix(name, "-") {
		return wsgerr.Misusef("branch name %q looks like a flag", name)
	}
	if !gitx.OK("", "check-ref-format", "refs/heads/"+name) {
		return wsgerr.Misusef("%q is not a valid branch name", name)
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
