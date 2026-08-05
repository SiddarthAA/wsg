package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestDetectPostCreate(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  []string
	}{
		{"pnpm", []string{"package.json", "pnpm-lock.yaml"}, []string{"pnpm install --prefer-offline"}},
		{"yarn", []string{"package.json", "yarn.lock"}, []string{"yarn install"}},
		{"npm", []string{"package.json", "package-lock.json"}, []string{"npm ci"}},
		{"bun", []string{"package.json", "bun.lockb"}, []string{"bun install"}},
		{"package.json with no lockfile", []string{"package.json"}, []string{"npm install"}},
		{"uv", []string{"pyproject.toml", "uv.lock"}, []string{"uv sync"}},
		{"poetry", []string{"pyproject.toml", "poetry.lock"}, []string{"poetry install"}},
		{"bundler", []string{"Gemfile", "Gemfile.lock"}, []string{"bundle install"}},

		// Ecosystems that resolve on demand get nothing: a worktree is
		// usable the moment it exists, and a build step would only slow
		// every switch down.
		{"go", []string{"go.mod", "go.sum"}, []string{}},
		{"cargo", []string{"Cargo.toml", "Cargo.lock"}, []string{}},
		{"bare pip", []string{"requirements.txt"}, []string{}},
		{"empty repo", []string{"README.md"}, []string{}},

		// A pnpm repo with a stale npm lockfile is still a pnpm repo.
		{"most specific wins", []string{"package-lock.json", "pnpm-lock.yaml"}, []string{"pnpm install --prefer-offline"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectPostCreate(tc.files); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("DetectPostCreate(%v) = %v, want %v", tc.files, got, tc.want)
			}
		})
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := &Config{
		Repo: Repo{URL: "git@github.com:you/acme.git", Base: "trunk"},
		Worktree: Worktree{
			Link:       []string{".env", "config/secrets.json"},
			Copy:       []string{"local.db"},
			PostCreate: []string{"pnpm install", "pnpm run codegen"},
		},
	}
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip changed the config:\ngot  %+v\nwant %+v", got, want)
	}
}

func TestLoadDefaultsBaseWhenAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, &Config{Repo: Repo{URL: "x"}}); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo.Base != "main" {
		t.Errorf("base = %q, want main", got.Repo.Base)
	}
}

// Values with quotes or backslashes must survive a round trip rather than
// producing a config file that no longer parses.
func TestQuotingIsEscaped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := &Config{
		Repo:     Repo{URL: `https://example.com/a"b.git`, Base: "main"},
		Worktree: Worktree{Link: []string{}, Copy: []string{}, PostCreate: []string{`echo "hi"`}},
	}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load after Save produced an unparseable file: %v", err)
	}
	if got.Repo.URL != want.Repo.URL {
		t.Errorf("url = %q, want %q", got.Repo.URL, want.Repo.URL)
	}
	if !reflect.DeepEqual(got.Worktree.PostCreate, want.Worktree.PostCreate) {
		t.Errorf("post_create = %q, want %q", got.Worktree.PostCreate, want.Worktree.PostCreate)
	}
}
