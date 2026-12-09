# Parallelizing ordinary tests

`--parallelize` adds `t.Parallel()` to ordinary tests and to their direct subtests when that is safe. Without the flag, ordinary tests are left byte for byte, even when analysis says they are safe. Suite methods do not need this flag.

## Before

```go
package discount

import (
	"os"
	"testing"
)

func apply(price, pct int) int { return price * (100 - pct) / 100 }

func TestDiscountTable(t *testing.T) {
	for _, tc := range []struct {
		name       string
		price, pct int
		want       int
	}{{"none", 100, 0, 100}, {"half", 100, 50, 50}} {
		t.Run(tc.name, func(t *testing.T) {
			if got := apply(tc.price, tc.pct); got != tc.want {
				t.Fatalf("apply(%d, %d) = %d, want %d", tc.price, tc.pct, got, tc.want)
			}
		})
	}
}

func TestSetsRegion(t *testing.T) {
	_ = os.Setenv("REGION", "us")
}

func TestCollects(t *testing.T) {
	var got []int
	for _, n := range []int{1, 2} {
		t.Run("n", func(t *testing.T) {
			got = append(got, n)
		})
	}
	if len(got) != 2 {
		t.Fatal(got)
	}
}
```

## Without the flag

```sh
unsuite migrate .
```

Exit status 1. Stdout and stderr were both empty. P001 on `TestSetsRegion` is a blocker, so the status is 1, and ordinary tests are not in the plan.

## Analyze

```sh
unsuite analyze .
```

Exit status 1. Stdout:

```text
test TestCollects (discount_test.go:28:1)
  subtest n (discount_test.go:31:3)
  parallel=true
test TestDiscountTable (discount_test.go:10:1)
  subtest tc.name (discount_test.go:16:3)
  parallel=true
test TestSetsRegion (discount_test.go:24:1)
  parallel=false
P001 blocks-parallel TestSetsRegion (discount_test.go:25:6): calls os.Setenv("REGION")
  Suggested fix: Move the configuration into a parameter instead of changing the process environment.
  Rule: docs/rules/P001.md
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

`parallel=true` on `TestCollects` is the parent test. Text output does not give the subtest its own flag. `migrate --json --parallelize` does. In that plan, `TestDiscountTable`'s subtest `tc.name` has `parallel` true and an empty `reason`. `TestCollects`'s subtest `n` has `parallel` false and reason `it writes got, which the parent and other subtests share`. `TestSetsRegion` has `parallel` false.

The file has to be Go 1.22 or newer before unsuite will add `t.Parallel()` inside a `for` loop. This run was on Go 1.26, and the table subtest was parallelized.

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
package discount

import (
	"os"
	"testing"
)

func apply(price, pct int) int { return price * (100 - pct) / 100 }

func TestDiscountTable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		price, pct int
		want       int
	}{{"none", 100, 0, 100}, {"half", 100, 50, 50}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := apply(tc.price, tc.pct); got != tc.want {
				t.Fatalf("apply(%d, %d) = %d, want %d", tc.price, tc.pct, got, tc.want)
			}
		})
	}
}

func TestSetsRegion(t *testing.T) {
	_ = os.Setenv("REGION", "us")
}

func TestCollects(t *testing.T) {
	t.Parallel()
	var got []int
	for _, n := range []int{1, 2} {
		t.Run("n", func(t *testing.T) {
			got = append(got, n)
		})
	}
	if len(got) != 2 {
		t.Fatal(got)
	}
}
```

`TestSetsRegion` is unchanged. `TestDiscountTable` and each case call `t.Parallel()`. `TestCollects` calls it, and the child does not, because the child appends to `got`. A child that calls `os.Setenv` is itself `blocks-parallel`, and [P001](../rules/P001.md) keeps every ancestor sequential as well. A parent `defer`, the parent's `t`, and a renamed subtest parameter are in [ordinary-subtests.md](ordinary-subtests.md).
