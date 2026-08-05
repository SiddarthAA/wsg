package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

func TestShellInitEmitsHookOnStdout(t *testing.T) {
	e := newEnv(t)

	for _, sh := range []string{"bash", "zsh", "fish"} {
		stdout, stderr, code := e.run(e.path("main"), "shell-init", sh)
		if code != 0 {
			t.Fatalf("shell-init %s: exit %d", sh, code)
		}
		if stderr != "" {
			t.Errorf("shell-init %s wrote to stderr, which would break eval: %q", sh, stderr)
		}
		if !strings.Contains(stdout, "WSG_CD_FILE") {
			t.Errorf("shell-init %s does not set WSG_CD_FILE:\n%s", sh, stdout)
		}
		if !strings.Contains(stdout, "command wsg") {
			t.Errorf("shell-init %s does not call through to the binary:\n%s", sh, stdout)
		}
	}
}

func TestShellInitRejectsUnknownShell(t *testing.T) {
	e := newEnv(t)
	stderr := e.wantCode(wsgerr.Misuse, e.path("main"), "shell-init", "csh")
	if !strings.Contains(stderr, "bash, zsh, fish") {
		t.Errorf("error should list the supported shells: %s", stderr)
	}
}

// shell-init must work without a workspace: it is run from an rc file, long
// before the user is standing anywhere in particular.
func TestShellInitWorksOutsideWorkspace(t *testing.T) {
	e := newEnv(t)
	e.wantCode(wsgerr.OK, t.TempDir(), "shell-init", "bash")
}

// The emitted hooks must actually parse in the shells they target.
func TestEmittedHooksAreSyntacticallyValid(t *testing.T) {
	e := newEnv(t)

	for _, tc := range []struct{ shell, check string }{
		{"bash", "bash"},
		{"zsh", "zsh"},
		{"fish", "fish"},
	} {
		bin, err := exec.LookPath(tc.check)
		if err != nil {
			t.Logf("%s not installed, skipping syntax check", tc.shell)
			continue
		}
		stdout, _, code := e.run(e.path("main"), "shell-init", tc.shell)
		if code != 0 {
			t.Fatalf("shell-init %s: exit %d", tc.shell, code)
		}

		script := filepath.Join(t.TempDir(), "hook")
		if err := os.WriteFile(script, []byte(stdout), 0o644); err != nil {
			t.Fatal(err)
		}

		// -n parses without executing in bash/zsh; fish spells it --no-execute.
		flag := "-n"
		if tc.shell == "fish" {
			flag = "--no-execute"
		}
		if out, err := exec.Command(bin, flag, script).CombinedOutput(); err != nil {
			t.Errorf("%s hook is not valid %s: %v\n%s", tc.shell, tc.shell, err, out)
		}
	}
}
