package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/shell"
)

// Deleting a folder with rm -rf must never leave switch reporting success and
// sending the shell somewhere that does not exist.
//
// wsg used to learn a folder was gone only from git's `prunable` annotation in
// worktree --porcelain, which older git does not emit at all. Whether a folder
// exists is a filesystem fact, so it is checked directly.
func TestSwitchRecreatesHandDeletedFolder(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "spike", "--no-hooks")
	e.write("spike/work.txt", "wip\n")
	e.git(e.path("spike"), "add", "-A")
	e.git(e.path("spike"), "commit", "-qm", "spike work")
	want := e.git(e.path("spike"), "rev-parse", "HEAD")

	if err := os.RemoveAll(e.path("spike")); err != nil {
		t.Fatal(err)
	}

	cdFile := t.TempDir() + "/cd"
	t.Setenv(shell.EnvVar, cdFile)
	e.mustRun(e.path("main"), "switch", "spike", "--no-hooks")

	// Whatever the shell was told to enter must actually be there.
	target, err := os.ReadFile(cdFile)
	if err != nil {
		t.Fatalf("hook file not written: %v", err)
	}
	if st, err := os.Stat(string(target)); err != nil || !st.IsDir() {
		t.Fatalf("switch pointed the shell at %q, which is not a directory", target)
	}
	// And the branch's commits survived the round trip.
	if got := e.git(string(target), "rev-parse", "HEAD"); got != want {
		t.Errorf("recreated folder is at %s, want %s", got, want)
	}
	if !e.exists("spike/work.txt") {
		t.Error("committed work did not come back with the folder")
	}
}

// A folder that is gone is reported as missing, whatever git says about it.
func TestLsReportsHandDeletedFolderAsMissing(t *testing.T) {
	e := newEnv(t)
	e.mustRun(e.path("main"), "switch", "-c", "spike", "--no-hooks")
	if err := os.RemoveAll(e.path("spike")); err != nil {
		t.Fatal(err)
	}

	stderr := e.mustRunStderr(e.path("main"), "ls")
	if !strings.Contains(stderr, "missing") {
		t.Errorf("expected the deleted folder to read as missing:\n%s", stderr)
	}
	if strings.Contains(stderr, "unreadable") {
		t.Errorf("deleted folder reported as unreadable rather than missing:\n%s", stderr)
	}
}
