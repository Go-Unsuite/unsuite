# Subtests on an ordinary test

`--parallelize` adds `t.Parallel()` to an ordinary test and to a direct `t.Run` when that cannot change behavior. This file, `sub_test.go`, is the cases where the child stays sequential. Suite methods do not need the flag. The shorter discount run is in [parallelize.md](parallelize.md).

## Before

```go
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
```

## Analyze

```sh
unsuite analyze .
```

Exit status 1. Text output lists each test and its subtest, then one finding. `parallel=true` on the parent can sit next to a child that will not be parallelized. `TestEnvironmentChild` is the exception: `parallel=false`.

```text
test TestCollects (sub_test.go:46:1)
  subtest collect (sub_test.go:49:3)
  parallel=true
test TestDeferredTeardown (sub_test.go:32:1)
  subtest uses file (sub_test.go:38:2)
  parallel=true
test TestEnvironmentChild (sub_test.go:66:1)
  subtest env (sub_test.go:67:2)
  parallel=false
test TestParentT (sub_test.go:59:1)
  subtest parent t (sub_test.go:60:2)
  parallel=true
test TestRenamed (sub_test.go:25:1)
  subtest renamed (sub_test.go:26:2)
  parallel=true
test TestTable (sub_test.go:11:1)
  subtest tc.name (sub_test.go:16:3)
  parallel=true
P001 blocks-parallel TestEnvironmentChild/env (sub_test.go:68:7): calls os.Setenv("SUBTEST_TTL")
  Suggested fix: Move the configuration into a parameter instead of changing the process environment.
  Rule: docs/rules/P001.md
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

`migrate --json --parallelize` records the child decision on `subtests[].reason`. Empty reason means `parallel` is true.

| Test | Child | `parallel` | Reason |
| --- | --- | --- | --- |
| `TestTable` | `tc.name` | true | empty |
| `TestRenamed` | `renamed` | true | empty |
| `TestDeferredTeardown` | `uses file` | false | `the parent defers teardown, which runs before parallel subtests resume` |
| `TestCollects` | `collect` | false | `it writes got, which the parent and other subtests share` |
| `TestParentT` | `parent t` | false | `it uses the parent's t (t)` |
| `TestEnvironmentChild` | `env` | false | `the parent test is not eligible for t.Parallel()` |

`TestDeferredTeardown`, `TestCollects`, and `TestParentT` are themselves `parallel` true. Only `TestEnvironmentChild` is false, because of P001. The file has to be Go 1.22 or newer before unsuite will add `t.Parallel()` inside a `for` loop. This run was on Go 1.26, and `TestTable`'s child was parallelized. Nested `t.Run` calls are not in this file. The rule is in [plan-schema.md](../plan-schema.md).

## Migrate

```sh
unsuite migrate --write --verify --parallelize .
```

Exit status 1, because P001 is still a blocker. The safe edits were written. Stderr:

```text
wrote 1 file
```

## After

```go
package subtests

import (
	"os"
	"testing"
)

func double(n int) int { return n * 2 }

// Table subtests that only read their case are safe.
func TestTable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		in, out int
	}{{"one", 1, 2}, {"two", 2, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := double(tc.in); got != tc.out {
				t.Fatalf("double(%d) = %d", tc.in, got)
			}
		})
	}
}

// A renamed parameter gets its own Parallel call.
func TestRenamed(t *testing.T) {
	t.Parallel()
	t.Run("renamed", func(tt *testing.T) {
		tt.Parallel()
		tt.Log(double(1))
	})
}

// The deferred close would run before parallel children resume.
func TestDeferredTeardown(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
```

`TestTable` and `TestRenamed` call `t.Parallel()` on the parent and the child, including when the parameter is named `tt`. `TestDeferredTeardown`, `TestCollects`, and `TestParentT` call it on the parent only. `TestEnvironmentChild` is unchanged.
