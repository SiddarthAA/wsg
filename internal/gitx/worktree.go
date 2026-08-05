package gitx

import (
	"strings"
)

// Worktree is one record from `git worktree list --porcelain`.
type Worktree struct {
	Path      string // absolute path to the checkout
	Head      string // commit id, empty for a bare repo
	Branch    string // short branch name, empty when detached or bare
	Bare      bool
	Detached  bool
	Locked    bool
	LockNote  string
	Prunable  bool
	PruneNote string
}

// ListWorktrees parses `git worktree list --porcelain` run against the given
// git directory. The bare repository itself is included in the result; callers
// that only care about checkouts should skip entries with Bare set.
func ListWorktrees(gitDir string) ([]Worktree, error) {
	out, err := Run(gitDir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var (
		res []Worktree
		cur *Worktree
	)
	flush := func() {
		if cur != nil && cur.Path != "" {
			res = append(res, *cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			flush()
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "worktree":
			flush()
			cur = &Worktree{Path: val}
		case "HEAD":
			if cur != nil {
				cur.Head = val
			}
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(val, "refs/heads/")
			}
		case "bare":
			if cur != nil {
				cur.Bare = true
			}
		case "detached":
			if cur != nil {
				cur.Detached = true
			}
		case "locked":
			if cur != nil {
				cur.Locked, cur.LockNote = true, val
			}
		case "prunable":
			if cur != nil {
				cur.Prunable, cur.PruneNote = true, val
			}
		}
	}
	flush()
	return res, nil
}

// DirtyCount returns the number of entries `git status --porcelain` reports for
// a worktree, counting untracked files. Zero means the tree is clean.
func DirtyCount(dir string) (int, error) {
	lines, err := NulLines(dir, "status", "--porcelain=v1", "-z", "--untracked-files=normal")
	if err != nil {
		return 0, err
	}
	// -z emits an extra NUL-separated field for the origin path of a rename,
	// which would otherwise be counted as its own change.
	n := 0
	for i := 0; i < len(lines); i++ {
		e := lines[i]
		if len(e) < 3 {
			continue
		}
		n++
		if e[0] == 'R' || e[0] == 'C' {
			i++ // skip the paired source path
		}
	}
	return n, nil
}

// LastCommitUnix returns the committer timestamp of HEAD as a Unix time.
func LastCommitUnix(dir string) (int64, error) {
	out, err := Run(dir, "log", "-1", "--format=%ct")
	if err != nil {
		return 0, err
	}
	var ts int64
	for _, r := range strings.TrimSpace(out) {
		if r < '0' || r > '9' {
			return 0, nil
		}
		ts = ts*10 + int64(r-'0')
	}
	return ts, nil
}
