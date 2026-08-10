package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

func TestWhatInsideAFolder(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.write("feat-auth/wip.txt", "x\n")

	stderr := e.mustRunStderr(e.path("feat-auth"), "what")
	for _, want := range []string{
		e.origin,      // which repository
		"feat-auth",   // which folder
		"feat/auth",   // which branch
		"1 changed",   // how it stands
		"2 worktrees", // the workspace around it
		"base main",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("card is missing %q:\n%s", want, stderr)
		}
	}
}

// Standing at the root is a valid answer to "where am I", not an error.
func TestWhatAtTheWorkspaceRoot(t *testing.T) {
	e := newEnv(t)

	stderr := e.mustRunStderr(e.root, "what")
	if !strings.Contains(stderr, "not in a folder") {
		t.Errorf("should say you are at the root:\n%s", stderr)
	}
	if !strings.Contains(stderr, "wsg switch") {
		t.Errorf("should point at how to enter a folder:\n%s", stderr)
	}
	// The workspace summary is still useful there.
	if !strings.Contains(stderr, "base main") {
		t.Errorf("workspace summary should still appear:\n%s", stderr)
	}
}

func TestWhatOutsideAWorkspace(t *testing.T) {
	e := newEnv(t)
	e.wantCode(wsgerr.NotWorkspace, tempDir(t), "what")
}

// The state line spells out what switch abbreviates, naming the upstream.
func TestWhatSpellsOutState(t *testing.T) {
	e := newEnv(t)

	e.mustRun(e.path("main"), "switch", "-c", "solo", "--no-hooks")
	if s := e.mustRunStderr(e.path("solo"), "what"); !strings.Contains(s, "no upstream") {
		t.Errorf("a never-pushed branch should say so:\n%s", s)
	}
	if s := e.mustRunStderr(e.path("main"), "what"); !strings.Contains(s, "up to date with origin/main") {
		t.Errorf("an in-sync branch should name its upstream:\n%s", s)
	}

	e.commitTo("main", "new.txt", "new\n")
	e.mustRun(e.path("main"), "fetch")
	if s := e.mustRunStderr(e.path("main"), "what"); !strings.Contains(s, "behind origin/main") {
		t.Errorf("a behind branch should name what it is behind:\n%s", s)
	}
}

func TestWhatJSON(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")

	stdout, stderr, code := e.run(e.path("feat-auth"), "what", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if stderr != "" {
		t.Errorf("--json should put nothing on stderr: %q", stderr)
	}
	var got struct {
		Workspace string `json:"workspace"`
		Root      string `json:"root"`
		Base      string `json:"base"`
		Worktrees int    `json:"worktrees"`
		InFolder  bool   `json:"in_folder"`
		Dir       string `json:"dir"`
		Branch    string `json:"branch"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not valid json: %v\n%s", err, stdout)
	}
	if !got.InFolder || got.Dir != "feat-auth" || got.Branch != "feat/auth" {
		t.Errorf("wrong position reported: %+v", got)
	}
	if got.Base != "main" || got.Worktrees != 2 || got.Root != e.root {
		t.Errorf("wrong workspace reported: %+v", got)
	}

	// At the root, in_folder is false and the folder fields are absent.
	stdout, _, _ = e.run(e.root, "what", "--json")
	var atRoot map[string]any
	if err := json.Unmarshal([]byte(stdout), &atRoot); err != nil {
		t.Fatal(err)
	}
	if atRoot["in_folder"] != false {
		t.Errorf("in_folder should be false at the root: %v", atRoot["in_folder"])
	}
	if _, ok := atRoot["dir"]; ok {
		t.Errorf("dir should be omitted at the root: %v", atRoot["dir"])
	}
}
