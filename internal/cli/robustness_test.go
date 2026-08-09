package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// Branch names are only constrained by git, and git allows far more than the
// examples in the README. Only "/" is rewritten for the folder name.
func TestAwkwardBranchNames(t *testing.T) {
	names := []struct{ branch, folder string }{
		{"feat/a/b/c", "feat-a-b-c"},
		{"dots.in.name", "dots.in.name"},
		{"UPPER-Case", "UPPER-Case"},
		// CJK and emoji are safe across filesystems; accented Latin is not,
		// because macOS normalises it and the round trip stops being exact.
		{"feature/日本語", "feature-日本語"},
		{"wip/🚀-rocket", "wip-🚀-rocket"},
		{strings.Repeat("long-", 14) + "end", strings.Repeat("long-", 14) + "end"},
	}
	e := newEnv(t)
	for _, n := range names {
		e.git(e.path(".wsg", "repo.git"), "branch", n.branch, "refs/remotes/origin/main")
	}
	for _, n := range names {
		if _, _, code := e.run(e.path("main"), "switch", n.branch, "--no-hooks"); code != 0 {
			t.Errorf("switch %q exited %d", n.branch, code)
			continue
		}
		if !e.exists(n.folder) {
			t.Errorf("branch %q did not produce folder %q", n.branch, n.folder)
		}
		// The mapping must round-trip, since wsg keeps no state file.
		out, _, code := e.run(e.path("main"), "path", n.branch)
		if code != 0 || strings.TrimSpace(out) != e.path(n.folder) {
			t.Errorf("path %q = %q (exit %d), want %q", n.branch, strings.TrimSpace(out), code, e.path(n.folder))
		}
	}
}

// Everything wsg does builds paths and shells out; a space in the workspace
// path is the classic way for that to come apart.
func TestWorkspaceInPathWithSpaces(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(tempDir(t), "dir with spaces", "my ws")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	e.mustRun(dir, "init", e.origin, "--no-hooks")
	e.mustRun(dir, "switch", "-c", "spaced", "--no-hooks")
	if _, err := os.Stat(filepath.Join(dir, "spaced")); err != nil {
		t.Fatalf("folder not created under a spaced path: %v", err)
	}

	// post_create runs through `sh -c`, where an unquoted path would break.
	cfg := filepath.Join(dir, ".wsg", "config.toml")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(strings.Replace(string(b),
		"post_create = []", `post_create = ["pwd > .where"]`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	e.mustRun(dir, "switch", "-c", "hooked")
	where, err := os.ReadFile(filepath.Join(dir, "hooked", ".where"))
	if err != nil {
		t.Fatalf("hook did not run: %v", err)
	}
	if got := strings.TrimSpace(string(where)); !strings.HasSuffix(got, "hooked") {
		t.Errorf("hook ran in %q, want the new folder", got)
	}
}

// A hand-edited config that no longer parses must fail as an error naming the
// file, not as a panic.
func TestUnparseableConfigFailsCleanly(t *testing.T) {
	dir := tempDir(t)
	if err := os.MkdirAll(filepath.Join(dir, ".wsg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".wsg", "config.toml"), []byte("garbage {{{\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.General, dir, "ls")
	if !strings.Contains(stderr, "config.toml") {
		t.Errorf("error should name the offending file: %s", stderr)
	}
}

// git allows a detached worktree even though wsg never makes one. Every command
// that walks the worktree list has to cope with a branch-less entry.
func TestDetachedWorktreeIsHandled(t *testing.T) {
	e := newEnv(t)
	e.git(e.path(".wsg", "repo.git"), "worktree", "add", "--detach", e.path("loose"), "main")

	if _, _, code := e.run(e.path("main"), "ls"); code != 0 {
		t.Errorf("ls exited %d with a detached worktree present", code)
	}
	stderr := e.mustRunStderr(e.path("main"), "sync")
	if !strings.Contains(stderr, "detached") {
		t.Errorf("sync should report the detached worktree, not ignore it:\n%s", stderr)
	}
}

// A workspace created inside an unrelated git repository must find its own
// .wsg/, not walk up into the enclosing repo.
func TestWorkspaceNestedInsideAnotherRepo(t *testing.T) {
	e := newEnv(t)
	outer := tempDir(t)
	e.git(outer, "init", "-q", ".")
	inner := filepath.Join(outer, "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}

	e.mustRun(inner, "init", e.origin, "--no-hooks")
	out := e.mustRun(inner, "path", "main")
	if got := strings.TrimSpace(out); !strings.HasPrefix(got, inner) {
		t.Errorf("resolved %q, which is outside the inner workspace %q", got, inner)
	}
}
