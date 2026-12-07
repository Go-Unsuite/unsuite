package subtests

import (
	"os"
	"testing"
)

func double(n int) int { return n * 2 }

// Table subtests that only read their case are safe.
func TestTable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in, out int
	}{{"one", 1, 2}, {"two", 2, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			if got := double(tc.in); got != tc.out {
				t.Fatalf("double(%d) = %d", tc.in, got)
			}
		})
	}
}

// A renamed parameter gets its own Parallel call.
func TestRenamed(t *testing.T) {
	t.Run("renamed", func(tt *testing.T) {
		tt.Log(double(1))
	})
}

// The deferred close would run before parallel children resume.
func TestDeferredTeardown(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	t.Run("uses file", func(t *testing.T) {
		if _, err := f.WriteString("x"); err != nil {
			t.Fatal(err)
		}
	})
}

// Children appending to a shared slice would race.
func TestCollects(t *testing.T) {
	var got []int
	for _, n := range []int{1, 2} {
		t.Run("collect", func(t *testing.T) {
			got = append(got, double(n))
		})
	}
	if len(got) != 2 {
		t.Fatal(got)
	}
}

// A child logging through the parent's t reports against the wrong test.
func TestParentT(t *testing.T) {
	t.Run("parent t", func(child *testing.T) {
		t.Log("parent")
	})
}

// A blocked child keeps everything sequential.
func TestEnvironmentChild(t *testing.T) {
	t.Run("env", func(t *testing.T) {
		_ = os.Setenv("SUBTEST_TTL", "1")
	})
}
