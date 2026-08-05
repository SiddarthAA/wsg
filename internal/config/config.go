// Package config reads and writes .wsg/config.toml.
//
// Decoding goes through a TOML library so hand-edited files with comments,
// alternate spellings and inline tables all parse. Encoding is hand-rolled so
// the generated file looks like the one in the README — aligned, commented and
// pleasant to edit — which a generic encoder will not produce.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the parsed contents of .wsg/config.toml.
type Config struct {
	Repo     Repo     `toml:"repo"`
	Worktree Worktree `toml:"worktree"`
}

// Repo identifies the single repository backing a workspace.
type Repo struct {
	URL  string `toml:"url"`
	Base string `toml:"base"`
}

// Worktree describes what wsg does to a folder after git creates it.
type Worktree struct {
	// Link names paths symlinked from the shared store, so every worktree
	// sees one file. The right default for secrets like .env.
	Link []string `toml:"link"`
	// Copy names paths given an independent copy per worktree.
	Copy []string `toml:"copy"`
	// PostCreate holds shell commands run in the new folder, in order,
	// stopping at the first failure.
	PostCreate []string `toml:"post_create"`
}

// Default returns the configuration a fresh workspace starts from.
func Default() *Config {
	return &Config{
		Repo:     Repo{Base: "main"},
		Worktree: Worktree{Link: []string{}, Copy: []string{}, PostCreate: []string{}},
	}
}

// Load reads and parses the config at path.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := Default()
	if err := toml.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Repo.Base == "" {
		cfg.Repo.Base = "main"
	}
	return cfg, nil
}

// Save writes the config to path, atomically, in the README's layout.
func Save(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(render(cfg)), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func render(cfg *Config) string {
	var b strings.Builder
	b.WriteString("[repo]\n")
	b.WriteString(fmt.Sprintf("url  = %s\n", quote(cfg.Repo.URL)))
	b.WriteString(fmt.Sprintf("base = %s\n", quote(cfg.Repo.Base)))
	b.WriteString("\n[worktree]\n")
	b.WriteString("# link: symlinked from .wsg/shared/ — one file, every worktree sees it.\n")
	b.WriteString("# copy: an independent copy per worktree, for files that genuinely differ.\n")
	b.WriteString(fmt.Sprintf("link        = %s\n", quoteList(cfg.Worktree.Link)))
	b.WriteString(fmt.Sprintf("copy        = %s\n", quoteList(cfg.Worktree.Copy)))
	b.WriteString("\n# Shell commands run in each new folder, in order, stopping at the first\n")
	b.WriteString("# failure. Skip them for one run with --no-hooks.\n")
	b.WriteString(fmt.Sprintf("post_create = %s\n", quoteList(cfg.Worktree.PostCreate)))
	return b.String()
}

func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

func quoteList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	if len(items) == 1 {
		return "[" + quote(items[0]) + "]"
	}
	var b strings.Builder
	b.WriteString("[\n")
	for _, it := range items {
		b.WriteString("  " + quote(it) + ",\n")
	}
	b.WriteString("]")
	return b.String()
}
