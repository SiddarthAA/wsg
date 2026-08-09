package workspace

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// CreateOpts describes a worktree to be created.
type CreateOpts struct {
	Branch string // branch to check out
	Dir    string // folder name override; derived from Branch when empty

	// NewBranch creates Branch at StartPoint rather than checking out an
	// existing local branch.
	NewBranch  bool
	StartPoint string

	// Track sets Branch's upstream, e.g. "origin/feat-auth". Set when
	// materialising a branch that already exists on the remote.
	Track string

	NoHooks bool
}

// Create adds a worktree folder and prepares it for use: git checkout, then
// the configured links and copies, then post_create.
//
// A failure after the checkout leaves the folder in place rather than rolling
// back. A half-installed folder you can inspect and re-run beats silently
// losing the branch you just created.
func (w *Workspace) Create(opts CreateOpts) (string, error) {
	path, err := w.ResolveFolder(opts.Branch, opts.Dir)
	if err != nil {
		return "", err
	}

	args := []string{"worktree", "add"}
	switch {
	case opts.NewBranch:
		// Tracking is set explicitly in both directions. git's
		// branch.autoSetupMerge default would otherwise make a branch
		// created off origin/main track origin/main — so `wsg switch -c
		// hotfix` would fast-forward onto main on the next pull, and a bare
		// `git push` would target main.
		if opts.Track != "" {
			args = append(args, "--track")
		} else {
			args = append(args, "--no-track")
		}
		args = append(args, "-b", opts.Branch, path, opts.StartPoint)
	default:
		args = append(args, path, opts.Branch)
	}

	if err := gitx.Quiet(w.GitDir(), args...); err != nil {
		return "", wsgerr.Errorf("creating worktree for %s: %s", opts.Branch, firstLine(gitx.Stderr(err)))
	}

	w.materialize(path)

	if !opts.NoHooks {
		if err := w.RunPostCreate(path, opts.Branch); err != nil {
			return path, err
		}
	}
	return path, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// RunPostCreate executes the configured post_create commands in dir, in order,
// stopping at the first failure. It blocks until they finish: handing back a
// folder whose dependencies are still installing is worse than waiting.
func (w *Workspace) RunPostCreate(dir, branch string) error {
	cmds := w.Config.Worktree.PostCreate
	if len(cmds) == 0 {
		return nil
	}
	env := append(os.Environ(),
		"WSG_ROOT="+w.Root,
		"WSG_DIR="+dir,
		"WSG_BRANCH="+branch,
		"WSG_BASE="+w.Base(),
		"WSG_SHARED="+w.Shared(),
	)
	// Output is captured rather than streamed. A successful `pnpm install`
	// has nothing to say that is worth scrolling a switch off the screen, and
	// a failed one needs every line of it.
	for i, line := range cmds {
		if strings.TrimSpace(line) == "" {
			continue
		}
		step := ui.Start(line)

		var out bytes.Buffer
		cmd := exec.Command("sh", "-c", line)
		cmd.Dir = dir
		cmd.Env = env
		cmd.Stdout = &out
		cmd.Stderr = &out
		cmd.Stdin = nil

		if err := cmd.Run(); err != nil {
			step.Fail("")
			code := 1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			ui.Block(out.String())
			return wsgerr.Errorf("post_create failed at step %d of %d (exit %d)", i+1, len(cmds), code).
				WithHint("%s/ was kept — fix it and re-run, or use --no-hooks to skip", filepath.Base(dir))
		}
		step.Done("")
	}
	return nil
}

// materialize installs the configured link and copy entries into a new folder.
// Failures here are reported but never fatal — a missing .env should not cost
// you the worktree.
func (w *Workspace) materialize(target string) {
	for _, entry := range w.Config.Worktree.Link {
		if err := w.place(entry, target, true); err != nil {
			ui.Warnf("link %s: %v", entry, err)
		}
	}
	for _, entry := range w.Config.Worktree.Copy {
		if err := w.place(entry, target, false); err != nil {
			ui.Warnf("copy %s: %v", entry, err)
		}
	}
}

func (w *Workspace) place(entry, target string, symlink bool) error {
	rel, err := safeRel(entry)
	if err != nil {
		return err
	}
	shared, err := w.ensureShared(rel, symlink)
	if err != nil {
		return err
	}
	dest := filepath.Join(target, rel)

	if _, err := os.Lstat(dest); err == nil {
		// Something is already there — most likely a tracked file with the
		// same name. Leave it alone and say so.
		return fmt.Errorf("%s already exists in the new folder, left untouched", rel)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if symlink {
		return linkRelative(shared, dest)
	}
	return copyPath(shared, dest)
}

// ensureShared returns the path of rel inside .wsg/shared/, seeding it from the
// base worktree the first time it is needed.
//
// How it seeds depends on what the entry is for:
//
//   - link: the real file moves into the store and a symlink is left behind, so
//     the base worktree keeps working and every folder — that one included —
//     reads the same file. This is what makes editing .env once enough.
//   - copy: the file is duplicated into the store and the base worktree keeps
//     its own independent file. Symlinking it would make the base the odd one
//     out, and edits there would silently rewrite the template every later
//     worktree is copied from.
func (w *Workspace) ensureShared(rel string, symlink bool) (string, error) {
	shared := filepath.Join(w.Shared(), rel)
	if _, err := os.Lstat(shared); err == nil {
		if symlink {
			w.warnLinkDrift(rel)
		}
		return shared, nil
	}

	baseTree, ok := w.TreeFor(w.Base())
	if !ok {
		return "", fmt.Errorf("not found in %s and no %s worktree to seed it from", filepath.Join(MetaDir, SharedDir), w.Base())
	}
	src := filepath.Join(baseTree.Path, rel)
	st, err := os.Lstat(src)
	if err != nil {
		return "", fmt.Errorf("not found in %s or %s/, skipped", filepath.Join(MetaDir, SharedDir), baseTree.Dir)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		// Already seeded by an earlier run whose shared file has since been
		// removed. Don't move a dangling symlink into the store.
		return "", fmt.Errorf("%s/%s is a symlink but %s is missing", baseTree.Dir, rel, filepath.Join(MetaDir, SharedDir, rel))
	}
	if gitx.OK(baseTree.Path, "ls-files", "--error-unmatch", "--", rel) {
		// Moving a tracked file into the store would show up as a deletion
		// in git status. Whatever the user meant, it was not this.
		return "", fmt.Errorf("%s is tracked by git; only untracked files can be shared", rel)
	}

	if err := os.MkdirAll(filepath.Dir(shared), 0o755); err != nil {
		return "", err
	}

	if !symlink {
		if err := copyPath(src, shared); err != nil {
			return "", err
		}
		ui.Printf("%s copied %s into %s/ as the template for new folders\n",
			ui.Dim("·"), rel, filepath.Join(MetaDir, SharedDir))
		return shared, nil
	}

	if err := os.Rename(src, shared); err != nil {
		// Rename fails across filesystems; fall back to copy-then-remove.
		if err := copyPath(src, shared); err != nil {
			return "", err
		}
		if err := os.RemoveAll(src); err != nil {
			return "", err
		}
	}
	if err := linkRelative(shared, src); err != nil {
		return "", err
	}
	ui.Printf("%s moved %s into %s/ and linked it back\n",
		ui.Dim("·"), rel, filepath.Join(MetaDir, SharedDir))
	return shared, nil
}

// warnLinkDrift reports a linked file that has been replaced by a real file in
// the base worktree. The new folder is about to be linked to the shared store,
// so the base is now the odd one out — which is exactly the silent staleness
// that makes link the right default for .env in the first place.
func (w *Workspace) warnLinkDrift(rel string) {
	baseTree, ok := w.TreeFor(w.Base())
	if !ok {
		return
	}
	st, err := os.Lstat(filepath.Join(baseTree.Path, rel))
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		return
	}
	ui.Warnf("%s/%s is a real file, not a link to %s", baseTree.Dir, rel, filepath.Join(MetaDir, SharedDir, rel))
	ui.Hintf("that folder no longer shares it; delete it there to re-link, or move it to 'copy'")
}

// safeRel validates a configured entry as a path inside a worktree. Absolute
// paths and .. escapes are rejected so a hand-edited config cannot make wsg
// write outside the workspace.
func safeRel(entry string) (string, error) {
	e := strings.TrimSpace(entry)
	if e == "" {
		return "", fmt.Errorf("empty path")
	}
	if filepath.IsAbs(e) {
		return "", fmt.Errorf("must be relative to the worktree root")
	}
	clean := filepath.Clean(e)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("must stay inside the worktree")
	}
	return clean, nil
}

// linkRelative creates dest as a symlink to target, expressed relative to
// dest's directory so the whole workspace can be moved without breaking.
func linkRelative(target, dest string) error {
	rel, err := filepath.Rel(filepath.Dir(dest), target)
	if err != nil {
		rel = target // fall back to absolute
	}
	return os.Symlink(rel, dest)
}

// copyPath copies a file or directory tree, preserving permission bits.
func copyPath(src, dest string) error {
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case st.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(link, dest)
	case st.IsDir():
		if err := os.MkdirAll(dest, st.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dest, e.Name())); err != nil {
				return err
			}
		}
		return nil
	default:
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, st.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
}
