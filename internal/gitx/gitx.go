// Package gitx is a thin wrapper over the git binary.
//
// wsg shells out to real git rather than using a pure-Go implementation so that
// credential helpers, SSH agents, LFS filters and worktree bookkeeping all
// behave exactly as they do when the user runs git themselves.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// Error carries a failed git invocation's stderr and exit status.
type Error struct {
	Args   []string
	Dir    string
	Stderr string
	Code   int
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("git %s: %s", strings.Join(e.Args, " "), msg)
}

func (e *Error) Unwrap() error { return e.Err }

// Stderr returns the trimmed stderr of a failed invocation.
func Stderr(err error) string {
	var ge *Error
	if errors.As(err, &ge) {
		return strings.TrimSpace(ge.Stderr)
	}
	return ""
}

func command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	// Deterministic output regardless of the user's locale and pager settings.
	cmd.Env = append(os.Environ(),
		"LC_ALL=C",
		"GIT_PAGER=cat",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
	)
	return cmd
}

func wrap(cmd *exec.Cmd, dir string, args []string, stderr string, err error) error {
	code := -1
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	return &Error{Args: args, Dir: dir, Stderr: stderr, Code: code, Err: err}
}

// Run executes git in dir and returns trimmed stdout.
func Run(dir string, args ...string) (string, error) {
	cmd := command(dir, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", wrap(cmd, dir, args, errb.String(), err)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// Quiet executes git in dir, discarding stdout.
func Quiet(dir string, args ...string) error {
	_, err := Run(dir, args...)
	return err
}

// OK reports whether git exited zero, discarding all output. Used for
// existence probes where the failure mode carries no information.
func OK(dir string, args ...string) bool {
	return Quiet(dir, args...) == nil
}

// Stream executes git with stdout and stderr connected to the given writers,
// for long-running operations whose progress the user should see. git suppresses
// its progress meter by itself when the destination is not a terminal.
func Stream(dir string, stdout, stderr io.Writer, args ...string) error {
	cmd := command(dir, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return wrap(cmd, dir, args, "", err)
	}
	return nil
}

// Lines runs git and splits trimmed stdout into non-empty lines.
func Lines(dir string, args ...string) ([]string, error) {
	out, err := Run(dir, args...)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// NulLines runs git and splits stdout on NUL, for commands invoked with -z.
func NulLines(dir string, args ...string) ([]string, error) {
	out, err := Run(dir, args...)
	if err != nil {
		return nil, err
	}
	var res []string
	for _, s := range strings.Split(out, "\x00") {
		if s != "" {
			res = append(res, s)
		}
	}
	return res, nil
}

// Available reports whether a git binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// RevParse resolves a revision to a full object id.
func RevParse(dir, rev string) (string, error) {
	return Run(dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
}

// HasRef reports whether the given fully-qualified ref exists.
func HasRef(dir, ref string) bool {
	return OK(dir, "show-ref", "--verify", "--quiet", ref)
}

// LocalBranchExists reports whether refs/heads/<branch> exists.
func LocalBranchExists(dir, branch string) bool {
	return HasRef(dir, "refs/heads/"+branch)
}

// RemoteBranchExists reports whether refs/remotes/<remote>/<branch> exists
// locally — that is, whether the last fetch saw it.
func RemoteBranchExists(dir, remote, branch string) bool {
	return HasRef(dir, "refs/remotes/"+remote+"/"+branch)
}

// Upstream returns the configured upstream ref for branch in short form
// (e.g. "origin/main"), or "" if the branch has no upstream.
func Upstream(dir, branch string) string {
	out, err := Run(dir, "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+branch)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// AheadBehind counts commits on each side of base..head. It returns how many
// commits head is ahead of base and how many it is behind.
func AheadBehind(dir, base, head string) (ahead, behind int, err error) {
	out, err := Run(dir, "rev-list", "--left-right", "--count", base+"..."+head)
	if err != nil {
		return 0, 0, err
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, fmt.Errorf("unexpected rev-list output %q", out)
	}
	// Left side is base-only (we are behind by that many); right is head-only.
	behind, err = strconv.Atoi(f[0])
	if err != nil {
		return 0, 0, err
	}
	ahead, err = strconv.Atoi(f[1])
	if err != nil {
		return 0, 0, err
	}
	return ahead, behind, nil
}

// CountCommits returns the number of commits reachable from head but not base.
func CountCommits(dir, base, head string) (int, error) {
	out, err := Run(dir, "rev-list", "--count", base+".."+head)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// RemoteHeads queries a remote's branches and the one its HEAD points at,
// without transferring any objects. Used at init time to validate the URL and
// discover the default branch before anything is written to disk.
//
// head is empty when the remote's HEAD is unborn or points at a branch that no
// longer exists — a stale bare repository, typically. Callers should fall back
// to branches in that case rather than treating it as an error.
func RemoteHeads(url string) (head string, branches []string, err error) {
	out, err := Run("", "ls-remote", "--symref", url, "refs/heads/*", "HEAD")
	if err != nil {
		return "", nil, err
	}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		// "ref: refs/heads/main\tHEAD" for the symref, otherwise
		// "<sha>\trefs/heads/main".
		if rest, ok := strings.CutPrefix(line, "ref: "); ok {
			target, name, _ := strings.Cut(rest, "\t")
			if strings.TrimSpace(name) == "HEAD" {
				head = strings.TrimPrefix(strings.TrimSpace(target), "refs/heads/")
			}
			continue
		}
		_, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if b, ok := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/"); ok {
			branches = append(branches, b)
		}
	}
	// A HEAD pointing at a branch nobody pushed is not a usable default.
	if head != "" && !contains(branches, head) {
		head = ""
	}
	return head, branches, nil
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// DefaultBranch picks the branch a workspace should use as its base, given what
// RemoteHeads reported. It returns "" when the remote has no branches at all.
func DefaultBranch(head string, branches []string) string {
	if head != "" {
		return head
	}
	for _, common := range []string{"main", "master", "trunk", "develop"} {
		if contains(branches, common) {
			return common
		}
	}
	if len(branches) > 0 {
		sorted := append([]string(nil), branches...)
		sort.Strings(sorted)
		return sorted[0]
	}
	return ""
}
