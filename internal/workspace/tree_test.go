package workspace

import "testing"

// Only "/" is rewritten. git already forbids the other characters that would
// cause trouble in a path.
func TestFolderName(t *testing.T) {
	for branch, want := range map[string]string{
		"main":             "main",
		"feat/auth":        "feat-auth",
		"feat/deep/nested": "feat-deep-nested",
		"fix-login":        "fix-login",
		"release-2.1":      "release-2.1",
		"user.name/thing":  "user.name-thing",
	} {
		if got := FolderName(branch); got != want {
			t.Errorf("FolderName(%q) = %q, want %q", branch, got, want)
		}
	}
}

func TestRepoName(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:you/acme.git":       "acme",
		"https://github.com/you/acme.git":   "acme",
		"https://github.com/you/acme":       "acme",
		"ssh://git@host:2222/team/acme.git": "acme",
		"/srv/git/acme":                     "acme",
		"/srv/git/acme.git/":                "acme",
		"":                                  "",
	} {
		if got := repoName(url); got != want {
			t.Errorf("repoName(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestSafeRelRejectsEscapes(t *testing.T) {
	// A hand-edited config must not be able to make wsg write outside a
	// worktree.
	for _, bad := range []string{"", "/etc/passwd", "../outside", "../../etc/passwd", "..", "."} {
		if _, err := safeRel(bad); err == nil {
			t.Errorf("safeRel(%q) should have been rejected", bad)
		}
	}
	for _, good := range []string{".env", "config/secrets.json", "./.env"} {
		if _, err := safeRel(good); err != nil {
			t.Errorf("safeRel(%q) = %v, want accepted", good, err)
		}
	}
}

func TestTreeDiverged(t *testing.T) {
	cases := []struct {
		ahead, behind int
		want          bool
	}{
		{0, 0, false},
		{2, 0, false},
		{0, 4, false},
		{2, 4, true},
	}
	for _, tc := range cases {
		tr := Tree{Ahead: tc.ahead, Behind: tc.behind}
		if got := tr.Diverged(); got != tc.want {
			t.Errorf("Tree{ahead:%d behind:%d}.Diverged() = %v, want %v",
				tc.ahead, tc.behind, got, tc.want)
		}
	}
}

func TestHasUpstream(t *testing.T) {
	if (&Tree{}).HasUpstream() {
		t.Error("a branch with no upstream reported one")
	}
	if (&Tree{Upstream: "origin/x", UpstreamGone: true}).HasUpstream() {
		t.Error("a deleted upstream still counts as an upstream")
	}
	if !(&Tree{Upstream: "origin/x"}).HasUpstream() {
		t.Error("a live upstream was not recognised")
	}
}
