// Package shell implements the directory-switching hook.
//
// A child process cannot change its parent's working directory, so `wsg switch`
// cannot move the user's shell on its own. The hook exports WSG_CD_FILE to a
// temporary file; wsg writes the destination there; the shell function reads it
// and cds. Routing the path through a file rather than stdout keeps stdout free
// for --json and `wsg path`.
package shell

import (
	"os"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// EnvVar names the file wsg writes its destination directory to.
const EnvVar = "WSG_CD_FILE"

// HookInstalled reports whether the shell function is in place for this call.
func HookInstalled() bool { return os.Getenv(EnvVar) != "" }

// RequestCD asks the calling shell to move to dir. It is a no-op when the hook
// is not installed — every command still does its real work, the user just
// stays where they are.
func RequestCD(dir string) {
	path := os.Getenv(EnvVar)
	if path == "" {
		return
	}
	// Failure here is not worth interrupting a successful command over.
	_ = os.WriteFile(path, []byte(dir), 0o600)
}

// HintIfMissing tells the user once why they were not moved, and how to fix it.
func HintIfMissing(dir string) {
	if HookInstalled() {
		return
	}
	ui.Hintf("shell hook not installed — you are still in the old folder")
	ui.Hintf("cd %s", dir)
	ui.Hintf(`add it with: echo 'eval "$(wsg shell-init zsh)"' >> ~/.zshrc`)
}

// Script returns the hook source for the named shell.
func Script(name string) (string, error) {
	switch name {
	case "bash", "zsh", "ksh":
		return posixHook, nil
	case "fish":
		return fishHook, nil
	default:
		return "", wsgerr.Misusef("unsupported shell %q", name).
			WithHint("supported: bash, zsh, fish")
	}
}

// Shells lists the shells shell-init understands, for help text.
func Shells() string { return "bash|zsh|fish" }

// posixHook works unmodified in bash, zsh and ksh. `local` is not POSIX, but
// every shell that reaches this branch supports it.
//
// The change of directory goes through `builtin cd` rather than plain `cd`.
// Directory jumpers — zoxide, autojump, z — replace `cd` with an alias or
// function that treats its argument as a search query, so a plain `cd` to an
// absolute path fails with "no match found" and the user is silently left
// where they were.
const posixHook = `# wsg shell integration. Regenerate with: wsg shell-init zsh
wsg() {
  local _wsg_file _wsg_rc
  _wsg_file="$(mktemp "${TMPDIR:-/tmp}/wsg-cd.XXXXXX" 2>/dev/null)" || {
    command wsg "$@"
    return $?
  }
  WSG_CD_FILE="$_wsg_file" command wsg "$@"
  _wsg_rc=$?
  if [ -s "$_wsg_file" ]; then
    builtin cd -- "$(cat "$_wsg_file")" || _wsg_rc=$?
  fi
  rm -f "$_wsg_file"
  return $_wsg_rc
}
`

// fishHook uses `set -lx` for the exported variable rather than a command
// prefix, which fish only grew in 3.1.
const fishHook = `# wsg shell integration. Regenerate with: wsg shell-init fish
function wsg --description "wsg with directory switching"
    set -l __wsg_tmp /tmp
    if set -q TMPDIR; and test -n "$TMPDIR"
        set __wsg_tmp $TMPDIR
    end
    set -l __wsg_file (mktemp "$__wsg_tmp/wsg-cd.XXXXXX" 2>/dev/null)
    if test -z "$__wsg_file"
        command wsg $argv
        return $status
    end
    set -lx WSG_CD_FILE "$__wsg_file"
    command wsg $argv
    set -l __wsg_rc $status
    if test -s "$__wsg_file"
        builtin cd (cat "$__wsg_file")
    end
    rm -f "$__wsg_file"
    return $__wsg_rc
end
`

// Detect guesses the user's shell from $SHELL, for a friendlier error message.
func Detect() string {
	sh := os.Getenv("SHELL")
	for _, known := range []string{"fish", "zsh", "bash"} {
		if len(sh) >= len(known) && sh[len(sh)-len(known):] == known {
			return known
		}
	}
	return "zsh"
}
