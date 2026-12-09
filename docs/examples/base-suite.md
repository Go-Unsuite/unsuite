# A base suite several suites embed

`BaseSuite` embeds `suite.Suite`, has `SetupTest` and `TearDownTest`, a helper, and no tests of its own. `UserSuite` and `OrderSuite` embed it by value. `UserSuite.SetupTest` calls `s.BaseSuite.SetupTest()` as its first statement. The base converts only together with every suite that embeds it, and it becomes one `baseFixture` both fixtures embed.

## Before

`base_test.go`:

```go
package shop

import (
	"os"
	"path/filepath"

	"github.com/stretchr/testify/suite"
)

// BaseSuite gives every suite its own directory.
type BaseSuite struct {
	suite.Suite
	dir string
}

func (s *BaseSuite) SetupTest() {
	s.dir = s.T().TempDir()
}

func (s *BaseSuite) TearDownTest() {
	s.NoError(os.RemoveAll(s.dir))
}

// write puts a file in the test directory and returns its path.
func (s *BaseSuite) write(name, data string) string {
	path := filepath.Join(s.dir, name)
	s.Require().NoError(os.WriteFile(path, []byte(data), 0o600))
	return path
}
```

`user_test.go`:

```go
package shop

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
)

// UserSuite adds a name on top of the shared directory.
type UserSuite struct {
	BaseSuite
	name string
}

func (s *UserSuite) SetupTest() {
	s.BaseSuite.SetupTest()
	s.name = "ann"
}

func (s *UserSuite) TestWrite() {
	path := s.write("user", s.name)
	data, err := os.ReadFile(path)
	s.NoError(err)
	s.Equal("ann", string(data))
}

func (s *UserSuite) TestRun() {
	s.Run("nested", func() {
		s.NotEmpty(s.BaseSuite.dir)
	})
}

func TestUser(t *testing.T) { suite.Run(t, new(UserSuite)) }
```

`order_test.go`:

```go
package shop

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// OrderSuite uses the base setup as it is.
type OrderSuite struct{ BaseSuite }

func (s *OrderSuite) TestWrite() {
	s.FileExists(s.write("order", "1"))
}

func TestOrder(t *testing.T) { suite.Run(t, new(OrderSuite)) }
```

## Analyze

```sh
unsuite analyze .
```

Exit status 0. Stdout:

```text
suite BaseSuite (base_test.go:11:6) convertible=true
  field Suite suite.Suite (base_test.go:12:8)
  field dir string (base_test.go:13:2)
  hook SetupTest (base_test.go:16:1) reads=[] writes=[dir] calls=[]
  hook TearDownTest (base_test.go:20:1) reads=[dir] writes=[] calls=[]
  helper write (base_test.go:25:1) reads=[dir] writes=[] calls=[]
suite OrderSuite (order_test.go:10:6) convertible=true
  entry point test TestOrder (order_test.go:16:1)
  field BaseSuite shop.BaseSuite (order_test.go:10:25)
  test OrderSuite.TestWrite (order_test.go:12:1) parallel=true reads=[] writes=[] calls=[]
suite UserSuite (user_test.go:11:6) convertible=true
  entry point test TestUser (user_test.go:34:1)
  field BaseSuite shop.BaseSuite (user_test.go:12:2)
  field name string (user_test.go:13:2)
  hook SetupTest (user_test.go:16:1) reads=[BaseSuite] writes=[name] calls=[]
  test UserSuite.TestRun (user_test.go:28:1) parallel=true reads=[BaseSuite] writes=[] calls=[]
  test UserSuite.TestWrite (user_test.go:21:1) parallel=true reads=[name] writes=[] calls=[]
testifylint/require-error warning UserSuite.TestWrite (user_test.go:24:2): require-error: for error assertions use require
  Suggested fix: Follow the upstream analyzer's recommendation.
  Rule: https://github.com/Antonboom/testifylint
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

The testifylint warning does not change conversion or `t.Parallel()`. `BaseSuite` has no entry point. It is a base, not a suite someone runs.

## Migrate

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr:

```text
wrote 3 files
```

All three files are rewritten in place. The helper stays on `baseFixture`. Each derived fixture embeds `*baseFixture`.

## After

`base_test.go`:

```go
package shop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// baseFixture gives every suite its own directory.
type baseFixture struct {
	*assert.Assertions
	t   *testing.T
	dir string
}

func newBaseFixture(t *testing.T) *baseFixture {
	t.Helper()
	f := &baseFixture{Assertions: assert.New(t), t: t}
	f.dir = f.t.TempDir()
	t.Cleanup(func() {
		f.NoError(os.RemoveAll(f.dir))
	})
	return f
}

func (f *baseFixture) Require() *require.Assertions {
	return require.New(f.t)
}

// withT points f at a subtest's t and returns a func that restores the parent's.
func (f *baseFixture) withT(t *testing.T) func() {
	assertions, parent := f.Assertions, f.t
	f.Assertions, f.t = assert.New(t), t
	return func() { f.Assertions, f.t = assertions, parent }
}

// write puts a file in the test directory and returns its path.
func (f *baseFixture) write(name, data string) string {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	f.Require().NoError(os.WriteFile(path, []byte(data), 0o600))
	return path
}
```

`user_test.go`:

```go
package shop

import (
	"os"
	"testing"
)

// userFixture adds a name on top of the shared directory.
type userFixture struct {
	*baseFixture
	name string
}

func newUserFixture(t *testing.T) *userFixture {
	t.Helper()
	f := &userFixture{baseFixture: newBaseFixture(t)}
	f.name = "ann"
	return f
}

func TestUser_Run(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	t.Run("nested", func(t *testing.T) {
		defer f.withT(t)()
		f.NotEmpty(f.baseFixture.dir)
	})
}

func TestUser_Write(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	path := f.write("user", f.name)
	data, err := os.ReadFile(path)
	f.NoError(err)
	f.Equal("ann", string(data))
}
```

`order_test.go`:

```go
package shop

import "testing"

// orderFixture uses the base setup as it is.
type orderFixture struct{ *baseFixture }

func newOrderFixture(t *testing.T) *orderFixture {
	t.Helper()
	f := &orderFixture{baseFixture: newBaseFixture(t)}
	return f
}

func TestOrder_Write(t *testing.T) {
	t.Parallel()
	f := newOrderFixture(t)
	f.FileExists(f.write("order", "1"))
}
```

`s.Run` became `t.Run`, and `withT` points the assertions at the subtest's `t` for the callback. `s.BaseSuite.dir` became `f.baseFixture.dir`.

A derived `SetupTest` that does not call the base first, or a `TearDownTest` that does not call the base last, leaves the whole group unchanged. A pointer embed is [R001](../rules/R001.md). That run is in [unchanged.md](unchanged.md).
