package cli

import (
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/logo"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// A bare `wsg` is a greeting, not a usage error: it exits 0 and puts the
// welcome screen on stdout.
func TestBareWsgPrintsSplashAndExitsZero(t *testing.T) {
	e := newEnv(t)

	stdout, stderr, code := e.run(e.path("main"))
	if code != wsgerr.OK {
		t.Fatalf("exit %d, want 0\n%s", code, stderr)
	}
	if stdout == "" {
		t.Fatal("splash produced no stdout")
	}
	if stderr != "" {
		t.Errorf("splash wrote to stderr: %q", stderr)
	}
	for _, want := range []string{"one folder per branch", "init", "switch", "sync", "--help"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("splash is missing %q:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stdout, wordmark[2]) {
		t.Error("wordmark missing from the splash")
	}
	// The logo is drawn from the embedded image, so its exact rows are not
	// hard-coded here — but they must actually appear.
	art := logo.Render(logoCols)
	if len(art) == 0 {
		t.Fatal("logo rendered nothing")
	}
	if !strings.Contains(stdout, art[len(art)/2]) {
		t.Error("logo artwork missing from the splash")
	}
}

// The logo sits to the left of the text, so a ragged row would skew every line
// of the header. Braille pads short rows with U+2800 to keep the block square.
func TestSplashBlocksAreRectangular(t *testing.T) {
	for name, block := range map[string][]string{
		"logo":     logo.Render(logoCols),
		"wordmark": wordmark,
	} {
		if len(block) == 0 {
			t.Fatalf("%s is empty", name)
		}
		want := ui.Width(block[0])
		for i, line := range block {
			if got := ui.Width(line); got != want {
				t.Errorf("%s row %d is %d wide, row 0 is %d wide:\n%q", name, i, got, want, line)
			}
		}
	}
	if got := ui.Width(logo.Render(logoCols)[0]); got != logoCols {
		t.Errorf("logo rendered %d columns, want %d", got, logoCols)
	}
}

// The splash has to fit a standard terminal without wrapping, which would
// scramble the side-by-side layout entirely.
func TestSplashFitsEightyColumns(t *testing.T) {
	e := newEnv(t)
	stdout, _, _ := e.run(e.path("main"))

	for i, line := range strings.Split(stdout, "\n") {
		if w := ui.Width(line); w > 80 {
			t.Errorf("line %d is %d columns wide, over the 80 budget:\n%s", i, w, line)
		}
	}
}

func TestSplashShowsWorkspaceContext(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.write("feat-auth/scratch.txt", "wip\n")

	stdout, _, code := e.run(e.path("feat-auth"))
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"2 worktrees", "on feat-auth", "1 changed"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("context line is missing %q:\n%s", want, stdout)
		}
	}
}

func TestSplashOutsideWorkspaceSuggestsInit(t *testing.T) {
	e := newEnv(t)

	stdout, _, code := e.run(t.TempDir())
	if code != wsgerr.OK {
		t.Fatalf("splash outside a workspace exited %d, want 0", code)
	}
	if !strings.Contains(stdout, "no workspace here") {
		t.Errorf("expected a get-started hint:\n%s", stdout)
	}
	if !strings.Contains(stdout, "wsg init") {
		t.Errorf("hint should name the command that fixes it:\n%s", stdout)
	}
}

// A workspace whose folders were all removed must still render a splash rather
// than an error — it is a welcome screen, not a status check.
func TestSplashSurvivesEmptyWorkspace(t *testing.T) {
	e := newEnv(t)
	// Point the base elsewhere so the only folder can be removed.
	e.setConfig("base", `"nothing"`)
	e.mustRun(e.root, "delete", "main", "--force")

	stdout, _, code := e.run(e.root)
	if code != wsgerr.OK {
		t.Fatalf("exit %d, want 0", code)
	}
	if !strings.Contains(stdout, "one folder per branch") {
		t.Errorf("splash did not render:\n%s", stdout)
	}
}

func TestSplashHasNoEscapeCodesWhenColorDisabled(t *testing.T) {
	e := newEnv(t) // newEnv sets colour off
	stdout, _, _ := e.run(e.path("main"))
	if strings.Contains(stdout, "\x1b") {
		t.Error("splash emitted ANSI escapes with colour disabled")
	}
	for i, line := range strings.Split(strings.TrimRight(stdout, "\n"), "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("line %d has trailing whitespace: %q", i, line)
		}
	}
}
