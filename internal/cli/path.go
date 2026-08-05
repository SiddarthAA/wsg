package cli

import (
	"fmt"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usagePath = `usage: wsg path <branch>

Prints the folder path for a branch and nothing else, on stdout. For scripts
and agents, which do not have the shell hook.

  cd $(wsg path feat-auth)
  claude --cwd "$(wsg path fix-login)"
`

func cmdPath(args []string) error {
	fs := flagSet("path")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return wsgerr.Misusef("path takes exactly one branch name")
	}
	branch := pos[0]

	// Read-only: no lock, so this stays instant while a switch installs
	// dependencies in another folder.
	w, err := open()
	if err != nil {
		return err
	}
	t, ok := w.TreeFor(branch)
	if !ok {
		return wsgerr.Errorf("no folder for branch %s", branch).
			WithHint("create it with: wsg switch %s", branch)
	}
	if t.Prunable {
		return wsgerr.Errorf("the folder for %s is missing from disk", branch).
			WithHint("run 'wsg clean --yes' to clear it, then 'wsg switch %s' to recreate it", branch)
	}
	fmt.Fprintln(ui.Out, t.Path)
	return nil
}
