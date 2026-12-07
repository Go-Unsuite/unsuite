package ordinary

import (
	"os"
	"testing"
)

func TestSafe(t *testing.T) {
	if 1+1 != 2 {
		t.Fatal("math")
	}
}

func TestEnvironment(t *testing.T) {
	_ = os.Setenv("ORDINARY_TTL", "1")
}

func TestAlreadyParallel(t *testing.T) {
	t.Parallel()
}
