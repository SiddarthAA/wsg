// Package workspace models a wsg workspace: the bare repository, its
// configuration, and the set of worktree folders around it.
//
// There is deliberately no state file. Every fact wsg reports is derived from
// git — the worktree list, the refs, the FETCH_HEAD timestamp — so deleting a
// folder with rm -rf leaves nothing to fall out of sync.
package workspace

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/SiddarthAA/wsg/internal/config"
	"github.com/SiddarthAA/wsg/internal/gitx"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

const (
	// MetaDir is the workspace metadata directory, at the workspace root.
	MetaDir = ".wsg"
	// RepoDir holds the single bare clone that backs every worktree.
	RepoDir = "repo.git"
	// SharedDir is the canonical store for linked and copied files.
	SharedDir = "shared"
	// ConfigFile is the workspace configuration.
	ConfigFile = "config.toml"
	// LockFile serialises mutating commands.
	LockFile = "lock"
	// Remote is the only remote wsg manages.
	Remote = "origin"
)

// Workspace is an opened wsg workspace.
type Workspace struct {
	Root   string // directory containing .wsg/
	Config *config.Config

	lock *lockHandle
}

// Meta returns the path to .wsg/.
func (w *Workspace) Meta() string { return filepath.Join(w.Root, MetaDir) }

// GitDir returns the path to the bare repository.
func (w *Workspace) GitDir() string { return filepath.Join(w.Root, MetaDir, RepoDir) }

// Shared returns the path to the shared file store.
func (w *Workspace) Shared() string { return filepath.Join(w.Root, MetaDir, SharedDir) }

// ConfigPath returns the path to config.toml.
func (w *Workspace) ConfigPath() string { return filepath.Join(w.Root, MetaDir, ConfigFile) }

// Base returns the configured base branch.
func (w *Workspace) Base() string { return w.Config.Repo.Base }

// Name returns the workspace's display name: the repository name if one can be
// derived from the URL, otherwise the root directory's name.
func (w *Workspace) Name() string {
	if n := repoName(w.Config.Repo.URL); n != "" {
		return n
	}
	return filepath.Base(w.Root)
}

// repoName extracts "acme" from forms like git@github.com:you/acme.git,
// https://github.com/you/acme.git and /srv/git/acme.
func repoName(url string) string {
	u := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if u == "" {
		return ""
	}
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		u = u[i+1:]
	}
	return u
}

// Cloned reports whether the bare repository has a remote configured, which is
// how a workspace created by `wsg init` with no URL is told apart from one that
// has had `wsg add` run against it.
func (w *Workspace) Cloned() bool {
	if _, err := os.Stat(w.GitDir()); err != nil {
		return false
	}
	url, err := gitx.Run(w.GitDir(), "config", "--get", "remote."+Remote+".url")
	return err == nil && strings.TrimSpace(url) != ""
}

// Open finds the workspace containing dir by walking up until it sees a
// directory holding .wsg/config.toml, then loads its configuration.
func Open(dir string) (*Workspace, error) {
	root, err := Find(dir)
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(filepath.Join(root, MetaDir, ConfigFile))
	if err != nil {
		return nil, wsgerr.Errorf("reading %s: %v", filepath.Join(root, MetaDir, ConfigFile), err)
	}
	return &Workspace{Root: root, Config: cfg}, nil
}

// Find walks up from dir looking for a workspace root.
func Find(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", wsgerr.Errorf("resolving %s: %v", dir, err)
	}
	// Symlinked paths would otherwise compare unequal to the worktree paths
	// git reports, breaking "am I inside this worktree" checks.
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	for cur := abs; ; {
		if fileExists(filepath.Join(cur, MetaDir, ConfigFile)) {
			return cur, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", wsgerr.NotWorkspacef("not a wsg workspace (no %s/ found above %s)", MetaDir, abs).
		WithHint("run 'wsg init <url>' in an empty directory to create one")
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// SaveConfig persists any in-memory configuration changes.
func (w *Workspace) SaveConfig() error {
	if err := config.Save(w.ConfigPath(), w.Config); err != nil {
		return wsgerr.Errorf("writing config: %v", err)
	}
	return nil
}
