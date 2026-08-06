package cli

import (
	"reflect"
	"testing"
)

// The README shows flags both before and after positional arguments
// (`wsg switch -c foo --no-hooks`), which Go's flag package cannot express on
// its own — it stops parsing at the first non-flag argument.
func TestSplitInterspersesFlagsAndPositionals(t *testing.T) {
	valued := map[string]bool{"dir": true}

	cases := []struct {
		name      string
		args      []string
		wantFlags []string
		wantPos   []string
	}{
		{
			name:      "flags before positionals",
			args:      []string{"-c", "--no-hooks", "foo"},
			wantFlags: []string{"-c", "--no-hooks"},
			wantPos:   []string{"foo"},
		},
		{
			name:      "flag after positional",
			args:      []string{"-c", "foo", "--no-hooks"},
			wantFlags: []string{"-c", "--no-hooks"},
			wantPos:   []string{"foo"},
		},
		{
			name:      "valued flag consumes the next argument",
			args:      []string{"feat-auth", "--dir", "custom", "--no-hooks"},
			wantFlags: []string{"--dir", "custom", "--no-hooks"},
			wantPos:   []string{"feat-auth"},
		},
		{
			name:      "valued flag with equals",
			args:      []string{"feat-auth", "--dir=custom"},
			wantFlags: []string{"--dir=custom"},
			wantPos:   []string{"feat-auth"},
		},
		{
			name:      "two positionals with a trailing flag",
			args:      []string{"hotfix", "release-2.1", "--no-fetch"},
			wantFlags: []string{"--no-fetch"},
			wantPos:   []string{"hotfix", "release-2.1"},
		},
		{
			name:      "double dash ends flag parsing",
			args:      []string{"--no-hooks", "--", "-weird-branch-name"},
			wantFlags: []string{"--no-hooks"},
			wantPos:   []string{"-weird-branch-name"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flags, pos, err := split(tc.args, valued)
			if err != nil {
				t.Fatalf("split: %v", err)
			}
			if !reflect.DeepEqual(flags, tc.wantFlags) {
				t.Errorf("flags = %q, want %q", flags, tc.wantFlags)
			}
			if !reflect.DeepEqual(pos, tc.wantPos) {
				t.Errorf("pos = %q, want %q", pos, tc.wantPos)
			}
		})
	}
}

func TestSplitRejectsValuedFlagWithoutValue(t *testing.T) {
	if _, _, err := split([]string{"foo", "--dir"}, map[string]bool{"dir": true}); err == nil {
		t.Error("expected an error for a valued flag with no value")
	}
}

func TestEditDistanceSuggestions(t *testing.T) {
	for typo, want := range map[string]string{
		"swich":  "switch",
		"switc":  "switch",
		"dlete":  "delete",
		"clen":   "clean",
		"sync":   "sync",
		"xyzzy!": "",
	} {
		if got := suggest(typo); got != want {
			t.Errorf("suggest(%q) = %q, want %q", typo, got, want)
		}
	}
}

// `go install pkg@latest` stamps no VCS information, so the only record of
// which commit a remote install came from is the trailing field of the
// pseudo-version the module system synthesised.
func TestPseudoRevision(t *testing.T) {
	ok := map[string]string{
		"v0.0.0-20260806134336-3e60315f8e99":       "3e60315",
		"v1.2.3-0.20260806134336-a0eaad926209":     "a0eaad9",
		"v1.2.3-pre.0.20260806134336-abcdef123456": "abcdef1",
	}
	for in, want := range ok {
		got, isPseudo := pseudoRevision(in)
		if !isPseudo || got != want {
			t.Errorf("pseudoRevision(%q) = %q,%v; want %q,true", in, got, isPseudo, want)
		}
	}
	// Real tags are not pseudo-versions and must be shown verbatim.
	for _, in := range []string{"v0.1.0", "v1.2.3", "", "v1.2.3-rc1", "v0.0.0-20260806134336-nothex123456"} {
		if _, isPseudo := pseudoRevision(in); isPseudo {
			t.Errorf("pseudoRevision(%q) treated a non-pseudo-version as one", in)
		}
	}
}
