package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SiddarthAA/wsg/internal/config"
	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageInit = `usage: wsg init [url]

Sets up a workspace in the current directory. With a URL, also clones it,
creates the base branch's folder and moves you into it.

Refuses to run in a non-empty directory.

  wsg init git@github.com:you/acme.git
  wsg init                      # bare setup; run 'wsg add <url>' later
`

const usageAdd = `usage: wsg add <url>

Clones the repository into a workspace created by a bare 'wsg init', then
creates the base branch's folder and moves you into it.

  wsg add git@github.com:you/acme.git
`

func cmdInit(args []string) error {
	fs := flagSet("init")
	noHooks := fs.Bool("no-hooks", false, "skip post_create")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return wsgerr.Misusef("init takes at most one URL, got %d arguments", len(pos))
	}

	cwd, err := os.Getwd()
	if err != nil {
		return wsgerr.Errorf("reading working directory: %v", err)
	}
	if err := requireEmpty(cwd); err != nil {
		return err
	}

	var url string
	if len(pos) == 1 {
		url = pos[0]
	}

	// Validate the remote and learn its default branch before creating
	// anything, so a typo'd URL leaves no half-built workspace behind.
	base := "main"
	if url != "" {
		base, err = probeRemote(url)
		if err != nil {
			return err
		}
	}

	cfg := config.Default()
	cfg.Repo.URL = url
	cfg.Repo.Base = base

	meta := filepath.Join(cwd, workspace.MetaDir)
	if err := os.MkdirAll(filepath.Join(meta, workspace.SharedDir), 0o755); err != nil {
		return wsgerr.Errorf("creating %s: %v", meta, err)
	}
	if err := config.Save(filepath.Join(meta, workspace.ConfigFile), cfg); err != nil {
		return wsgerr.Errorf("writing config: %v", err)
	}
	if err := gitx.Quiet("", "init", "--bare", "--quiet", filepath.Join(meta, workspace.RepoDir)); err != nil {
		return wsgerr.Errorf("creating bare repository: %v", err)
	}

	w, err := workspace.Open(cwd)
	if err != nil {
		return err
	}
	if err := w.Lock(); err != nil {
		return err
	}
	defer w.Unlock()

	if url == "" {
		ui.Okf("workspace ready in %s", ui.Bold(filepath.Base(cwd)))
		ui.Hintf("add a repository with: wsg add <url>")
		return nil
	}
	return clone(w, url, *noHooks)
}

func cmdAdd(args []string) error {
	fs := flagSet("add")
	noHooks := fs.Bool("no-hooks", false, "skip post_create")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return wsgerr.Misusef("add takes exactly one URL")
	}
	url := pos[0]

	w, err := openLocked()
	if err != nil {
		return err
	}
	defer w.Unlock()

	if w.Cloned() {
		return wsgerr.Errorf("this workspace already tracks %s", w.Config.Repo.URL).
			WithHint("one repository per workspace; create a new workspace for another repo")
	}

	base, err := probeRemote(url)
	if err != nil {
		return err
	}
	w.Config.Repo.URL = url
	w.Config.Repo.Base = base
	if err := w.SaveConfig(); err != nil {
		return err
	}
	return clone(w, url, *noHooks)
}

// probeRemote checks that the URL is reachable and works out which branch the
// workspace should use as its base. This is a refs-only request; no objects are
// transferred, so a typo costs a round trip rather than a clone.
func probeRemote(url string) (string, error) {
	head, branches, err := gitx.RemoteHeads(url)
	if err != nil {
		msg := gitx.Stderr(err)
		if msg == "" {
			msg = err.Error()
		}
		return "", wsgerr.Errorf("cannot read %s: %s", url, firstLine(msg))
	}
	base := gitx.DefaultBranch(head, branches)
	if base == "" {
		return "", wsgerr.Errorf("%s has no branches yet", url).
			WithHint("push an initial commit, then run 'wsg add %s'", url)
	}
	if head == "" {
		// A bare remote whose HEAD is unset or stale. Say which branch was
		// picked rather than silently guessing.
		ui.Warnf("%s does not declare a default branch; using %s", url, base)
		ui.Hintf("change 'base' in .wsg/config.toml if that is wrong")
	}
	return base, nil
}

// clone points the bare repository at the remote, fetches, and materialises the
// base branch's folder.
//
// The fetch refspec is set explicitly rather than relying on `git clone --bare`,
// which would populate refs/heads/* with every remote branch. Keeping local
// heads to only the branches that have folders is what makes switch's
// resolution order means what it says.
func clone(w *workspace.Workspace, url string, noHooks bool) error {
	git := w.GitDir()
	if err := gitx.Quiet(git, "remote", "add", workspace.Remote, url); err != nil {
		// Tolerate a remote left behind by an interrupted earlier run.
		if err := gitx.Quiet(git, "remote", "set-url", workspace.Remote, url); err != nil {
			return wsgerr.Errorf("configuring remote: %v", err)
		}
	}
	if err := gitx.Quiet(git, "config", "remote."+workspace.Remote+".fetch",
		"+refs/heads/*:refs/remotes/"+workspace.Remote+"/*"); err != nil {
		return wsgerr.Errorf("configuring fetch refspec: %v", err)
	}

	// git's own progress output is in git's voice and names refs the user did
	// not ask about. One step, one result line.
	step := ui.Start("cloning " + repoLabel(url))
	if err := gitx.Quiet(git, "fetch", "--prune", "--quiet", workspace.Remote); err != nil {
		step.Fail("")
		return wsgerr.Errorf("cloning %s: %s", url, firstLine(gitx.Stderr(err)))
	}
	branches, _ := gitx.Lines(git, "for-each-ref", "--format=%(refname)", "refs/remotes/"+workspace.Remote)
	step.Done(fmt.Sprintf("%d branch%s", len(branches), plural(len(branches))))

	base := w.Base()
	remoteRef := workspace.Remote + "/" + base
	if !gitx.RemoteBranchExists(git, workspace.Remote, base) {
		return wsgerr.Errorf("branch %s not found on %s after fetch", base, workspace.Remote)
	}
	// Point the bare repo's HEAD at the base branch so plain git commands run
	// against .wsg/repo.git behave sensibly.
	_ = gitx.Quiet(git, "symbolic-ref", "HEAD", "refs/heads/"+base)

	w.WarnFeatures(remoteRef)

	// The guessed install step is written in as a comment, never as an active
	// setting. A fresh workspace should not run anything the user did not ask
	// for, and the guess is a starting point rather than an answer.
	var hint *config.Suggestion
	if files, err := gitx.Lines(git, "ls-tree", "--name-only", remoteRef); err == nil {
		if cmds := config.DetectPostCreate(files); len(cmds) > 0 {
			hint = &config.Suggestion{PostCreate: cmds}
		}
	}
	if err := config.SaveWithHint(w.ConfigPath(), w.Config, hint); err != nil {
		return wsgerr.Errorf("writing config: %v", err)
	}
	if hint != nil {
		ui.Printf("%s %s\n", ui.Dim("·"),
			ui.Dim("suggested in config: post_create = [\""+hint.PostCreate[0]+"\"]"))
	}

	path, err := w.Create(workspace.CreateOpts{
		Branch:     base,
		NewBranch:  true,
		StartPoint: remoteRef,
		Track:      remoteRef,
		NoHooks:    noHooks,
	})
	if err != nil {
		return err
	}

	ui.Printf("%s %s  %s\n", ui.Green(ui.SymOK), ui.Bold(ui.Pad(w.Name(), 12)),
		ui.Dim("ready · base "+base))
	shell.RequestCD(path)
	shell.HintIfMissing(path)
	return nil
}

// requireEmpty refuses to build a workspace on top of existing files.
func requireEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return wsgerr.Errorf("reading %s: %v", dir, err)
	}
	for _, e := range entries {
		if e.Name() == workspace.MetaDir {
			return wsgerr.Errorf("%s is already a wsg workspace", dir).
				WithHint("run 'wsg add <url>' to attach a repository to it")
		}
	}
	if len(entries) > 0 {
		return wsgerr.Errorf("%s is not empty", dir).
			WithHint("wsg init needs an empty directory; it creates one folder per branch inside it")
	}
	return nil
}

// repoLabel shortens a clone URL to the repository name for display, falling
// back to the URL when it has no recognisable name.
func repoLabel(url string) string {
	u := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if i := strings.LastIndexAny(u, "/:"); i >= 0 && i+1 < len(u) {
		return u[i+1:]
	}
	if u == "" {
		return url
	}
	return u
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}
