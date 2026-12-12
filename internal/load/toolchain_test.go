package load

import (
	"strings"
	"testing"

	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
)

func TestCheckToolchainRejectsOnlyNewerLanguageVersions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		target, built string
		fails         bool
	}{
		{"go1.26.1", "go1.26.1", false},
		{"go1.26.3", "go1.26.1", false}, // patch releases read the same code
		{"go1.25.0", "go1.26.1", false},
		{"go1.27.0", "go1.26.1", true},
		{"go1.27rc1", "go1.26.1", true},
		{"devel go1.28-abc", "go1.26.1", false}, // unknown: let loading decide
	} {
		err := checkToolchain(tc.target, tc.built)
		if (err != nil) != tc.fails {
			t.Errorf("checkToolchain(%q, %q) = %v, want failure %v", tc.target, tc.built, err, tc.fails)
		}
		if err != nil && !strings.Contains(err.Error(), "GOTOOLCHAIN="+tc.target) {
			t.Errorf("error must say how to rebuild: %v", err)
		}
	}
}
