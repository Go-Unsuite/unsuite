# --verify

`--verify` runs `go vet` and `go test -race -shuffle=on` on an overlay. The working tree is still the original files during that run. A package that fails is not written. A test that fails only once it is parallel is written without `t.Parallel()`, and the package is kept.

## A package that is rolled back

`SequenceSuite` passes under testify because `TestFirst` and `TestSecond` share one struct and run in that order. `TestSecond` reads `step`, which only `TestFirst` writes. That is P006. The suite can still convert. `TestSecond` must not get `t.Parallel()`. After conversion each test has its own fixture, so `TestSecond` sees `step == 0` and fails. `--verify` catches that and leaves the file alone.

```go
package ordered

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// SequenceSuite passes only because testify runs TestFirst, then TestSecond,
// on one shared struct. A per-test fixture starts TestSecond at zero.
type SequenceSuite struct {
	suite.Suite
	step int
}

func (s *SequenceSuite) TestFirst()  { s.step = 2 }
func (s *SequenceSuite) TestSecond() { s.Equal(2, s.step) }

func TestSequence(t *testing.T) { suite.Run(t, new(SequenceSuite)) }
```

```sh
unsuite analyze ./ordered
```

Exit status 1. Stdout:

```text
suite SequenceSuite (ordered/ordered_test.go:11:6) convertible=true
  entry point test TestSequence (ordered/ordered_test.go:19:1)
  field Suite suite.Suite (ordered/ordered_test.go:12:8)
  field step int (ordered/ordered_test.go:13:2)
  test SequenceSuite.TestFirst (ordered/ordered_test.go:16:1) parallel=true reads=[] writes=[step] calls=[]
  test SequenceSuite.TestSecond (ordered/ordered_test.go:17:1) parallel=false reads=[step] writes=[] calls=[]
P006 blocks-parallel SequenceSuite.TestSecond (ordered/ordered_test.go:17:1): Read of suite field step depends on side effects of TestFirst and therefore on test execution order.
  Suggested fix: Initialize step in a setup hook or in this test instead of relying on another test.
  Rule: docs/rules/P006.md
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

A dry run still prints the rewrite. P006 is a blocker, so the status is 1.

```sh
unsuite migrate ./ordered
```

Stdout moves the suite to `sequence_test.go` and deletes `ordered_test.go`. `TestSequence_First` calls `t.Parallel()`. `TestSequence_Second` does not:

```diff
--- a/ordered/ordered_test.go
+++ /dev/null
@@ -1,19 +0,0 @@
-package ordered
-
-import (
-	"testing"
-
-	"github.com/stretchr/testify/suite"
-)
-
-// SequenceSuite passes only because testify runs TestFirst, then TestSecond,
-// on one shared struct. A per-test fixture starts TestSecond at zero.
-type SequenceSuite struct {
-	suite.Suite
-	step int
-}
-
-func (s *SequenceSuite) TestFirst()  { s.step = 2 }
-func (s *SequenceSuite) TestSecond() { s.Equal(2, s.step) }
-
-func TestSequence(t *testing.T) { suite.Run(t, new(SequenceSuite)) }
--- /dev/null
+++ b/ordered/sequence_test.go
@@ -0,0 +1,37 @@
+package ordered
+
+import (
+	"testing"
+
+	"github.com/stretchr/testify/assert"
+	"github.com/stretchr/testify/require"
+)
+
+// sequenceFixture passes only because testify runs TestFirst, then TestSecond,
+// on one shared struct. A per-test fixture starts TestSecond at zero.
+type sequenceFixture struct {
+	*assert.Assertions
+	t    *testing.T
+	step int
+}
+
+func newSequenceFixture(t *testing.T) *sequenceFixture {
+	t.Helper()
+	f := &sequenceFixture{Assertions: assert.New(t), t: t}
+	return f
+}
+
+func (f *sequenceFixture) Require() *require.Assertions {
+	return require.New(f.t)
+}
+
+func TestSequence_First(t *testing.T) {
+	t.Parallel()
+	f := newSequenceFixture(t)
+	f.step = 2
+}
+
+func TestSequence_Second(t *testing.T) {
+	f := newSequenceFixture(t)
+	f.Equal(2, f.step)
+}
```

That second file is what `--verify` tests, through an overlay. It is not written yet.

```sh
unsuite migrate --verify ./ordered
```

Exit status 1. Stdout was empty. Stderr:

```text
unchanged package ordered: go test failed and the migration broke it
  -test.shuffle 1796832486374592000
  --- FAIL: TestSequence_Second (0.00s)
      sequence_test.go:36: 
          	Error Trace:	/tmp/unsuite-docs/verify/ordered/sequence_test.go:36
          	Error:      	Not equal: 
          	            	expected: 2
          	            	actual  : 0
          	Test:       	TestSequence_Second
  FAIL
  FAIL	example.com/verify/ordered	0.299s
  FAIL
```

The path in the trace is the module directory used for this run. `ordered_test.go` was unchanged. The failure is `expected: 2` and `actual: 0`: the new fixture does not see the write from `TestFirst`.

A separate `migrate --write --verify --json ./ordered` recorded the same kind of failure under `verification`, with `package` `ordered`, `step` `test`, and `already_failing` false. `changes` was `[]` and `flaky` was `[]`. The `-test.shuffle` seed differed, because it was a different run. `already_failing` false means the original package passed `go test`. P006's suggested fix is the edit to make: set `step` in the test that reads it, or in a setup hook.

Removing `t.Parallel()` would not make `TestSequence_Second` pass. The test was already sequential in the plan, and the fixture is still a fresh value. That is why the result is `verification` and not `flaky`.

## A test kept sequential

`TestOwner` and `TestWriter` share one file under `os.TempDir()`. The path is built at run time, so P013 does not see it. Run one at a time, `TestOwner` still reads `owner`. Run together, `TestWriter` replaces the file while `TestOwner` is waiting. `--verify` runs them with `-race` and `-shuffle=on`, sees the failure, and writes `TestOwner` without `t.Parallel()`.

```go
package flaky

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestOwner and TestWriter share one file. Run one at a time, TestOwner
// still sees "owner". Run together, TestWriter replaces the file while
// TestOwner is waiting. Nothing in the source tells analysis about that file.
var (
	ready = make(chan struct{})
	done  = make(chan struct{})
)

func sharedFile() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("unsuite-docs-flaky-%d", os.Getpid()))
}

func TestOwner(t *testing.T) {
	if err := os.WriteFile(sharedFile(), []byte("owner"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(ready)
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	got, err := os.ReadFile(sharedFile())
	if err != nil || string(got) != "owner" {
		t.Fatalf("file = %q, %v; want owner", got, err)
	}
}

func TestWriter(t *testing.T) {
	select {
	case <-ready:
	case <-time.After(time.Second):
	}
	if err := os.WriteFile(sharedFile(), []byte("writer"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(done)
}

func TestIndependent(t *testing.T) {
	if 2*2 != 4 {
		t.Fatal("math")
	}
}
```

These are ordinary tests, so the command needs `--parallelize`.

```sh
unsuite migrate --parallelize --write --verify --json ./flaky
```

Exit status 1. The `flaky` array from that document, pretty-printed (the tool prints one line):

```json
[
  {
    "package": "flaky",
    "tests": [
      "TestOwner"
    ],
    "seed": "1796832280297444000",
    "output": "-test.shuffle 1796832280297444000\n--- FAIL: TestOwner (0.00s)\n    flaky_test.go:35: file = \"writer\", <nil>; want owner\nFAIL\nFAIL\texample.com/verify/flaky\t0.245s\nFAIL\n"
  }
]
```

Omitted from the same document: `plan`, `changes` (one file, the result below), and `settings`. `settings.parallelize`, `settings.write`, and `settings.verify` were true. `diagnostics` and `verification` were empty. An empty `assertions` list is `[]` with or without `--verify`. `unsuite migrate --json --verify .` on the cart suite printed `"assertions": []`.

Replay the failure with the seed, before forcing `t.Parallel()` back on:

```sh
go test -race -shuffle=1796832280297444000 ./flaky -run TestOwner
```

The file that was written keeps `TestOwner` sequential. `TestWriter` and `TestIndependent` are parallel:

```go
func TestOwner(t *testing.T) {
	if err := os.WriteFile(sharedFile(), []byte("owner"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(ready)
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	got, err := os.ReadFile(sharedFile())
	if err != nil || string(got) != "owner" {
		t.Fatalf("file = %q, %v; want owner", got, err)
	}
}

func TestWriter(t *testing.T) {
	t.Parallel()
	select {
	case <-ready:
	case <-time.After(time.Second):
	}
	if err := os.WriteFile(sharedFile(), []byte("writer"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(done)
}

func TestIndependent(t *testing.T) {
	t.Parallel()
	if 2*2 != 4 {
		t.Fatal("math")
	}
}
```

The rest of `flaky_test.go` (`sharedFile`, the channels, the comment) was unchanged.
