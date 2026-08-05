package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/workspace"
)

// TestMain lets the test binary re-exec itself as wsg. Concurrency is a
// documented guarantee ("mutating commands take a lock"), and the lock is a
// file lock — so proving it works needs genuinely separate processes, not
// goroutines that might share an open file description.
func TestMain(m *testing.M) {
	if os.Getenv("WSG_TEST_SUBPROCESS") != "" {
		os.Exit(Main(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// wsgProcess runs wsg as a real child process in dir.
func (e *env) wsgProcess(dir string, args ...string) (string, int) {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "WSG_TEST_SUBPROCESS=1", "NO_COLOR=1", shell.EnvVar+"=")
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatalf("running wsg %s: %v", strings.Join(args, " "), err)
	}
	return string(out), code
}

// Several agents pointed at one workspace will fire switch at the same moment.
// Every branch must end up with its own folder — no lost creations, no
// half-written worktree metadata.
func TestConcurrentSwitchesAllSucceed(t *testing.T) {
	e := newEnv(t)

	const n = 6
	var wg sync.WaitGroup
	results := make([]int, n)
	outputs := make([]string, n)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outputs[i], results[i] = e.wsgProcess(e.path("main"),
				"switch", "-c", fmt.Sprintf("branch-%d", i), "--no-hooks")
		}(i)
	}
	wg.Wait()

	for i := 0; i < n; i++ {
		if results[i] != 0 {
			t.Errorf("concurrent switch %d exited %d:\n%s", i, results[i], outputs[i])
		}
		if !e.exists(fmt.Sprintf("branch-%d", i)) {
			t.Errorf("folder branch-%d was not created", i)
		}
	}

	// git's own view must agree: n new worktrees plus the base.
	list := e.git(e.path(".wsg", "repo.git"), "worktree", "list", "--porcelain")
	if got := strings.Count(list, "\nbranch refs/heads/"); got != n+1 {
		t.Errorf("git reports %d branch worktrees, want %d\n%s", got, n+1, list)
	}
}

// Read-only commands do not take the lock, so they stay responsive while a
// mutating command is running.
func TestReadOnlyCommandsDoNotBlock(t *testing.T) {
	e := newEnv(t)

	w, err := workspace.Open(e.path("main"))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Lock(); err != nil {
		t.Fatal(err)
	}
	defer w.Unlock()

	done := make(chan int, 2)
	go func() {
		_, code := e.wsgProcess(e.path("main"), "ls")
		done <- code
	}()
	go func() {
		_, code := e.wsgProcess(e.path("main"), "path", "main")
		done <- code
	}()

	for i := 0; i < 2; i++ {
		if code := <-done; code != 0 {
			t.Errorf("read-only command blocked or failed while the lock was held: exit %d", code)
		}
	}
}
