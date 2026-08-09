package cli

import (
	"strings"
	"testing"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// Reporting success and then an error for one event reads as two things
// happening. A failed setup gets one story.
func TestFailedSetupDoesNotAlsoClaimSuccess(t *testing.T) {
	e := newEnv(t)
	e.setConfig("post_create", `["exit 1"]`)

	stderr := e.wantCode(wsgerr.General, e.path("main"), "switch", "-c", "halfdone")
	if strings.Contains(stderr, ui.SymOK+" halfdone") {
		t.Errorf("claimed success alongside a failure:\n%s", stderr)
	}
	if !strings.Contains(stderr, "halfdone/ was kept") {
		t.Errorf("should say the folder survived, and name it:\n%s", stderr)
	}
	if !e.exists("halfdone") {
		t.Error("folder was not kept")
	}
}

// The result line carries the state you would otherwise run `wsg ls` for.
func TestSwitchReportsFolderState(t *testing.T) {
	e := newEnv(t, "feat/auth")
	e.mustRun(e.path("main"), "switch", "feat/auth", "--no-hooks")
	e.write("feat-auth/wip.txt", "x\n")

	stderr := e.mustRunStderr(e.path("main"), "switch", "feat/auth")
	if !strings.Contains(stderr, "1 changed") {
		t.Errorf("result line should report the dirty count:\n%s", stderr)
	}
}
