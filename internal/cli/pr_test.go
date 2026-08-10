package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// openPR publishes a commit at refs/pull/<n>/head without a branch on origin,
// which is exactly the shape a fork's pull request has.
func (e *env) openPR(t *testing.T, n string, file, content string) {
	t.Helper()
	e.git(e.seed, "checkout", "-q", "-b", "contributor-"+n, "main")
	if err := os.WriteFile(e.seed+"/"+file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	e.git(e.seed, "add", "-A")
	e.git(e.seed, "commit", "-qm", "work for pr "+n)
	e.git(e.seed, "push", "-q", "origin", "contributor-"+n+":refs/pull/"+n+"/head")
	e.git(e.seed, "checkout", "-q", "main")
	e.git(e.seed, "branch", "-qD", "contributor-"+n)
}

// A pull request with no branch here — a fork's — is fetched from
// refs/pull/<n>/head into pr-<n>, with no upstream to push to.
func TestPRFromAForkLandsInPrNumberFolder(t *testing.T) {
	e := newEnv(t)
	e.openPR(t, "42", "fix.txt", "fix from a fork\n")

	stderr := e.mustRunStderr(e.path("main"), "pr", "42", "--no-hooks")
	if !strings.Contains(stderr, "refs/pull/42/head") {
		t.Errorf("should say where the commit came from:\n%s", stderr)
	}
	if !e.exists("pr-42/fix.txt") {
		t.Fatal("the fork's commit was not checked out")
	}
	if got := e.git(e.path("pr-42"), "rev-parse", "--abbrev-ref", "HEAD"); got != "pr-42" {
		t.Errorf("branch = %q, want pr-42", got)
	}
	// No upstream: you cannot push to someone else's fork.
	out, _, _ := e.run(e.path("pr-42"), "ls", "--json")
	if strings.Contains(out, `"upstream": "origin/pr-42"`) {
		t.Error("a fork's pull request must not track an upstream")
	}
}

// Without gh there is no way to learn a pull request's branch name, so even a
// same-repo one is reached by number and lands in pr-<n>. That is the documented
// cost of gh being optional: with it installed, the same pull request would land
// in the branch's own folder instead.
func TestPRWithoutGhFallsBackToNumber(t *testing.T) {
	e := newEnv(t, "feat/auth")
	// Without gh, wsg cannot know the branch, so it uses refs/pull. Publish
	// the branch's own head there, which is what GitHub does.
	head := e.git(e.seed, "rev-parse", "feat/auth")
	e.git(e.seed, "push", "-q", "origin", head+":refs/pull/7/head")

	e.mustRun(e.path("main"), "pr", "7", "--no-hooks")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	// Two folders: pr-7 from the number, feat-auth from the branch. With gh
	// available both commands would resolve to feat-auth alone.
	out, _, _ := e.run(e.path("main"), "ls", "--json")
	if !strings.Contains(out, "pr-7") || !strings.Contains(out, "feat-auth") {
		t.Errorf("expected both folders without gh:\n%s", out)
	}
	// Both are usable checkouts of the same commit.
	if a, b := e.git(e.path("pr-7"), "rev-parse", "HEAD"), e.git(e.path("feat-auth"), "rev-parse", "HEAD"); a != b {
		t.Errorf("pr-7 at %s but feat-auth at %s; expected the same commit", a, b)
	}
}

// Re-running is navigation and nothing else: it must not move the branch.
func TestPRReRunNavigatesWithoutUpdating(t *testing.T) {
	e := newEnv(t)
	e.openPR(t, "11", "a.txt", "first\n")
	e.mustRun(e.path("main"), "pr", "11", "--no-hooks")
	before := e.git(e.path("pr-11"), "rev-parse", "HEAD")

	// The contributor pushes again.
	e.git(e.seed, "checkout", "-q", "-b", "more-11", "main")
	e.write("../seed/a.txt", "second\n")
	e.git(e.seed, "add", "-A")
	e.git(e.seed, "commit", "-qm", "more")
	e.git(e.seed, "push", "-qf", "origin", "more-11:refs/pull/11/head")
	e.git(e.seed, "checkout", "-q", "main")

	stderr := e.mustRunStderr(e.path("main"), "pr", "11", "--no-hooks")
	if after := e.git(e.path("pr-11"), "rev-parse", "HEAD"); after != before {
		t.Error("re-running moved the branch; it should only navigate")
	}
	if !strings.Contains(stderr, "pr-11") {
		t.Errorf("should report where it went:\n%s", stderr)
	}
}

func TestPRRejectsNonsense(t *testing.T) {
	e := newEnv(t)
	for _, arg := range []string{"abc", "0", "-3", "1.5"} {
		if _, _, code := e.run(e.path("main"), "pr", arg); code != wsgerr.Misuse {
			t.Errorf("pr %q exited %d, want %d", arg, code, wsgerr.Misuse)
		}
	}
	if _, _, code := e.run(e.path("main"), "pr"); code != wsgerr.Misuse {
		t.Error("pr with no number should be misuse")
	}
	if _, _, code := e.run(e.path("main"), "pr", "1", "2"); code != wsgerr.Misuse {
		t.Error("pr with two numbers should be misuse")
	}
	// A leading # is how people write PR numbers, and should be accepted.
	e.openPR(t, "5", "b.txt", "x\n")
	e.mustRun(e.path("main"), "pr", "#5", "--no-hooks")
	if !e.exists("pr-5") {
		t.Error("'#5' should be accepted as a number")
	}
}

// A pull request that does not exist must fail clearly, not half-create a folder.
func TestPRMissingFailsCleanly(t *testing.T) {
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.General, e.path("main"), "pr", "999", "--no-hooks")
	if !strings.Contains(stderr, "999") {
		t.Errorf("error should name the pull request:\n%s", stderr)
	}
	if e.exists("pr-999") {
		t.Error("a folder was created for a pull request that does not exist")
	}
}

func TestGithubSlug(t *testing.T) {
	ok := map[string]string{
		"git@github.com:FailproofAI/agenteye.git":     "FailproofAI/agenteye",
		"https://github.com/FailproofAI/agenteye.git": "FailproofAI/agenteye",
		"https://github.com/FailproofAI/agenteye":     "FailproofAI/agenteye",
		"ssh://git@github.com/owner/repo.git":         "owner/repo",
	}
	for url, want := range ok {
		got, isGH := githubSlug(url)
		if !isGH || got != want {
			t.Errorf("githubSlug(%q) = %q,%v; want %q,true", url, got, isGH, want)
		}
	}
	// Anything not GitHub must be reported as such, so wsg neither shells out
	// to gh nor promises refs/pull will exist.
	for _, url := range []string{
		"git@gitlab.com:owner/repo.git",
		"https://bitbucket.org/owner/repo.git",
		"/srv/git/local.git",
		"",
	} {
		if _, isGH := githubSlug(url); isGH {
			t.Errorf("githubSlug(%q) claimed GitHub", url)
		}
	}
}
