// Package cli wires argument parsing to the workspace operations and maps
// every outcome onto wsg's documented exit codes.
package cli

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/workspace"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// version is overridden at build time with -ldflags "-X ...cli.version=v1.2.3".
var version = ""

type command struct {
	name    string
	summary string
	usage   string
	run     func(args []string) error
}

func commands() []command {
	return []command{
		{"init", "set up a workspace in the current directory", usageInit, cmdInit},
		{"add", "clone the repository into a bare workspace", usageAdd, cmdAdd},
		{"switch", "go to a branch; -c to create one", usageSwitch, cmdSwitch},
		{"ls", "list every worktree with its status", usageLs, cmdLs},
		{"what", "where am I: repo, folder, branch, state", usageWhat, cmdWhat},
		{"pr", "give a pull request its own folder", usagePR, cmdPR},
		{"path", "print a branch's folder path and nothing else", usagePath, cmdPath},
		{"fetch", "download refs from origin, changing no files", usageFetch, cmdFetch},
		{"pull", "fast-forward folders with what has been fetched", usagePull, cmdPull},
		{"sync", "fetch, fast-forward every folder, prune stale ones", usageSync, cmdSync},
		{"delete", "remove a folder and its local branch", usageDelete, cmdDelete},
		{"shell-init", "print the shell hook that lets switch move you", usageShellInit, cmdShellInit},
	}
}

// Main runs wsg and returns the process exit code.
func Main(args []string) int {
	// A bare `wsg` is a greeting, not a mistake: it prints the welcome
	// screen on stdout and exits zero.
	if len(args) == 0 {
		return fail(splash())
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(ui.Out)
		return wsgerr.OK
	case "-V", "--version", "version":
		fmt.Fprintln(ui.Out, versionString())
		return wsgerr.OK
	}

	if !gitx.Available() {
		return fail(wsgerr.Errorf("git not found on PATH").
			WithHint("wsg drives the real git binary; install git and try again"))
	}

	name := args[0]
	for _, c := range commands() {
		if c.name != name {
			continue
		}
		if wantsHelp(args[1:]) {
			fmt.Fprint(ui.Out, c.usage)
			return wsgerr.OK
		}
		return fail(c.run(args[1:]))
	}

	err := wsgerr.Misusef("unknown command %q", name)
	if s := suggest(name); s != "" {
		err = err.WithHint("did you mean 'wsg %s'?", s)
	} else {
		err = err.WithHint("run 'wsg --help' for the command list")
	}
	return fail(err)
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

// suggest finds a command within one edit of what the user typed.
func suggest(typo string) string {
	best, bestDist := "", 3
	for _, c := range commands() {
		if d := editDistance(typo, c.name); d < bestDist {
			best, bestDist = c.name, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(min(cur[j-1]+1, prev[j]+1), prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// quietExit carries an exit code without printing anything, for commands whose
// own report has already explained the outcome.
func quietExit(code int) error { return &wsgerr.Error{Code: code} }

// fail reports err to the user and converts it to an exit code.
func fail(err error) int {
	if err == nil {
		return wsgerr.OK
	}
	var e *wsgerr.Error
	if wsgerr.As(err, &e) {
		if e.Msg != "" {
			ui.Errorf("%s", e.Msg)
		}
		if e.Hint != "" {
			ui.Hintf("%s", e.Hint)
		}
		return e.Code
	}
	ui.Errorf("%v", err)
	return wsgerr.General
}

// open loads the workspace containing the current directory.
func open() (*workspace.Workspace, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, wsgerr.Errorf("reading working directory: %v", err)
	}
	return workspace.Open(cwd)
}

// openLocked loads the workspace and takes the mutating-command lock. The
// caller must defer Unlock.
func openLocked() (*workspace.Workspace, error) {
	w, err := open()
	if err != nil {
		return nil, err
	}
	if err := w.Lock(); err != nil {
		return nil, err
	}
	return w, nil
}

func versionString() string { return "wsg " + versionShort() }

// versionShort is the bare version, without the program name.
//
// A build straight from a checkout has no tag, so the module system synthesises
// a pseudo-version like v0.0.0-20260805074945-a0eaad926209+dirty. That is
// accurate and unreadable, so it is reduced to "dev (a0eaad9)" — the only part
// anyone actually wants from it.
func versionShort() string {
	if version != "" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}

	// Building from a checkout stamps the VCS state directly, which is the
	// only source that knows whether the tree was dirty.
	if rev := buildSetting(bi, "vcs.revision"); rev != "" {
		return "dev (" + shortRev(rev) + dirtySuffix(bi) + ")"
	}

	v := bi.Main.Version
	if v == "" || v == "(devel)" {
		return "dev"
	}
	// `go install pkg@version` stamps no VCS info at all, but an untagged
	// module carries its commit in the trailing field of the pseudo-version
	// the module system synthesised for it.
	if rev, ok := pseudoRevision(v); ok {
		return "dev (" + rev + ")"
	}
	return v
}

func shortRev(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}

func dirtySuffix(bi *debug.BuildInfo) string {
	if buildSetting(bi, "vcs.modified") == "true" {
		return ", dirty"
	}
	return ""
}

// pseudoRevision pulls the commit out of a pseudo-version such as
// v0.0.0-20260806134336-3e60315f8e99. The commit is always the final
// dash-separated field and always twelve hex digits, in every pseudo-version
// form the module system produces.
func pseudoRevision(v string) (string, bool) {
	i := strings.LastIndexByte(v, '-')
	if i < 0 {
		return "", false
	}
	last := v[i+1:]
	if len(last) != 12 {
		return "", false
	}
	for _, r := range last {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", false
		}
	}
	return last[:7], true
}

func buildSetting(bi *debug.BuildInfo, key string) string {
	for _, s := range bi.Settings {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}

func printUsage(w io.Writer) {
	var b strings.Builder
	b.WriteString("wsg — one folder per branch\n\n")
	b.WriteString("usage: wsg <command> [args]\n\n")
	for _, c := range commands() {
		b.WriteString(fmt.Sprintf("  %-11s %s\n", c.name, c.summary))
	}
	b.WriteString("\nrun 'wsg <command> --help' for details.\n")
	b.WriteString("\nexit codes: 0 ok · 1 error · 2 misuse · 3 blocked · 4 diverged · 5 not a workspace\n")
	fmt.Fprint(w, b.String())
}
