# Suites and tests the rules leave alone

P001 and P013 are `blocks-parallel`. The suite still converts, and the affected test does not get `t.Parallel()`. P004 and R001 are `report`. The suite is left unchanged. `analyze` exits 1 for P001 and P013, and 0 for P004 and R001. `migrate` exits 1 in every case below.

## P001: os.Setenv

`TestTTL` sets a process environment variable. `TestName` does not.

```go
package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
)

type ConfigSuite struct{ suite.Suite }

func (s *ConfigSuite) TestTTL() {
	_ = os.Setenv("TTL", "30s")
	s.Equal("30s", os.Getenv("TTL"))
}

func (s *ConfigSuite) TestName() {
	s.Equal("config", "config")
}

func TestConfig(t *testing.T) { suite.Run(t, new(ConfigSuite)) }
```

```sh
unsuite analyze ./env
```

Exit status 1. Stdout:

```text
suite ConfigSuite (env/config_test.go:10:6) convertible=true
  entry point test TestConfig (env/config_test.go:21:1)
  field Suite suite.Suite (env/config_test.go:10:32)
  test ConfigSuite.TestName (env/config_test.go:17:1) parallel=true reads=[] writes=[] calls=[]
  test ConfigSuite.TestTTL (env/config_test.go:12:1) parallel=false reads=[] writes=[] calls=[]
P001 blocks-parallel ConfigSuite.TestTTL (env/config_test.go:13:6): calls os.Setenv("TTL")
  Suggested fix: Move the configuration into a parameter instead of changing the process environment.
  Rule: docs/rules/P001.md
testifylint/useless-assert warning ConfigSuite.TestName (env/config_test.go:18:2): useless-assert: asserting of the same variable
  Suggested fix: Follow the upstream analyzer's recommendation.
  Rule: https://github.com/Antonboom/testifylint
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

```sh
unsuite migrate --write ./env
```

Exit status 1. Stderr: `wrote 1 file`. The suite converted. `TestConfig_Name` calls `t.Parallel()`. `TestConfig_TTL` does not:

```go
func TestConfig_Name(t *testing.T) {
	t.Parallel()
	f := newConfigFixture(t)
	f.Equal("config", "config")
}

func TestConfig_TTL(t *testing.T) {
	f := newConfigFixture(t)
	_ = os.Setenv("TTL", "30s")
	f.Equal("30s", os.Getenv("TTL"))
}
```

The suggested fix is to pass the configuration as a parameter. This suite does that, and drops `os.Setenv`:

```go
type service struct{ ttl string }

func (s *service) Ready() bool { return s.ttl != "" }

type ConfigSuite struct{ suite.Suite }

func (s *ConfigSuite) TestReady() {
	svc := &service{ttl: "30s"}
	s.True(svc.Ready())
}

func (s *ConfigSuite) TestName() {
	s.Equal("config", "config")
}

func TestConfig(t *testing.T) { suite.Run(t, new(ConfigSuite)) }
```

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr: `wrote 1 file`. `TestConfig_Ready` is parallel:

```go
func TestConfig_Ready(t *testing.T) {
	t.Parallel()
	f := newConfigFixture(t)
	svc := &service{ttl: "30s"}
	f.True(svc.Ready())
}
```

`TestConfig_Name` was in that file and got `t.Parallel()` too. `migrate` exited 0, so the testifylint warning on the original `TestName` did not block the write.

## P013: a relative path

`TestWrites` creates `report.txt` in the working directory. Every test in the package shares that directory.

```go
package report

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
)

type ReportSuite struct{ suite.Suite }

func (s *ReportSuite) TestWrites() {
	s.Require().NoError(os.WriteFile("report.txt", []byte("ok"), 0o600))
	data, err := os.ReadFile("report.txt")
	s.NoError(err)
	s.Equal("ok", string(data))
}

func TestReport(t *testing.T) { suite.Run(t, new(ReportSuite)) }
```

```sh
unsuite analyze ./files
```

Exit status 1. The suite is `convertible=true` and `TestWrites` is `parallel=false`. The P013 finding, in full:

```text
P013 blocks-parallel ReportSuite.TestWrites (files/report_test.go:13:22): calls os.WriteFile with relative path "report.txt", which creates, changes or removes files in the working directory every test in the package shares.
  Suggested fix: Build the path from t.TempDir() so each test writes its own files.
  Rule: docs/rules/P013.md
```

The same stdout also contained the suite header, a `testifylint/require-error` warning on `s.NoError`, and the closing line about `--verify`.

```sh
unsuite migrate --write ./files
```

Exit status 1. Stderr: `wrote 1 file`. The converted test has no `t.Parallel()`:

```go
func TestReport_Writes(t *testing.T) {
	f := newReportFixture(t)
	f.Require().NoError(os.WriteFile("report.txt", []byte("ok"), 0o600))
	data, err := os.ReadFile("report.txt")
	f.NoError(err)
	f.Equal("ok", string(data))
}
```

Build the path from `t.TempDir()`. Reading a relative path is not this rule. A path that starts at `t.TempDir()` is not reported.

```go
func (s *ReportSuite) TestWrites() {
	path := filepath.Join(s.T().TempDir(), "report.txt")
	s.Require().NoError(os.WriteFile(path, []byte("ok"), 0o600))
	data, err := os.ReadFile(path)
	s.NoError(err)
	s.Equal("ok", string(data))
}
```

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr: `wrote 1 file`. The call `s.T().TempDir()` is inside the test method, so the rewrite uses the test's `t`:

```go
func TestReport_Writes(t *testing.T) {
	t.Parallel()
	f := newReportFixture(t)
	path := filepath.Join(t.TempDir(), "report.txt")
	f.Require().NoError(os.WriteFile(path, []byte("ok"), 0o600))
	data, err := os.ReadFile(path)
	f.NoError(err)
	f.Equal("ok", string(data))
}
```

## R001: a base that cannot be shared

`UserSuite` embeds a pointer to `Base`. A shared fixture needs a value embed of a base declared in the same package. `analyze` still marks `Base` itself convertible, because the type embeds `suite.Suite` and has no tests. `migrate` then refuses both.

```go
package users

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type Base struct{ suite.Suite }

// UserSuite embeds a pointer to Base. A shared fixture needs a value embed.
type UserSuite struct{ *Base }

func (s *UserSuite) TestName() { s.Equal("ann", "ann") }

func TestUser(t *testing.T) { suite.Run(t, new(UserSuite)) }
```

```sh
unsuite analyze ./embed
```

Exit status 0. Stdout:

```text
suite Base (embed/user_test.go:9:6) convertible=true
  field Suite suite.Suite (embed/user_test.go:9:25)
suite UserSuite (embed/user_test.go:12:6) convertible=false
  test UserSuite.TestName (embed/user_test.go:14:1) parallel=false reads=[] writes=[] calls=[]
test TestUser (embed/user_test.go:16:1)
  parallel=true
R001 report UserSuite (embed/user_test.go:12:25): Embedded custom base suite is left unchanged: only a base suite declared in this package, embedded by value and itself embedding suite.Suite, converts.
  Suggested fix: Embed the base by value from this package, or replace it with a direct suite.Suite embedding and move its fields and methods onto this suite.
  Rule: docs/rules/R001.md
testifylint/useless-assert warning UserSuite.TestName (embed/user_test.go:14:34): useless-assert: asserting of the same variable
  Suggested fix: Follow the upstream analyzer's recommendation.
  Rule: https://github.com/Antonboom/testifylint
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

A `report` finding does not, by itself, make `analyze` exit 1. `UserSuite` is `convertible=false`, so `migrate` will not rewrite it.

```sh
unsuite migrate ./embed
```

Exit status 1. Stdout was empty. Stderr:

```text
unchanged suite Base (embed/user_test.go:9:6)
  rewrite: Base is used outside its methods in embed/user_test.go; move that use into a test or helper method first
unchanged suite UserSuite (embed/user_test.go:12:6)
  R001: Embedded custom base suite is left unchanged: only a base suite declared in this package, embedded by value and itself embedding suite.Suite, converts.
```

`user_test.go` was not modified. The `rewrite` line is the rewriter refusing `Base`, because the pointer embed uses the type outside its methods. The `R001` line is the rule. The suggested fix on the finding is to embed the base by value, or to drop the base and embed `suite.Suite` directly.

Embedding by value, with only `SetupTest` on the base, converts. `BaseSuite` becomes `baseFixture`, and `UserSuite` embeds it:

```go
type BaseSuite struct {
	suite.Suite
	name string
}

func (s *BaseSuite) SetupTest() { s.name = "ann" }

type UserSuite struct{ BaseSuite }

func (s *UserSuite) TestName() { s.Equal("ann", s.name) }

func TestUser(t *testing.T) { suite.Run(t, new(UserSuite)) }
```

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr: `wrote 2 files`. The test:

```go
func TestUser_Name(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	f.Equal("ann", f.name)
}
```

`userFixture` embeds `*baseFixture`, and `newUserFixture` calls `newBaseFixture`. The shape of a base shared by several suites is in [base-suite.md](base-suite.md). The rule text is [R001](../rules/R001.md).

## P004: a test writes a field SetupSuite published

`SetupSuite` sets `Values`. `TestDirect` replaces it, and `TestHelper` replaces it through `change`. The file is `sample_test.go`.

```go
package setupwrite

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type SetupWriteSuite struct {
	suite.Suite
	Values []int
}

func (s *SetupWriteSuite) SetupSuite() { s.Values = []int{1} }
func (s *SetupWriteSuite) TestDirect() { s.Values = []int{2} }
func (s *SetupWriteSuite) TestHelper() { s.change(); s.change() }
func (s *SetupWriteSuite) change()     { s.Values = []int{3} }
func TestSetupWrite(t *testing.T)      { suite.Run(t, new(SetupWriteSuite)) }
```

```sh
unsuite analyze .
```

Exit status 0. The suite is `convertible=false`. Both tests are `parallel=false`. A `report` finding does not, by itself, make `analyze` exit 1. Stdout:

```text
suite SetupWriteSuite (sample_test.go:8:6) convertible=false
  entry point test TestSetupWrite (sample_test.go:17:1)
  field Suite suite.Suite (sample_test.go:9:8)
  field Values []int (sample_test.go:10:2)
  hook SetupSuite (sample_test.go:13:1) reads=[] writes=[Values] calls=[]
  helper change (sample_test.go:16:1) reads=[] writes=[Values] calls=[]
  test SetupWriteSuite.TestDirect (sample_test.go:14:1) parallel=false reads=[] writes=[Values] calls=[]
  test SetupWriteSuite.TestHelper (sample_test.go:15:1) parallel=false reads=[] writes=[] calls=[change]
P004 report SetupWriteSuite.TestDirect (sample_test.go:14:1): Write to suite field Values changes shared state initialized by SetupSuite.
  Suggested fix: Initialize Values separately for each test in SetupTest, or keep the SetupSuite value read-only.
  Rule: docs/rules/P004.md
P004 report SetupWriteSuite.TestHelper (sample_test.go:16:1): Write to suite field Values changes shared state initialized by SetupSuite.
  Suggested fix: Initialize Values separately for each test in SetupTest, or keep the SetupSuite value read-only.
  Rule: docs/rules/P004.md
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

```sh
unsuite migrate .
```

Exit status 1. Stdout was empty. Stderr:

```text
unchanged suite SetupWriteSuite (sample_test.go:8:6)
  P004: Write to suite field Values changes shared state initialized by SetupSuite.
  P004: Write to suite field Values changes shared state initialized by SetupSuite.
```

The file was not modified. The suggested fix is the edit: set `Values` in `SetupTest`, or stop writing it after setup.

A test that only reads a field another test writes is [P006](../rules/P006.md). The suite still converts. The reading test does not get `t.Parallel()`. That run is in [verify.md](verify.md).
