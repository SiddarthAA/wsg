package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

func TestPostCreateRunsInNewFolder(t *testing.T) {
	e := newEnv(t)
	e.setConfig("post_create", `["pwd > .where", "echo $WSG_BRANCH > .branch"]`)

	e.mustRun(e.path("main"), "switch", "-c", "hooked")

	if got := strings.TrimSpace(e.read("hooked/.where")); got != e.path("hooked") {
		t.Errorf("hook ran in %q, want the new folder %q", got, e.path("hooked"))
	}
	if got := strings.TrimSpace(e.read("hooked/.branch")); got != "hooked" {
		t.Errorf("WSG_BRANCH = %q, want hooked", got)
	}
}

// A failing hook must stop the sequence, keep the folder, and exit non-zero, so
// the user can fix it and re-run rather than losing the branch.
func TestPostCreateFailureKeepsFolder(t *testing.T) {
	e := newEnv(t)
	e.setConfig("post_create", `["echo first > .one", "exit 3", "echo third > .three"]`)

	stderr := e.wantCode(wsgerr.General, e.path("main"), "switch", "-c", "broken")

	if !e.exists("broken") {
		t.Fatal("folder was removed after a hook failure")
	}
	if !e.exists("broken/.one") {
		t.Error("commands before the failure did not run")
	}
	if e.exists("broken/.three") {
		t.Error("commands after the failure ran; hooks must stop at the first failure")
	}
	if !strings.Contains(stderr, "post_create failed") {
		t.Errorf("unexpected message: %s", stderr)
	}
	if !strings.Contains(stderr, "was kept") {
		t.Errorf("error should say the folder was kept: %s", stderr)
	}
}

func TestNoHooksSkipsPostCreate(t *testing.T) {
	e := newEnv(t)
	e.setConfig("post_create", `["exit 1"]`)

	e.mustRun(e.path("main"), "switch", "-c", "unhooked", "--no-hooks")
	if !e.exists("unhooked") {
		t.Error("folder not created")
	}
}

// link gives every folder one shared file: editing it once is seen everywhere.
func TestLinkSharesOneFile(t *testing.T) {
	e := newEnv(t)
	e.setConfig("link", `[".env"]`)
	e.write("main/.env", "SECRET=one\n")

	e.mustRun(e.path("main"), "switch", "-c", "feat", "--no-hooks")

	if !e.isSymlink("feat/.env") {
		t.Fatal("linked file is not a symlink in the new folder")
	}
	// Seeding moves the real file into the store and links the base back to
	// it, so the base is not a special case.
	if !e.isSymlink("main/.env") {
		t.Error("base worktree was not re-linked to the shared store")
	}
	if !e.exists(".wsg/shared/.env") {
		t.Fatal("file was not moved into the shared store")
	}

	e.write("main/.env", "SECRET=two\n")
	if got := e.read("feat/.env"); got != "SECRET=two\n" {
		t.Errorf("linked file did not follow the edit: %q", got)
	}
}

// copy gives every folder its own file, including the base. Symlinking the base
// would make edits there silently rewrite the template later folders copy from.
func TestCopyStaysIndependent(t *testing.T) {
	e := newEnv(t)
	e.setConfig("copy", `["local.txt"]`)
	e.write("main/local.txt", "original\n")

	e.mustRun(e.path("main"), "switch", "-c", "feat", "--no-hooks")

	if e.isSymlink("feat/local.txt") {
		t.Error("copied file is a symlink in the new folder")
	}
	if e.isSymlink("main/local.txt") {
		t.Error("copy seeding symlinked the base worktree; it must stay independent")
	}
	if got := e.read("feat/local.txt"); got != "original\n" {
		t.Errorf("copy content = %q", got)
	}

	e.write("feat/local.txt", "changed\n")
	if got := e.read("main/local.txt"); got != "original\n" {
		t.Errorf("editing the copy changed the base: %q", got)
	}
	if got := e.read(".wsg/shared/local.txt"); got != "original\n" {
		t.Errorf("editing the copy changed the shared template: %q", got)
	}
}

func TestLinkMissingFileIsWarningNotFailure(t *testing.T) {
	e := newEnv(t)
	e.setConfig("link", `[".env"]`)
	// .env exists nowhere.

	stderr := e.mustRunStderr(e.path("main"), "switch", "-c", "feat", "--no-hooks")
	if !strings.Contains(stderr, ".env") {
		t.Errorf("expected a warning about the missing file:\n%s", stderr)
	}
	if !e.exists("feat") {
		t.Error("a missing linked file cost the whole worktree")
	}
}

// A hand-edited config must not be able to make wsg write outside the workspace.
func TestLinkPathTraversalRefused(t *testing.T) {
	e := newEnv(t)
	e.setConfig("link", `["../../escape.txt"]`)

	e.mustRun(e.path("main"), "switch", "-c", "feat", "--no-hooks")

	outside := filepath.Join(filepath.Dir(e.root), "escape.txt")
	if _, err := os.Stat(outside); err == nil {
		t.Error("a ../ entry escaped the workspace")
	}
}

func TestTrackedFileIsNotMovedIntoSharedStore(t *testing.T) {
	e := newEnv(t)
	// README.md is tracked; moving it into the store would show up as a
	// deletion in git status.
	e.setConfig("link", `["README.md"]`)

	e.mustRunStderr(e.path("main"), "switch", "-c", "feat", "--no-hooks")

	if e.isSymlink("main/README.md") {
		t.Error("a tracked file was moved into the shared store")
	}
	status := e.git(e.path("main"), "status", "--porcelain")
	if status != "" {
		t.Errorf("base worktree is dirty after switch: %q", status)
	}
}

func TestPostCreateDetectedFromLockfile(t *testing.T) {
	e := newEnv(t)
	// Re-init a fresh workspace whose repo carries a pnpm lockfile.
	e.git(e.seed, "checkout", "-q", "main")
	if err := os.WriteFile(filepath.Join(e.seed, "pnpm-lock.yaml"), []byte("lockfileVersion: 9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.git(e.seed, "add", "-A")
	e.git(e.seed, "commit", "-qm", "add lockfile")
	e.git(e.seed, "push", "-q", "origin", "main")

	dir := t.TempDir()
	e.mustRun(dir, "init", e.origin, "--no-hooks")

	cfg, err := os.ReadFile(filepath.Join(dir, ".wsg", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), "pnpm install") {
		t.Errorf("pnpm not detected from the lockfile:\n%s", cfg)
	}
}

// Replacing a linked file with a real one silently opts that folder out of
// sharing — exactly the staleness that makes link the right default for .env.
// The next folder created is where wsg notices, so that is where it warns.
func TestLinkDriftIsReported(t *testing.T) {
	e := newEnv(t)
	e.setConfig("link", `[".env"]`)
	e.write("main/.env", "SECRET=one\n")

	// First switch seeds the store and links the base folder back to it.
	e.mustRun(e.path("main"), "switch", "-c", "first", "--no-hooks")
	if !e.isSymlink("main/.env") {
		t.Fatal("base folder was not linked to the shared store")
	}

	// Something replaces the symlink with a real file.
	if err := os.Remove(e.path("main", ".env")); err != nil {
		t.Fatal(err)
	}
	e.write("main/.env", "SECRET=drifted\n")

	stderr := e.mustRunStderr(e.path("main"), "switch", "-c", "second", "--no-hooks")
	if !strings.Contains(stderr, "real file") {
		t.Errorf("expected a drift warning:\n%s", stderr)
	}
	// The new folder still links to the store, and the warning is not fatal.
	if !e.isSymlink("second/.env") {
		t.Error("new folder was not linked despite the warning")
	}
	if got := e.read("second/.env"); got != "SECRET=one\n" {
		t.Errorf("new folder got %q, want the shared store's contents", got)
	}
}

// A successful install has nothing to say worth scrolling the result off the
// screen; a failed one needs every line of it.
func TestPostCreateOutputIsHiddenUnlessItFails(t *testing.T) {
	e := newEnv(t)
	// The marker must not appear in the command text, or the step's own label
	// would match and the assertion would prove nothing.
	e.setConfig("post_create", `["echo LEAK | tr L Z"]`)

	stderr := e.mustRunStderr(e.path("main"), "switch", "-c", "quiet")
	if strings.Contains(stderr, "ZEAK") {
		t.Errorf("successful hook output leaked into the report:\n%s", stderr)
	}
	if !strings.Contains(stderr, "echo LEAK | tr L Z") {
		t.Errorf("the step itself should still be reported:\n%s", stderr)
	}

	e.setConfig("post_create", `["echo BEFORE | tr B Q; exit 7"]`)
	stderr = e.wantCode(wsgerr.General, e.path("main"), "switch", "-c", "loud")
	if !strings.Contains(stderr, "QEFORE") {
		t.Errorf("failed hook output was withheld:\n%s", stderr)
	}
	if !strings.Contains(stderr, "exit 7") {
		t.Errorf("exit status not reported:\n%s", stderr)
	}
}
