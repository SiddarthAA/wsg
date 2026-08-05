package cli

import (
	"fmt"

	"github.com/SiddarthAA/wsg/internal/shell"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const usageShellInit = `usage: wsg shell-init <bash|zsh|fish>

Prints the shell function that lets 'wsg switch' move you. Eval it in your rc
file:

  echo 'eval "$(wsg shell-init zsh)"'  >> ~/.zshrc
  echo 'eval "$(wsg shell-init bash)"' >> ~/.bashrc
  echo 'wsg shell-init fish | source'  >> ~/.config/fish/config.fish

Without it everything still works — you just do not get moved.
`

func cmdShellInit(args []string) error {
	fs := flagSet("shell-init")
	pos, err := parse(fs, args, noFlags)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return wsgerr.Misusef("shell-init takes exactly one shell name (%s)", shell.Shells()).
			WithHint("you appear to use %s: wsg shell-init %s", shell.Detect(), shell.Detect())
	}
	script, err := shell.Script(pos[0])
	if err != nil {
		return err
	}
	// stdout, because the entire point is that this gets eval'd.
	fmt.Fprint(ui.Out, script)
	return nil
}
