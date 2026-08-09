package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

func TestInitCreatesWorkspaceAndBaseWorktree(t *testing.T) {
	e := newEnv(t)

	for _, p := range []string{".wsg/config.toml", ".wsg/repo.git", ".wsg/shared", "main"} {
		if !e.exists(p) {
			t.Errorf("expected %s to exist after init", p)
		}
	}
	if !e.exists("main/README.md") {
		t.Error("base worktree was not checked out")
	}
	cfg := e.read(".wsg/config.toml")
	if !strings.Contains(cfg, `base = "main"`) {
		t.Errorf("base branch not recorded in config:\n%s", cfg)
	}
	// The base branch should track the remote so sync can fast-forward it.
	up := e.git(e.path("main"), "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if up != "origin/main" {
		t.Errorf("base upstream = %q, want origin/main", up)
	}
}

func TestInitRefusesNonEmptyDirectory(t *testing.T) {
	e := newEnv(t)
	// The workspace root is now non-empty, so a second init must refuse.
	stderr := e.wantCode(wsgerr.General, e.root, "init", e.origin)
	if !strings.Contains(stderr, "already a wsg workspace") {
		t.Errorf("unexpected message: %s", stderr)
	}

	dir := t.TempDir()
	if err := os.WriteFile(dir+"/stray.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	stderr = e.wantCode(wsgerr.General, dir, "init", e.origin)
	if !strings.Contains(stderr, "not empty") {
		t.Errorf("unexpected message: %s", stderr)
	}
}

// Each numbered case below is one step of switch's documented resolution order.

func TestSwitchStep1JumpsToExistingFolder(t *testing.T) {
	e := newEnv(t)
	cdFile := t.TempDir() + "/cd"
	t.Setenv(shell.EnvVar, cdFile)

	e.mustRun(e.path("main"), "switch", "main")

	got, err := os.ReadFile(cdFile)
	if err != nil {
		t.Fatalf("hook file not written: %v", err)
	}
	if string(got) != e.path("main") {
		t.Errorf("cd target = %q, want %q", got, e.path("main"))
	}
}

func TestSwitchStep2CreatesFolderForLocalBranch(t *testing.T) {
	e := newEnv(t)
	// A local branch with no folder — the state left behind by sync pruning a
	// hand-deleted directory.
	e.git(e.path(".wsg", "repo.git"), "branch", "solo", "refs/remotes/origin/main")

	stderr := e.mustRunStderr(e.path("main"), "switch", "solo", "--no-hooks")
	if !strings.Contains(stderr, "folder created") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !e.exists("solo/README.md") {
		t.Error("folder for local branch was not created")
	}
}

func TestSwitchStep3TracksRemoteBranch(t *testing.T) {
	e := newEnv(t, "feat/auth")

	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	if !e.exists("feat-auth/feat-auth.txt") {
		t.Fatal("remote branch folder not created or wrong contents")
	}
	up := e.git(e.path("feat-auth"), "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if up != "origin/feat/auth" {
		t.Errorf("upstream = %q, want origin/feat/auth", up)
	}
}

func TestSwitchStep4ErrorsOnUnknownBranch(t *testing.T) {
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.General, e.path("main"), "switch", "nope", "--no-hooks")
	if !strings.Contains(stderr, "not found") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !strings.Contains(stderr, "wsg switch -c nope") {
		t.Errorf("error should suggest how to create the branch: %s", stderr)
	}
	if e.exists("nope") {
		t.Error("a folder was created for a branch that does not exist")
	}
}

// A branch created with -c must not inherit the base's upstream. git's
// branch.autoSetupMerge default would otherwise make `wsg switch -c hotfix`
// track origin/main, so the next sync would fast-forward hotfix onto main and a
// bare `git push` would target main.
func TestSwitchCreateDoesNotInheritUpstream(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "hotfix", "--no-hooks")

	if !e.exists("hotfix/README.md") {
		t.Fatal("hotfix folder not created")
	}
	out, _, code := e.run(e.path("hotfix"), "ls", "--json")
	if code != 0 {
		t.Fatalf("ls --json exit %d", code)
	}
	var got struct {
		Worktrees []struct {
			Dir      string `json:"dir"`
			Upstream string `json:"upstream"`
		} `json:"worktrees"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	for _, w := range got.Worktrees {
		if w.Dir == "hotfix" && w.Upstream != "" {
			t.Errorf("branch created with -c inherited upstream %q", w.Upstream)
		}
	}
}

// A base is only meaningful when creating. Requiring -c for it is what stops a
// stray second word turning an ordinary switch into a branch nobody asked for.
func TestSwitchRefusesABaseWithoutDashC(t *testing.T) {
	e := newEnv(t, "release-2.1")

	stderr := e.wantCode(wsgerr.Misuse, e.path("main"), "switch", "hotfix", "release-2.1", "--no-hooks")
	if !strings.Contains(stderr, "only applies when creating") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !strings.Contains(stderr, "wsg switch -c hotfix release-2.1") {
		t.Errorf("error should point at -c: %s", stderr)
	}
	if e.exists("hotfix") {
		t.Error("a folder was created despite the misuse")
	}
}

func TestSwitchCreateOffExplicitBase(t *testing.T) {
	e := newEnv(t, "release-2.1")
	e.mustRun(e.path("main"), "switch", "-c", "hotfix", "release-2.1", "--no-hooks")

	// The marker file only exists on release-2.1, so its presence proves
	// which commit the branch was cut from.
	if !e.exists("hotfix/release-2.1.txt") {
		t.Error("hotfix was not branched off release-2.1")
	}
	// And it must not inherit release-2.1's upstream: a hotfix is its own
	// branch, not a second name for the release.
	out, _, _ := e.run(e.path("hotfix"), "ls", "--json")
	var got struct {
		Worktrees []struct {
			Dir      string `json:"dir"`
			Upstream string `json:"upstream"`
		} `json:"worktrees"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	for _, w := range got.Worktrees {
		if w.Dir == "hotfix" && w.Upstream != "" {
			t.Errorf("branch created off a base inherited upstream %q", w.Upstream)
		}
	}
}

// Anything git can resolve works as a base, not just branches.
func TestSwitchCreateOffTag(t *testing.T) {
	e := newEnv(t)
	e.git(e.seed, "tag", "v1.4.0")
	e.git(e.seed, "push", "-q", "origin", "v1.4.0")
	e.mustRun(e.path("main"), "fetch")

	e.mustRun(e.path("main"), "switch", "-c", "from-tag", "v1.4.0", "--no-hooks")
	if !e.exists("from-tag/README.md") {
		t.Error("branch was not created from the tag")
	}
}

// The 60s staleness window can be seconds old and still miss a branch pushed a
// minute ago. An unknown base is worth a round trip rather than an error.
func TestSwitchCreateFetchesAnUnknownBase(t *testing.T) {
	e := newEnv(t)

	// Pushed after the workspace's last fetch, so it is unknown locally and
	// the staleness window will not trigger a refetch on its own.
	e.git(e.seed, "checkout", "-q", "-b", "release-9.9", "main")
	e.write("../seed/release-marker.txt", "9.9\n")
	e.git(e.seed, "add", "-A")
	e.git(e.seed, "commit", "-qm", "release 9.9")
	e.git(e.seed, "push", "-q", "origin", "release-9.9")

	stderr := e.mustRunStderr(e.path("main"), "switch", "-c", "hotfix", "release-9.9", "--no-hooks")
	if !strings.Contains(stderr, "fetching") {
		t.Errorf("expected wsg to fetch for the unknown base:\n%s", stderr)
	}
	if !e.exists("hotfix/release-marker.txt") {
		t.Error("hotfix was not branched off the newly fetched release-9.9")
	}
}

func TestSwitchRejectsUnknownBase(t *testing.T) {
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.General, e.path("main"), "switch", "-c", "hotfix", "no-such-base", "--no-hooks")
	if !strings.Contains(stderr, "not found") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if e.exists("hotfix") {
		t.Error("a folder was created from a base that does not exist")
	}
}

func TestSwitchRejectsExistingBranchWithDashC(t *testing.T) {
	e := newEnv(t, "feat/auth")
	stderr := e.wantCode(wsgerr.General, e.path("main"), "switch", "-c", "main", "--no-hooks")
	if !strings.Contains(stderr, "already") {
		t.Errorf("unexpected message: %s", stderr)
	}
}

func TestSlashBranchMapsToDashFolder(t *testing.T) {
	e := newEnv(t, "feat/deep/nested")
	e.mustRun(e.path("main"), "switch", "feat/deep/nested", "--no-hooks")

	if !e.exists("feat-deep-nested") {
		t.Error("nested branch name did not map to a flat folder name")
	}
}

// When a slash-mapped folder name collides with a real branch of that name, wsg
// must refuse rather than guess, and --dir must provide the way out.
func TestFolderCollisionErrorsAndDirOverrides(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	e.git(e.path(".wsg", "repo.git"), "branch", "feat-auth", "refs/remotes/origin/main")

	stderr := e.wantCode(wsgerr.General, e.path("main"), "switch", "feat-auth", "--no-hooks")
	if !strings.Contains(stderr, "already the worktree for branch feat/auth") {
		t.Errorf("unexpected collision message: %s", stderr)
	}

	e.mustRun(e.path("main"), "switch", "feat-auth", "--dir", "feat-auth-flat", "--no-hooks")
	if !e.exists("feat-auth-flat") {
		t.Error("--dir did not create the requested folder")
	}
	// The custom name must still resolve back to the branch, since wsg keeps
	// no state file and reads the mapping from git.
	out := e.mustRun(e.path("main"), "path", "feat-auth")
	if strings.TrimSpace(out) != e.path("feat-auth-flat") {
		t.Errorf("path = %q, want %q", strings.TrimSpace(out), e.path("feat-auth-flat"))
	}
}

// Flags must be accepted after positional arguments; the README shows
// `wsg switch -c foo --no-hooks`, which Go's flag package alone would misparse.
func TestFlagsAfterPositionalArguments(t *testing.T) {
	e := newEnv(t)
	e.setConfig("post_create", `["exit 1"]`)

	// --no-hooks trailing a positional must suppress the failing hook.
	e.mustRun(e.path("main"), "switch", "-c", "trailing", "--no-hooks")
	if !e.exists("trailing") {
		t.Error("folder not created")
	}
}

func TestPathIsStdoutOnly(t *testing.T) {
	e := newEnv(t)
	stdout, _, code := e.run(e.path("main"), "path", "main")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.TrimSpace(stdout) != e.path("main") {
		t.Errorf("stdout = %q, want just the path", stdout)
	}
	if strings.Count(strings.TrimSpace(stdout), "\n") != 0 {
		t.Errorf("stdout should be exactly one line, got %q", stdout)
	}
}

func TestExitCodes(t *testing.T) {
	e := newEnv(t)

	t.Run("not a workspace", func(t *testing.T) {
		e.wantCode(wsgerr.NotWorkspace, t.TempDir(), "ls")
	})
	t.Run("unknown flag is misuse", func(t *testing.T) {
		e.wantCode(wsgerr.Misuse, e.path("main"), "ls", "--nope")
	})
	t.Run("unknown command is misuse", func(t *testing.T) {
		e.wantCode(wsgerr.Misuse, e.path("main"), "frobnicate")
	})
	t.Run("missing argument is misuse", func(t *testing.T) {
		e.wantCode(wsgerr.Misuse, e.path("main"), "switch")
	})
	t.Run("help is success", func(t *testing.T) {
		e.wantCode(wsgerr.OK, e.path("main"), "--help")
	})
}

func TestUnknownCommandSuggests(t *testing.T) {
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.Misuse, e.path("main"), "swich")
	if !strings.Contains(stderr, "wsg switch") {
		t.Errorf("expected a suggestion for 'switch': %s", stderr)
	}
}

// `wsg init` with no URL leaves a workspace with no repository; `wsg add`
// attaches one later. The whole flow had no coverage at all.
func TestBareInitThenAdd(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()

	e.mustRun(dir, "init")
	if _, err := os.Stat(filepath.Join(dir, ".wsg", "config.toml")); err != nil {
		t.Fatalf("bare init wrote no config: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main")); err == nil {
		t.Error("bare init created a worktree despite having no repository")
	}

	// Until a repository is attached there is nothing to switch to.
	stderr := e.wantCode(wsgerr.General, dir, "switch", "-c", "foo")
	if !strings.Contains(stderr, "no repository") {
		t.Errorf("unexpected message before add: %s", stderr)
	}

	e.mustRun(dir, "add", e.origin, "--no-hooks")
	if _, err := os.Stat(filepath.Join(dir, "main", "README.md")); err != nil {
		t.Fatalf("add did not create the base worktree: %v", err)
	}

	// One repository per workspace.
	stderr = e.wantCode(wsgerr.General, dir, "add", e.origin)
	if !strings.Contains(stderr, "already tracks") {
		t.Errorf("second add should have been refused: %s", stderr)
	}
}

func TestVersionIsReportedOnStdout(t *testing.T) {
	e := newEnv(t)
	for _, flag := range []string{"--version", "-V", "version"} {
		stdout, stderr, code := e.run(e.path("main"), flag)
		if code != wsgerr.OK {
			t.Fatalf("%s: exit %d", flag, code)
		}
		if stderr != "" {
			t.Errorf("%s wrote to stderr: %q", flag, stderr)
		}
		if !strings.HasPrefix(stdout, "wsg ") || len(strings.TrimSpace(stdout)) < 5 {
			t.Errorf("%s = %q, want 'wsg <version>'", flag, stdout)
		}
		if strings.Count(strings.TrimSpace(stdout), "\n") != 0 {
			t.Errorf("%s should print one line, got %q", flag, stdout)
		}
	}
}
