package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

func TestSyncFastForwards(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	e.commitTo("main", "new.txt", "new\n")

	stderr := e.mustRunStderr(e.path("main"), "sync")
	if !strings.Contains(stderr, "updated 1 commit") {
		t.Errorf("expected main to fast-forward:\n%s", stderr)
	}
	if !e.exists("main/new.txt") {
		t.Error("fast-forward did not update the working folder")
	}
}

func TestSyncSkipsDirtyFolder(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	e.commitTo("feat/auth", "upstream.txt", "upstream\n")
	// Uncommitted work in the folder that is behind.
	e.write("feat-auth/scratch.txt", "wip\n")

	stderr := e.mustRunStderr(e.path("main"), "sync")
	if !strings.Contains(stderr, "skipped (1 uncommitted change)") {
		t.Errorf("expected feat-auth to be skipped:\n%s", stderr)
	}
	if e.exists("feat-auth/upstream.txt") {
		t.Error("a dirty folder was updated anyway")
	}
	// Skipping is a report, not a failure.
	e.wantCode(wsgerr.OK, e.path("main"), "sync")
}

func TestSyncReportsDivergedAndExits4(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	// Local commit, then a force-push that rewrites the same branch.
	e.write("feat-auth/rewrite.txt", "local\n")
	e.git(e.path("feat-auth"), "add", "-A")
	e.git(e.path("feat-auth"), "commit", "-qm", "local work")

	e.git(e.seed, "checkout", "-q", "feat/auth")
	e.git(e.seed, "commit", "-q", "--amend", "-m", "rewritten")
	e.git(e.seed, "push", "-qf", "origin", "feat/auth")

	stderr := e.wantCode(wsgerr.Diverged, e.path("main"), "sync")
	if !strings.Contains(stderr, "diverged") {
		t.Errorf("expected a diverged report:\n%s", stderr)
	}
	// The report already explained it; no second error line.
	if strings.Contains(stderr, "✗ ") && strings.Contains(stderr, "diverged and needs") {
		t.Errorf("diverged outcome should not be restated as an error:\n%s", stderr)
	}
}

func TestSyncReportsUpstreamGone(t *testing.T) {
	e := newEnv(t, "fix-login")
	e.mustRun(e.path("main"), "switch", "fix-login", "--no-hooks")

	e.git(e.seed, "push", "-q", "origin", "--delete", "fix-login")

	stderr := e.mustRunStderr(e.path("main"), "sync")
	if !strings.Contains(stderr, "upstream gone") {
		t.Errorf("expected an upstream-gone report:\n%s", stderr)
	}
}

func TestSyncSkipsBranchWithoutUpstream(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "solo", "--no-hooks")

	stderr := e.mustRunStderr(e.path("main"), "sync")
	if !strings.Contains(stderr, "no upstream") {
		t.Errorf("expected solo to be skipped for lack of an upstream:\n%s", stderr)
	}
}

// Fast-forward only, never a merge: a folder that is both ahead and behind must
// be left alone rather than having a merge commit created in it.
func TestPullNeverMerges(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	e.write("feat-auth/mine.txt", "mine\n")
	e.git(e.path("feat-auth"), "add", "-A")
	e.git(e.path("feat-auth"), "commit", "-qm", "mine")
	e.commitTo("feat/auth", "theirs.txt", "theirs\n")

	before := e.git(e.path("feat-auth"), "rev-parse", "HEAD")
	e.wantCode(wsgerr.Diverged, e.path("main"), "sync")
	after := e.git(e.path("feat-auth"), "rev-parse", "HEAD")

	if before != after {
		t.Error("pull moved HEAD on a diverged branch; it must be fast-forward only")
	}
	if e.exists("feat-auth/theirs.txt") {
		t.Error("a merge happened in a diverged folder")
	}
}

func TestSyncJSONShape(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.commitTo("main", "new.txt", "new\n")

	stdout, _, code := e.run(e.path("main"), "sync", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}

	var got struct {
		Fetched bool `json:"fetched"`
		Results []struct {
			Dir     string `json:"dir"`
			Branch  string `json:"branch"`
			Status  string `json:"status"`
			Commits int    `json:"commits"`
		} `json:"results"`
		Summary map[string]int `json:"summary"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not valid json: %v\n%s", err, stdout)
	}
	if !got.Fetched {
		t.Error("fetched should be true for sync")
	}
	if len(got.Results) != 2 {
		t.Fatalf("got %d results, want 2", len(got.Results))
	}
	var mainResult *struct {
		Dir     string `json:"dir"`
		Branch  string `json:"branch"`
		Status  string `json:"status"`
		Commits int    `json:"commits"`
	}
	for i := range got.Results {
		if got.Results[i].Dir == "main" {
			mainResult = &got.Results[i]
		}
	}
	if mainResult == nil {
		t.Fatal("no result for the main folder")
	}
	if mainResult.Status != "updated" || mainResult.Commits != 1 {
		t.Errorf("main = %+v, want status updated with 1 commit", *mainResult)
	}
}

func TestLsJSONShape(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	stdout, _, code := e.run(e.path("feat-auth"), "ls", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var got struct {
		Base      string `json:"base"`
		Worktrees []struct {
			Dir     string `json:"dir"`
			Branch  string `json:"branch"`
			Current bool   `json:"current"`
		} `json:"worktrees"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not valid json: %v\n%s", err, stdout)
	}
	if got.Base != "main" {
		t.Errorf("base = %q", got.Base)
	}
	current := ""
	for _, w := range got.Worktrees {
		if w.Current {
			current = w.Dir
		}
	}
	if current != "feat-auth" {
		t.Errorf("current folder = %q, want feat-auth", current)
	}
}

// --json must put nothing on stdout but json, so a script can pipe it directly.
func TestJSONStdoutIsUncontaminated(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	for _, args := range [][]string{{"ls", "--json"}, {"sync", "--json"}} {
		stdout, _, _ := e.run(e.path("main"), args...)
		var v any
		if err := json.Unmarshal([]byte(stdout), &v); err != nil {
			t.Errorf("wsg %s: stdout is not pure json: %v\n%s", strings.Join(args, " "), err, stdout)
		}
	}
}

func TestPullDefaultsToCurrentFolder(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.commitTo("main", "new.txt", "new\n")
	e.commitTo("feat/auth", "other.txt", "other\n")
	e.mustRun(e.path("main"), "fetch")

	e.mustRun(e.path("main"), "pull")

	if !e.exists("main/new.txt") {
		t.Error("pull did not update the folder it was run in")
	}
	if e.exists("feat-auth/other.txt") {
		t.Error("pull without --all touched another folder")
	}
}

func TestFetchChangesNoFiles(t *testing.T) {
	e := newEnv(t)
	e.commitTo("main", "new.txt", "new\n")

	e.mustRun(e.path("main"), "fetch")

	if e.exists("main/new.txt") {
		t.Error("fetch modified a working folder; it must only download refs")
	}
	// But the ref should now be present locally.
	if _, err := os.Stat(e.path(".wsg", "repo.git", "FETCH_HEAD")); err != nil {
		t.Error("fetch did not record FETCH_HEAD")
	}
}

// Deleting a folder with rm -rf leaves git metadata pointing at nothing, which
// silently blocks recreating that branch's folder. sync is the one command that
// walks every folder, so it is where the stale entry gets noticed and cleared.
func TestSyncPrunesHandDeletedFolder(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "spike", "--no-hooks")
	if err := os.RemoveAll(e.path("spike")); err != nil {
		t.Fatal(err)
	}

	stderr := e.mustRunStderr(e.path("main"), "sync")
	if !strings.Contains(stderr, "pruned") {
		t.Errorf("expected the stale folder to be reported as pruned:\n%s", stderr)
	}

	list := e.git(e.path(".wsg", "repo.git"), "worktree", "list")
	if strings.Contains(list, "spike") {
		t.Errorf("stale worktree metadata survived sync:\n%s", list)
	}
	// Pruning clears metadata only; the branch itself must survive so the
	// folder can be recreated with its commits intact.
	if b := e.git(e.path(".wsg", "repo.git"), "branch", "--list", "spike"); b == "" {
		t.Error("sync deleted the branch, not just the stale folder metadata")
	}
	// And recreating it must now work.
	e.mustRun(e.path("main"), "switch", "spike", "--no-hooks")
	if !e.exists("spike") {
		t.Error("folder could not be recreated after pruning")
	}
}
