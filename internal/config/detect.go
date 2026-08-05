package config

// DetectPostCreate guesses the install step for a repository from the files at
// its root. This is a starting guess written into config.toml at init, meant to
// be edited, not a package manager oracle.
//
// Ecosystems that resolve dependencies on demand — Go, Cargo, plain pip —
// deliberately return nothing: a worktree of those is usable the moment it
// exists, and inventing a build step would just slow every switch down.
func DetectPostCreate(rootFiles []string) []string {
	has := make(map[string]bool, len(rootFiles))
	for _, f := range rootFiles {
		has[f] = true
	}

	// Ordered most-specific first: a repo with both pnpm-lock.yaml and a
	// stale package-lock.json is a pnpm repo.
	for _, c := range []struct{ file, cmd string }{
		{"pnpm-lock.yaml", "pnpm install --prefer-offline"},
		{"bun.lockb", "bun install"},
		{"bun.lock", "bun install"},
		{"yarn.lock", "yarn install"},
		{"package-lock.json", "npm ci"},
		{"uv.lock", "uv sync"},
		{"poetry.lock", "poetry install"},
		{"Gemfile.lock", "bundle install"},
		{"composer.lock", "composer install"},
		{"mix.lock", "mix deps.get"},
	} {
		if has[c.file] {
			return []string{c.cmd}
		}
	}

	// A package.json with no lockfile still needs an install.
	if has["package.json"] {
		return []string{"npm install"}
	}
	return []string{}
}
