package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

func TestDeleteRemovesFolderAndBranch(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	e.mustRun(e.path("main"), "delete", "feat/auth")

	if e.exists("feat-auth") {
		t.Error("folder still present after delete")
	}
	out := e.git(e.path(".wsg", "repo.git"), "branch", "--list", "feat/auth")
	if out != "" {
		t.Errorf("local branch survived delete: %q", out)
	}
}

func TestDeleteRefusesBaseBranch(t *testing.T) {
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.Misuse, e.path("main"), "delete", "main")
	if !strings.Contains(stderr, "base branch") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !e.exists("main") {
		t.Fatal("base folder was removed despite the refusal")
	}
}

func TestDeleteRefusesDirtyFolder(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.write("feat-auth/scratch.txt", "wip\n")

	stderr := e.wantCode(wsgerr.Blocked, e.path("main"), "delete", "feat/auth")
	if !strings.Contains(stderr, "uncommitted") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !e.exists("feat-auth") {
		t.Fatal("folder was deleted despite uncommitted changes")
	}

	// --force is the documented override.
	e.mustRun(e.path("main"), "delete", "feat/auth", "--force")
	if e.exists("feat-auth") {
		t.Error("--force did not delete the folder")
	}
}

func TestDeleteRefusesUnpushedCommits(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "solo", "--no-hooks")
	e.write("solo/work.txt", "work\n")
	e.git(e.path("solo"), "add", "-A")
	e.git(e.path("solo"), "commit", "-qm", "unpushed work")

	stderr := e.wantCode(wsgerr.Blocked, e.path("main"), "delete", "solo")
	if !strings.Contains(stderr, "not on") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !e.exists("solo") {
		t.Fatal("folder was deleted despite unpushed commits")
	}
}

// A fresh branch with no commits of its own is not unpushed work, and deleting
// it must not be blocked.
func TestDeleteAllowsEmptyBranch(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "empty", "--no-hooks")
	e.mustRun(e.path("main"), "delete", "empty")

	if e.exists("empty") {
		t.Error("folder still present")
	}
}

func TestDeleteMovesYouOutOfTheFolder(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	cdFile := t.TempDir() + "/cd"
	t.Setenv(shell.EnvVar, cdFile)

	// Standing inside the folder being deleted.
	e.mustRun(e.path("feat-auth"), "delete", "feat/auth")

	got, err := os.ReadFile(cdFile)
	if err != nil {
		t.Fatalf("hook file not written: %v", err)
	}
	if string(got) != e.path("main") {
		t.Errorf("cd target = %q, want the base folder %q", got, e.path("main"))
	}
}

func TestDeleteLeavesRemoteAloneByDefault(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.mustRun(e.path("main"), "delete", "feat/auth", "--force")

	refs := e.git(e.origin, "branch", "--list", "feat/auth")
	if refs == "" {
		t.Error("delete removed the branch on the remote without --remote")
	}
}

func TestDeleteRemoteFlagDeletesUpstream(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.mustRun(e.path("main"), "delete", "feat/auth", "--remote")

	refs := e.git(e.origin, "branch", "--list", "feat/auth")
	if refs != "" {
		t.Errorf("--remote did not delete the upstream branch: %q", refs)
	}
}

func TestCleanPrunesHandDeletedFolder(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "spike", "--no-hooks")
	if err := os.RemoveAll(e.path("spike")); err != nil {
		t.Fatal(err)
	}

	// Without --yes it only reports.
	stderr := e.mustRunStderr(e.path("main"), "clean")
	if !strings.Contains(stderr, "would prune") {
		t.Errorf("expected a plan:\n%s", stderr)
	}
	list := e.git(e.path(".wsg", "repo.git"), "worktree", "list")
	if !strings.Contains(list, "spike") {
		t.Error("clean without --yes changed state")
	}

	e.mustRun(e.path("main"), "clean", "--yes")
	list = e.git(e.path(".wsg", "repo.git"), "worktree", "list")
	if strings.Contains(list, "spike") {
		t.Error("clean --yes did not prune the stale worktree metadata")
	}
	// Pruning clears metadata only; the branch itself survives, so the
	// folder can be recreated with its commits intact.
	if b := e.git(e.path(".wsg", "repo.git"), "branch", "--list", "spike"); b == "" {
		t.Error("clean deleted the branch, not just the stale folder metadata")
	}
}

func TestCleanDeletesBranchWithGoneUpstream(t *testing.T) {
	e := newEnv(t, "fix-login")
	e.mustRun(e.path("main"), "switch", "fix-login", "--no-hooks")

	// The shape of a merged PR that the host auto-deleted.
	e.git(e.seed, "push", "-q", "origin", "--delete", "fix-login")
	e.mustRun(e.path("main"), "fetch")

	stderr := e.mustRunStderr(e.path("main"), "clean")
	if !strings.Contains(stderr, "upstream is gone") {
		t.Errorf("expected the gone branch in the plan:\n%s", stderr)
	}

	e.mustRun(e.path("main"), "clean", "--yes")
	if e.exists("fix-login") {
		t.Error("folder for the gone branch was not removed")
	}
	if b := e.git(e.path(".wsg", "repo.git"), "branch", "--list", "fix-login"); b != "" {
		t.Error("branch with a gone upstream was not deleted")
	}
}

func TestCleanSkipsDirtyFolder(t *testing.T) {
	e := newEnv(t, "fix-login")
	e.mustRun(e.path("main"), "switch", "fix-login", "--no-hooks")
	e.write("fix-login/scratch.txt", "wip\n")

	e.git(e.seed, "push", "-q", "origin", "--delete", "fix-login")
	e.mustRun(e.path("main"), "fetch")

	e.mustRun(e.path("main"), "clean", "--yes")
	if !e.exists("fix-login") {
		t.Error("clean deleted a folder with uncommitted changes")
	}
}

func TestCleanNeverTouchesBase(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "clean", "--yes")
	if !e.exists("main") {
		t.Error("clean removed the base folder")
	}
}

// A worktree pinned with `git worktree lock` must produce wsg's own message
// rather than a raw porcelain error from git.
func TestDeleteReportsLockedWorktree(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.git(e.path(".wsg", "repo.git"), "worktree", "lock", "--reason", "on a usb stick", e.path("feat-auth"))

	stderr := e.wantCode(wsgerr.Blocked, e.path("main"), "delete", "feat/auth")
	if !strings.Contains(stderr, "locked") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !strings.Contains(stderr, "on a usb stick") {
		t.Errorf("lock reason should be surfaced: %s", stderr)
	}
	if !e.exists("feat-auth") {
		t.Error("locked folder was removed")
	}
}
