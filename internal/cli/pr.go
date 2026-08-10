package cli

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usagePR = `usage: wsg pr <number> [--dir <name>] [--no-hooks]

Gives a pull request its own folder, without disturbing the one you are in.

A pull request opened from the same repository is just a branch, so it lands in
the folder 'wsg switch' would have made and tracks origin as usual. One opened
from a fork has no branch here, so it is fetched from refs/pull/<n>/head into a
local branch named pr-<n>, with no upstream — you cannot push to someone else's
fork anyway.

The GitHub CLI is used when it is installed, to learn the branch name and title.
Without it everything still works; folders are just named pr-<n>.

Re-running navigates to an existing folder and changes nothing. To pick up new
commits on a fork's pull request, delete the folder and run this again.

flags:
  --dir <name>  folder name, when the derived one collides
  --no-hooks    skip post_create
`

// pullRequest is what wsg managed to learn about a PR before creating anything.
type pullRequest struct {
	number int
	branch string // the branch on origin, when the PR comes from this repo
	title  string
	fork   bool
	known  bool // false when gh could not tell us anything
}

func cmdPR(args []string) error {
	fs := flagSet("pr")
	dir := fs.String("dir", "", "folder name override")
	noHooks := fs.Bool("no-hooks", false, "skip post_create")
	pos, err := parse(fs, args, map[string]bool{"dir": true})
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return wsgerr.Misusef("pr takes exactly one pull request number").
			WithHint("for example: wsg pr 559")
	}
	number, err := strconv.Atoi(strings.TrimPrefix(pos[0], "#"))
	if err != nil || number < 1 {
		return wsgerr.Misusef("%q is not a pull request number", pos[0])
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

	pr := describePR(w, number)

	// A same-repo pull request is a branch and nothing more, so hand it to the
	// same path `wsg switch` uses: identical folder, identical tracking, and
	// running either command lands you in one place rather than two.
	if pr.known && !pr.fork && pr.branch != "" {
		return switchToPRBranch(w, pr, *dir, *noHooks)
	}
	return checkoutPRHead(w, pr, *dir, *noHooks)
}

// describePR asks the GitHub CLI what it knows. Every failure is silent and
// non-fatal: gh missing, gh unauthenticated, a host that is not GitHub, a
// pull request that does not exist. The refs/pull path below works regardless,
// so an absent answer costs a nicer folder name, not the command.
func describePR(w *workspace.Workspace, number int) pullRequest {
	pr := pullRequest{number: number}

	slug, ok := githubSlug(w.Config.Repo.URL)
	if !ok {
		return pr
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return pr
	}
	out, err := exec.Command("gh", "pr", "view", strconv.Itoa(number),
		"--repo", slug, "--json", "headRefName,isCrossRepository,title",
		"--template", "{{.headRefName}}\n{{.isCrossRepository}}\n{{.title}}").Output()
	if err != nil {
		return pr
	}
	lines := strings.SplitN(strings.TrimRight(string(out), "\n"), "\n", 3)
	if len(lines) < 2 {
		return pr
	}
	pr.branch = strings.TrimSpace(lines[0])
	pr.fork = strings.TrimSpace(lines[1]) == "true"
	if len(lines) == 3 {
		pr.title = strings.TrimSpace(lines[2])
	}
	pr.known = pr.branch != ""
	return pr
}

// githubSlug turns a clone URL into owner/repo, and reports whether the host is
// GitHub at all — refs/pull/<n>/head and the gh CLI are both GitHub-specific.
func githubSlug(url string) (string, bool) {
	u := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	for _, prefix := range []string{
		"git@github.com:", "ssh://git@github.com/",
		"https://github.com/", "http://github.com/",
	} {
		if rest, ok := strings.CutPrefix(u, prefix); ok {
			if owner, repo, found := strings.Cut(rest, "/"); found && owner != "" && repo != "" {
				return owner + "/" + repo, true
			}
		}
	}
	return "", false
}

// switchToPRBranch handles a pull request opened from this repository.
func switchToPRBranch(w *workspace.Workspace, pr pullRequest, dir string, noHooks bool) error {
	if t, ok := w.TreeFor(pr.branch); ok && !t.Prunable {
		return goToPRFolder(w, t, pr)
	}
	if !gitx.RemoteBranchExists(w.GitDir(), workspace.Remote, pr.branch) {
		w.FetchIfStale()
	}
	if !gitx.RemoteBranchExists(w.GitDir(), workspace.Remote, pr.branch) {
		// gh named a branch this repository does not have. Fall back rather
		// than fail: refs/pull always works.
		return checkoutPRHead(w, pr, dir, noHooks)
	}

	remoteRef := workspace.Remote + "/" + pr.branch
	opts := workspace.CreateOpts{Branch: pr.branch, Dir: dir, NoHooks: noHooks}
	if !gitx.LocalBranchExists(w.GitDir(), pr.branch) {
		opts.NewBranch, opts.StartPoint, opts.Track = true, remoteRef, remoteRef
	}
	return finishCreate(w, opts, prNote(pr, "tracking "+remoteRef))
}

// checkoutPRHead handles a fork's pull request, and anything gh could not
// explain. GitHub publishes every pull request at refs/pull/<n>/head whether or
// not its branch lives here, so plain git can reach it with no CLI involved.
func checkoutPRHead(w *workspace.Workspace, pr pullRequest, dir string, noHooks bool) error {
	local := fmt.Sprintf("pr-%d", pr.number)

	if t, ok := w.TreeFor(local); ok && !t.Prunable {
		return goToPRFolder(w, t, pr)
	}
	if gitx.LocalBranchExists(w.GitDir(), local) {
		// The branch survived its folder being removed; reuse it as-is.
		return finishCreate(w, workspace.CreateOpts{Branch: local, Dir: dir, NoHooks: noHooks},
			prNote(pr, "existing branch "+local))
	}

	head := fmt.Sprintf("refs/pull/%d/head", pr.number)
	step := ui.Start(fmt.Sprintf("fetching pull request #%d", pr.number))
	if err := gitx.Quiet(w.GitDir(), "fetch", "--quiet", workspace.Remote, head); err != nil {
		step.Fail("")
		return prFetchError(w, pr, err)
	}
	sha, err := gitx.Run(w.GitDir(), "rev-parse", "FETCH_HEAD")
	if err != nil || sha == "" {
		step.Fail("")
		return wsgerr.Errorf("fetched #%d but could not resolve its commit", pr.number)
	}
	step.DoneAs(fmt.Sprintf("fetched pull request #%d", pr.number), "")

	// No upstream: this commit came from a fork you cannot push to.
	return finishCreate(w, workspace.CreateOpts{
		Branch: local, Dir: dir, NewBranch: true, StartPoint: sha, NoHooks: noHooks,
	}, prNote(pr, "from "+head))
}

func prFetchError(w *workspace.Workspace, pr pullRequest, err error) error {
	msg := firstLine(gitx.Stderr(err))
	e := wsgerr.Errorf("cannot fetch pull request #%d: %s", pr.number, msg)
	if _, ok := githubSlug(w.Config.Repo.URL); !ok {
		return e.WithHint("refs/pull/<n>/head is a GitHub convention; this remote is not GitHub")
	}
	return e.WithHint("check the number, and that you can read %s", w.Config.Repo.URL)
}

// goToPRFolder navigates to a folder that already exists. Re-running is pure
// navigation and never moves the branch: a fork's pull request is only updated
// by deleting the folder and fetching it again.
func goToPRFolder(w *workspace.Workspace, t *workspace.Tree, pr pullRequest) error {
	ui.Printf("%s %s  %s\n", ui.Cyan("→"), ui.Bold(ui.Pad(t.Dir, 12)),
		ui.Dim(prNote(pr, treeState(w, t))))
	shell.RequestCD(t.Path)
	shell.HintIfMissing(t.Path)
	return nil
}

// prNote prefixes a detail with the pull request number, and its title when one
// is known, so the result line says which pull request you just landed in.
func prNote(pr pullRequest, detail string) string {
	note := fmt.Sprintf("#%d", pr.number)
	if pr.title != "" {
		note += " " + truncate(pr.title, 40)
	}
	if detail != "" {
		note += " · " + detail
	}
	return note
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
