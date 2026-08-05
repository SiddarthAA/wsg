package cli

import (
	"flag"
	"io"
	"strings"

	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// split separates flags from positional arguments so that flags may appear
// anywhere on the line. Go's flag package stops at the first non-flag argument,
// which would make `wsg switch -c foo --no-hooks` silently treat --no-hooks as
// a branch name.
//
// valued names the long-form flags that consume the following argument.
// Everything after a bare "--" is positional.
func split(args []string, valued map[string]bool) (flags, pos []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return flags, append(pos, args[i+1:]...), nil
		case a == "-" || !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		default:
			name, _, hasEq := strings.Cut(strings.TrimLeft(a, "-"), "=")
			flags = append(flags, a)
			if valued[name] && !hasEq {
				if i+1 >= len(args) {
					return nil, nil, wsgerr.Misusef("flag -%s needs a value", name)
				}
				i++
				flags = append(flags, args[i])
			}
		}
	}
	return flags, pos, nil
}

// flagSet builds a FlagSet that reports errors through wsgerr rather than
// printing its own usage and calling os.Exit, so misuse reliably exits 2.
func flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// parse splits args, feeds the flags to fs, and returns the positionals.
func parse(fs *flag.FlagSet, args []string, valued map[string]bool) ([]string, error) {
	flags, pos, err := split(args, valued)
	if err != nil {
		return nil, err
	}
	if err := fs.Parse(flags); err != nil {
		return nil, wsgerr.Misusef("%v", err).WithHint("see: wsg %s --help", fs.Name())
	}
	return pos, nil
}

// noFlags is the empty valued-flag set, for commands with only boolean flags.
var noFlags = map[string]bool{}
