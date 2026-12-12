# FAQ

## A package was skipped

A package that does not load or type-check is left out. The packages that do load are still analyzed. `analyze` and `migrate` exit 1.

This module has a good package, `ok`, and `bad`, which does not type-check:

```sh
unsuite analyze ./...
```

Exit status 1. Stdout is the report for `ok`. Stderr:

```text
skipped package example.com/skip/bad: it does not load: /tmp/unsuite-docs/skip/bad/bad_test.go:6:14: cannot use "not an int" (untyped string constant) as int value in variable declaration
```

The path is the module directory used for this run. `--json` puts the same package and error in `skipped` and does not repeat it on stderr. If every matched package fails to load, or a pattern matches nothing, the command exits 2 instead of skipping.

Fix the load error, or narrow the pattern to the packages that load.

## The toolchain is too old

unsuite must be built with a Go at least as new as the module it reads. Both failures are exit status 2. The captured `go.mod` error, and the message unsuite prints when its own toolchain is older, are in [how-to.md](how-to.md). Rebuild with the module's toolchain or a newer one:

```sh
GOTOOLCHAIN=go1.27 go install github.com/Go-Unsuite/unsuite/cmd/unsuite@latest
```

Use the version the error names.

## testify/mock stays

unsuite does not replace `testify/mock` with a fake. A mock created in `SetupTest` or in the test belongs to that fixture after conversion. The finding is a warning, and the test can still be parallel.

`NotifySuite` builds a `sender` in `SetupTest` and sets an expectation:

```go
func (s *NotifySuite) SetupTest() {
	s.sender = &sender{}
	s.sender.On("Send", "ann").Return(nil)
}
```

```sh
unsuite analyze .
```

Exit status 0. The suite is `convertible=true` and `TestSend` is `parallel=true`. One finding is below. The same run also reported R005 at the other mock call sites, and `testifylint/require-error`.

```text
R005 warning NotifySuite (notifier_test.go:16:6): Use of testify/mock is left in place; each converted test builds its own mock in its fixture.
  Suggested fix: No change needed; replace testify/mock with a per-test fake later if you want plain Go tests.
  Rule: docs/rules/R005.md
```

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stderr: `wrote 2 files`. The suite moved to `notify_test.go`. `notifier_test.go` kept the mock type:

```go
type sender struct{ mock.Mock }

func (s *sender) Send(to string) error {
	return s.Called(to).Error(0)
}
```

The test builds its own sender inside the fixture and still calls the mock:

```go
func TestNotify_Send(t *testing.T) {
	t.Parallel()
	f := newNotifyFixture(t)
	assert.NoError(t, f.sender.Send("ann"))
	f.sender.AssertExpectations(t)
}
```

A mock that `SetupSuite` stores on the suite is shared. That finding is `blocks-parallel`, the suite still converts, and its tests stay sequential. See [rules/R005.md](rules/R005.md).

## An assertion was kept

`--assert=stdlib` rewrites testify assertions in files this run already changed. `require` becomes `t.Fatalf`. `assert` becomes `t.Errorf`. Calls with no standard-library form that returns the same result stay testify, and the command exits 1.

The price suite in [examples/stdlib-assertions.md](examples/stdlib-assertions.md) rewrote `Equal` and `Require().Greater`, and kept two calls. Stderr:

```text
kept assert.ElementsMatch (price_test.go:18:2): no standard library form gives the same result; rewrite it by hand or keep testify
kept assert.Nil (price_test.go:20:2): Nil on any also treats a typed nil inside an interface as nil, which == nil does not
wrote 1 file
```

`assert.Nil` on an `any` stays because testify treats a typed nil inside an interface as nil, and `== nil` does not. The file was still written. Decide each leftover by hand.

## What exit code 1 means

Exit 1 means the report needs a person. It does not mean the command crashed, and it does not mean every write was discarded.

| Command | Exit 1 when |
| --- | --- |
| `analyze` | A finding has severity `error` or `blocks-parallel`, or a matched package was skipped |
| `migrate` | A suite was left unchanged, `--verify` rejected a package, a test was kept sequential after a parallel failure, a package was skipped, `--assert=stdlib` kept an assertion, or analysis has an `error` or `blocks-parallel` finding |

A `report` finding does not, by itself, fail `analyze`. It does stop conversion, so `migrate` exits 1. A P007 warning does not fail `analyze`. It keeps that test sequential. The test's `can_run_in_parallel` field is the source of truth.

On `migrate --write`:

- A package in `verification` is not written.
- A test in `flaky` is written without `t.Parallel()`.
- A `blocks-parallel` finding still allows the suite to convert. The affected test has no `t.Parallel()`. Exit status is 1. [examples/unchanged.md](examples/unchanged.md) shows this for P001 and P013.
- Kept assertions are still written. Exit status is 1.

Exit 2 is a tool error: bad flags, a pattern that matches nothing, a bad `.unsuite.yaml`, a toolchain newer than the binary, or `--style=functions`. Stderr has the message. With `--json`, stdout also has an error document. A write failure can leave some files applied; inspect `written` in that error document.

## Other messages

| What you see | What to do |
| --- | --- |
| `flags go before patterns` | Put every flag before the package patterns. `unsuite migrate . --json` exits 2 with `flags go before patterns: "--json"`. |
| `--dry-run and --write cannot be used together` | Drop one of them. The default is a preview. |
| `--style=functions is not implemented; use fixture` | Stay on `fixture`. The same message appears when `.unsuite.yaml` sets `style: functions` including a run with no changes. |
| `Using default assert=testify` | Printed on `migrate` to stderr when stdout is a terminal, `--assert` was not passed, and `.unsuite.yaml` does not set it. `UNSUITE_TERMINAL=0` suppresses it. |
| `.unsuite.yaml: duplicate setting "assert"` | A key appears twice. Exit 2. Nothing is written. |
| `.unsuite.yaml: unrecognized setting "unknown"` | The only keys are `assert` and `style`. Exit 2. |
| Empty diff and exit 1 | A blocker, an unchanged suite, or a skipped package. Read stderr and, with `--json`, `diagnostics`. |
| `unchanged package <pkg>: go test failed and the baseline passed` | `--verify` refused to write that package. The lines under it are the `go test` output. |
| A `flaky` entry, or stderr that names a test and a `-test.shuffle` seed | The package was written. Those tests have no `t.Parallel()`. Replay with the reported seed. [examples/verify.md](examples/verify.md) shows a run. |
