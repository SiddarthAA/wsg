package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/ui"
)

// The tests in this package drive real git repositories in temp directories.
// wsg is a thin layer over git, so stubbing git out would test almost nothing
// that matters — worktree bookkeeping, tracking config and fast-forward rules
// are precisely where the behaviour lives.

// env is one test workspace: an upstream bare repo plus a wsg workspace.
type env struct {
	t      *testing.T
	root   string // the wsg workspace directory
	origin string // the bare upstream
	seed   string // an ordinary clone used to push changes as "someone else"
}

// run executes a wsg command with the working directory set to dir, capturing
// both streams. It returns stdout, stderr and the exit code.
func (e *env) run(dir string, args ...string) (stdout, stderr string, code int) {
	e.t.Helper()

	prev, err := os.Getwd()
	if err != nil {
		e.t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		e.t.Fatalf("chdir %s: %v", dir, err)
	}
	defer os.Chdir(prev)

	var out, errb bytes.Buffer
	oldOut, oldErr := ui.Out, ui.Err
	ui.Out, ui.Err = &out, &errb
	defer func() { ui.Out, ui.Err = oldOut, oldErr }()

	code = Main(args)
	return out.String(), errb.String(), code
}

// mustRun fails the test if the command does not exit 0.
func (e *env) mustRun(dir string, args ...string) string {
	e.t.Helper()
	stdout, stderr, code := e.run(dir, args...)
	if code != 0 {
		e.t.Fatalf("wsg %s: exit %d\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), code, stdout, stderr)
	}
	return stdout
}

// mustRunStderr is mustRun for commands whose interesting output is the human
// report on stderr.
func (e *env) mustRunStderr(dir string, args ...string) string {
	e.t.Helper()
	stdout, stderr, code := e.run(dir, args...)
	if code != 0 {
		e.t.Fatalf("wsg %s: exit %d\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), code, stdout, stderr)
	}
	return stderr
}

// wantCode asserts a command's exit code, returning stderr for message checks.
func (e *env) wantCode(want int, dir string, args ...string) string {
	e.t.Helper()
	stdout, stderr, code := e.run(dir, args...)
	if code != want {
		e.t.Fatalf("wsg %s: exit %d, want %d\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), code, want, stdout, stderr)
	}
	return stderr
}

// git runs git in dir and fails the test on error.
func (e *env) git(dir string, args ...string) string {
	e.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=wsg test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=wsg test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %s (in %s): %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// path joins a path inside the workspace.
func (e *env) path(parts ...string) string {
	return filepath.Join(append([]string{e.root}, parts...)...)
}

// write creates a file inside the workspace, making parent directories.
func (e *env) write(rel, content string) {
	e.t.Helper()
	p := e.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatalf("write %s: %v", rel, err)
	}
}

// exists reports whether a path inside the workspace exists.
func (e *env) exists(rel string) bool {
	_, err := os.Lstat(e.path(rel))
	return err == nil
}

// isSymlink reports whether a path inside the workspace is a symlink.
func (e *env) isSymlink(rel string) bool {
	st, err := os.Lstat(e.path(rel))
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

// read returns the contents of a file inside the workspace.
func (e *env) read(rel string) string {
	e.t.Helper()
	b, err := os.ReadFile(e.path(rel))
	if err != nil {
		e.t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// commitTo makes a commit on branch in the seed clone and pushes it, standing
// in for a teammate pushing work.
func (e *env) commitTo(branch, file, content string) {
	e.t.Helper()
	e.git(e.seed, "checkout", "-q", branch)
	if err := os.WriteFile(filepath.Join(e.seed, file), []byte(content), 0o644); err != nil {
		e.t.Fatalf("write in seed: %v", err)
	}
	e.git(e.seed, "add", "-A")
	e.git(e.seed, "commit", "-qm", "change "+file)
	e.git(e.seed, "push", "-q", "origin", branch)
}

// tempDir is t.TempDir() with symlinks resolved.
//
// Always use this rather than t.TempDir() directly when the path will be
// compared against something wsg printed. On macOS the temp root lives under
// /var, which is a symlink to /private/var, while wsg canonicalises paths on
// purpose — so the two forms disagree there and nowhere else.
func tempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// newEnv builds an upstream repo with the given extra branches and a wsg
// workspace initialised against it.
func newEnv(t *testing.T, branches ...string) *env {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	// Colour off, and no inherited shell hook: tests assert on plain text.
	ui.SetColor(false)
	t.Setenv(shell.EnvVar, "")

	base := tempDir(t)
	e := &env{
		t:      t,
		origin: filepath.Join(base, "origin.git"),
		seed:   filepath.Join(base, "seed"),
		root:   filepath.Join(base, "ws"),
	}

	e.git(base, "init", "-q", "--bare", "--initial-branch=main", e.origin)
	e.git(base, "init", "-q", "--initial-branch=main", e.seed)
	e.git(e.seed, "config", "user.email", "test@example.com")
	e.git(e.seed, "config", "user.name", "wsg test")
	if err := os.WriteFile(filepath.Join(e.seed, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatalf("seed README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(e.seed, ".gitignore"), []byte(".env\nlocal.txt\n"), 0o644); err != nil {
		t.Fatalf("seed gitignore: %v", err)
	}
	e.git(e.seed, "add", "-A")
	e.git(e.seed, "commit", "-qm", "initial")
	e.git(e.seed, "remote", "add", "origin", e.origin)
	e.git(e.seed, "push", "-q", "-u", "origin", "main")
	// Give the bare repo a real default branch, as a hosted remote would.
	e.git(e.origin, "symbolic-ref", "HEAD", "refs/heads/main")

	for _, b := range branches {
		e.git(e.seed, "checkout", "-q", "-b", b, "main")
		// Flatten slashes: a branch named feat/auth must not need a
		// feat/ directory to hold its marker file.
		marker := strings.ReplaceAll(b, "/", "-") + ".txt"
		if err := os.WriteFile(filepath.Join(e.seed, marker), []byte(b+"\n"), 0o644); err != nil {
			t.Fatalf("branch file: %v", err)
		}
		e.git(e.seed, "add", "-A")
		e.git(e.seed, "commit", "-qm", "work on "+b)
		e.git(e.seed, "push", "-q", "origin", b)
	}
	e.git(e.seed, "checkout", "-q", "main")

	if err := os.MkdirAll(e.root, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	e.mustRun(e.root, "init", e.origin, "--no-hooks")
	return e
}

// setConfig rewrites one top-level key in the workspace config.
func (e *env) setConfig(key, value string) {
	e.t.Helper()
	p := e.path(".wsg", "config.toml")
	b, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatalf("read config: %v", err)
	}
	var out []string
	replaced := false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), key) && strings.Contains(line, "=") {
			out = append(out, key+" = "+value)
			replaced = true
			continue
		}
		out = append(out, line)
	}
	if !replaced {
		e.t.Fatalf("key %q not found in config", key)
	}
	if err := os.WriteFile(p, []byte(strings.Join(out, "\n")), 0o644); err != nil {
		e.t.Fatalf("write config: %v", err)
	}
}
