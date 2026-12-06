package golang

import "testing"

func TestCoverModeWithRace(t *testing.T) {
	for flags, want := range map[string]string{"": "set", "-race": "atomic", "-race=true": "atomic", "--race": "atomic", "-race=false": "set", "-tags=x": "set"} {
		var fs []string
		if flags != "" {
			fs = []string{flags}
		}
		if got := coverMode(fs); got != want {
			t.Errorf("coverMode(%q) = %q, want %q", flags, got, want)
		}
	}
}
