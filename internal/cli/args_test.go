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
