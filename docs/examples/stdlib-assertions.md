# Assertions as plain checks

`--assert=stdlib` rewrites testify assertions in files this run already changed. `Equal` on an `int` becomes `!=`. `Require().Greater` becomes `t.Fatalf`, because `require` stops the test. `ElementsMatch` and `Nil` on an `any` stay testify.

## Before

```go
package price

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type PriceSuite struct{ suite.Suite }

func (s *PriceSuite) TestCents() {
	cents := 250
	s.Equal(250, cents)
	s.Require().Greater(cents, 0)
	s.ElementsMatch([]string{"mug", "pen"}, []string{"pen", "mug"})
	var missing any
	s.Nil(missing)
}

func TestPrice(t *testing.T) { suite.Run(t, new(PriceSuite)) }
```

## Migrate

```sh
unsuite migrate --write --verify --assert=stdlib .
```

Exit status 1. The suite was written. Stderr:

```text
kept assert.ElementsMatch (price_test.go:18:2): no standard library form gives the same result; rewrite it by hand or keep testify
kept assert.Nil (price_test.go:20:2): Nil on any also treats a typed nil inside an interface as nil, which == nil does not
wrote 1 file
```

The positions are in the file unsuite wrote, not in the suite you started with. `ElementsMatch` has no single expression with the same result. `Nil` on an `any` stays because testify also treats a typed nil inside an interface as nil, and `== nil` does not.

`migrate --json --assert=stdlib` lists the same two calls in `assertions`, with `position`, `assertion`, and `reason`.

## After

```go
package price

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrice_Cents(t *testing.T) {
	t.Parallel()
	cents := 250
	if cents != 250 {
		t.Errorf("cents = %v, want 250", cents)
	}
	if cents <= 0 {
		t.Fatalf("cents = %v, want > 0", cents)
	}
	assert.ElementsMatch(t, []string{"mug", "pen"}, []string{"pen", "mug"})
	var missing any
	assert.Nil(t, missing)
}
```

This suite has no state or helpers, so the output needs no fixture. The two remaining assertions use testify's package functions directly. Without `--assert=stdlib`, `s.Equal` becomes `assert.Equal(t, ...)`. The default is `assert=testify`.

## Other comparison forms

`FormsSuite` and `CleanSuite` started in one file. `Equal` on an `int` becomes `!=`. `Equal` on a `[]byte` becomes `bytes.Equal`. `Equal` on a struct becomes `reflect.DeepEqual`. A comment directly above an assertion stays above the `if`. `if err := ...; s.NoError(err) { ... }` reports the error and runs the old body in the `else`.

```go
func (s *FormsSuite) TestCompare() {
	n := 3
	data := []byte("abc")
	// count stays with the check.
	s.Equal(3, n)
	s.Equal(data, []byte("abc"))
	s.Equal(point{1, 2}, point{X: 1, Y: 2})
}

func (s *FormsSuite) TestNoErrorBody() {
	n := 3
	dir := s.T().TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); s.NoError(err) {
		s.Equal(3, n)
	}
}

func (s *FormsSuite) TestBoolLeft() {
	if !s.True(true) {
		return
	}
}

func (s *FormsSuite) TestKept() {
	s.ElementsMatch([]int{1, 2}, []int{2, 1})
	s.JSONEq(`{"a":1}`, `{"a": 1}`)
	s.Eventually(func() bool { return true }, time.Second, 10*time.Millisecond)
	var v any
	s.Nil(v)
	got := 1
	s.Equal(got, double(got)/2)
}

func (s *CleanSuite) TestOne() { s.Equal(1, 1) }
```

```sh
unsuite migrate --write --verify --assert=stdlib .
```

Exit status 1. Stderr:

```text
kept assert.ElementsMatch (forms_test.go:44:2): no standard library form gives the same result; rewrite it by hand or keep testify
kept assert.JSONEq (forms_test.go:45:2): no standard library form gives the same result; rewrite it by hand or keep testify
kept assert.Eventually (forms_test.go:46:2): no standard library form gives the same result; rewrite it by hand or keep testify
kept assert.Nil (forms_test.go:48:2): Nil on any also treats a typed nil inside an interface as nil, which == nil does not
kept assert.Equal (forms_test.go:50:2): the rewrite binds got, which would hide the got the assertion also uses
wrote 2 files
```

Each position is the line of the kept call in the written `forms_test.go`.

`FormsSuite` stayed in `forms_test.go`. Its five remaining assertions use testify package functions; it needs no fixture. `if !s.True(true)` was rewritten. It was not left as testify:

```go
func TestForms_BoolLeft(t *testing.T) {
	t.Parallel()
	if !true {
		t.Errorf("true is false")
		return
	}
}
```

The comparison and the `NoError` body:

```go
// count stays with the check.
if n != 3 {
	t.Errorf("n = %v, want 3", n)
}
if got := []byte("abc"); !bytes.Equal(got, data) {
	t.Errorf("[]byte = %+v, want %+v", got, data)
}
if got, want := (point{X: 1, Y: 2}), (point{1, 2}); !reflect.DeepEqual(got, want) {
	t.Errorf("point{X: 1, Y: 2} = %+v, want %+v", got, want)
}
```

```go
dir := t.TempDir()
if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); err != nil {
	t.Errorf("err: %v", err)
} else {
	if n != 3 {
		t.Errorf("n = %v, want 3", n)
	}
}
```

`CleanSuite` moved to `clean_test.go`. It has no state, hooks, or helpers, so only the test remains:

```go
func TestClean_One(t *testing.T) {
	t.Parallel()
	if 1 != 1 {
		t.Errorf("1 = 1, want 1")
	}
}
```
