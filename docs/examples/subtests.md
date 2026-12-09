# s.Run and subtest hooks

`CheckoutSuite` uses `s.Run` plus `SetupSubTest` and `TearDownSubTest`. testify runs setup, then the callback, then teardown, and the callback sees the subtest's `t`. The rewrite keeps that order.

## Before

```go
package checkout

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// CheckoutSuite records the order of subtest hooks.
type CheckoutSuite struct {
	suite.Suite
	log []string
}

func (s *CheckoutSuite) SetupSubTest() {
	s.log = append(s.log, "setup "+s.T().Name())
}

func (s *CheckoutSuite) TearDownSubTest() {
	s.log = append(s.log, "teardown")
}

func (s *CheckoutSuite) TestOrder() {
	s.Run("tax", func() {
		s.log = append(s.log, "body")
	})
	s.Len(s.log, 3)
	s.True(strings.HasSuffix(s.log[0], "/tax"), s.log[0])
	s.Equal([]string{"body", "teardown"}, s.log[1:])
}

func TestCheckout(t *testing.T) { suite.Run(t, new(CheckoutSuite)) }
```

## Analyze

```sh
unsuite analyze .
```

Exit status 0. Stdout:

```text
suite CheckoutSuite (checkout_test.go:11:6) convertible=true
  entry point test TestCheckout (checkout_test.go:33:1)
  field Suite suite.Suite (checkout_test.go:12:8)
  field log []string (checkout_test.go:13:2)
  hook SetupSubTest (checkout_test.go:16:1) reads=[log] writes=[log] calls=[]
  hook TearDownSubTest (checkout_test.go:20:1) reads=[log] writes=[log] calls=[]
  test CheckoutSuite.TestOrder (checkout_test.go:24:1) parallel=true reads=[log] writes=[log] calls=[]
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

Text output for a suite test does not list `s.Run` callbacks. The rewrite still converts them. `withT` points the fixture at the subtest for the callback, then restores the parent. The callback does not get its own `t.Parallel()`.

## Migrate

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr:

```text
wrote 1 file
```

## After

```go
package checkout

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkoutFixture records the order of subtest hooks.
type checkoutFixture struct {
	*assert.Assertions
	t   *testing.T
	log []string
}

func newCheckoutFixture(t *testing.T) *checkoutFixture {
	t.Helper()
	f := &checkoutFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *checkoutFixture) Require() *require.Assertions {
	return require.New(f.t)
}

// withT points f at a subtest's t and returns a func that restores the parent's.
func (f *checkoutFixture) withT(t *testing.T) func() {
	assertions, parent := f.Assertions, f.t
	f.Assertions, f.t = assert.New(t), t
	return func() { f.Assertions, f.t = assertions, parent }
}

func (f *checkoutFixture) setupSubTest() {
	f.t.Helper()
	f.log = append(f.log, "setup "+f.t.Name())
}

func (f *checkoutFixture) tearDownSubTest() {
	f.t.Helper()
	f.log = append(f.log, "teardown")
}

func TestCheckout_Order(t *testing.T) {
	t.Parallel()
	f := newCheckoutFixture(t)
	t.Run("tax", func(t *testing.T) {
		defer f.withT(t)()
		f.setupSubTest()
		defer f.tearDownSubTest()
		f.log = append(f.log, "body")
	})
	f.Len(f.log, 3)
	f.True(strings.HasSuffix(f.log[0], "/tax"), f.log[0])
	f.Equal([]string{"body", "teardown"}, f.log[1:])
}
```

`s.Run` became `t.Run`. The callback receives the subtest's `t`. `withT` runs first, then `setupSubTest`, and `tearDownSubTest` is deferred, which is testify's order. `s.T().Name()` inside the hook became `f.t.Name()`, so the setup line still contains `/tax`.

`--parallelize` is not required for suite tests. It applies to ordinary `Test` functions. Those subtests are in [parallelize.md](parallelize.md) and [ordinary-subtests.md](ordinary-subtests.md).

## A test that calls SetupTest itself

`ResetSuite` rebuilds `seen` inside `s.Run` by calling `SetupTest`. The constructor still calls it too. The methods:

```go
func (s *ResetSuite) SetupTest() {
	s.seen = []string{s.T().Name()}
}

func (s *ResetSuite) TestReset() {
	for _, name := range []string{"a", "b"} {
		s.Run(name, func() {
			s.SetupTest()
			s.Len(s.seen, 1)
			s.True(strings.HasSuffix(s.seen[0], "/"+name))
		})
	}
}
```

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr: `wrote 1 file`. The method stays on the fixture, unexported, and both call sites use it:

```go
func newResetFixture(t *testing.T) *resetFixture {
	t.Helper()
	f := &resetFixture{Assertions: assert.New(t), t: t}
	f.setupTest()
	return f
}

func (f *resetFixture) setupTest() {
	f.t.Helper()
	f.seen = []string{f.t.Name()}
}

func TestReset_Reset(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	for _, name := range []string{"a", "b"} {
		t.Run(name, func(t *testing.T) {
			defer f.withT(t)()
			f.setupTest()
			f.Len(f.seen, 1)
			f.True(strings.HasSuffix(f.seen[0], "/"+name))
		})
	}
}
```
