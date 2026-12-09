# unsuite

unsuite is an open-source Go command-line tool that rewrites testify suite tests into plain Go tests. Each test gets its own fixture, and the tool adds t.Parallel() only where analysis finds nothing unsafe. The analyze command reports each suite's convertibility and each test's parallel-safety blockers, including flakylint and testifylint checks. The migrate command shows a dry-run diff or writes the changes. It can also parallelize ordinary tests and convert assertions to the standard library. Output is text or stable JSON so agents can drive it.

## Run

```sh
go run ./cmd/unsuite analyze ./...
```

## Test

```sh
go test ./...
```

## Analysis and go vet

Analyze includes the upstream flakylint and testifylint analyzers. Findings use
`tool/check` rule ids and link to the source tool. All enabled flakylint checks
(eventuallyeffect, exitfatal, hardport, httptestclose, maporder, parallelglobal,
and sleepassert) have `blocks-parallel` severity and cause exit status 1.
Testifylint checks, including expected-actual, are warnings and do not change
parallel or conversion eligibility.

P012 detects shared package-variable writes even before a test calls
`t.Parallel()`, including writes through helpers. A matching upstream
parallelglobal finding at the same position is reported once as P012.
P013 detects files a test creates, changes or removes through a relative
path, constant or held in an initialized package variable, which parallel tests in the package share.
P003 and P005 remain retired.

The exported `analyzer.Analyzer` is a standard Go analysis pass for all active
own rules: P001, P002, P004, and P006 through P013. It can be used by
golangci-lint integrations. The separate unsuitevet program runs it under vet:

```sh
go build -o /tmp/unsuitevet ./cmd/unsuite-vet
go vet -vettool=/tmp/unsuitevet ./...
```

Imported-helper diagnostics use a valid caller location in the analysis pass
and retain the helper's source location in the diagnostic message.

## Migrate

`unsuite migrate [packages]` converts eligible testify suites (default `./...`).
It prints a unified diff by default; `--write` applies it. `--json` reports the
settings, rewrite plan, unchanged suites with reasons, and per-file diffs.
`--suite=<regex>` limits which suites convert, and `--parallelize` also adds
`t.Parallel()` to eligible ordinary tests and their direct table subtests
(see `docs/plan-schema.md` for when a subtest qualifies). Exit status is 1
when a suite stays
unchanged or analysis finds blockers.

testify's assert, require, suite, and mock packages are trusted by default, so calls
into them (and the packages they call) do not raise P007.
`--style=functions` is not implemented yet; a run that would change code with
it fails without writing.

`--assert=stdlib` (or `assert: stdlib` in `.unsuite.yaml`) also rewrites the
testify assertions in every test file the run changes into plain checks, such
as `if n != 3 { t.Errorf("n = %v, want 3", n) }`, with `t.Fatalf` for
`require`. Types pick the comparison testify actually makes: `!=` for basic
values, `bytes.Equal` for `[]byte`, `reflect.DeepEqual` otherwise. A generated
fixture whose assertions are all rewritten loses its embedded `Assertions` and
`Require()`. Assertions without an exact equivalent (`ElementsMatch`,
`JSONEq`, `Eventually`, `Nil` on an interface, an assertion whose result is
used, and others) stay testify and are listed under `assertions` in the JSON
output, with the reason, at their position in the rewritten file; the exit
status is then 1. The spec's fixture assertion methods backed by the standard
library were not built: inline checks report the failing line directly.

`SetupSuite` runs once per package through `sync.Once`, and `TearDownSuite`
moves to a generated `TestMain`, when their bodies allow it; otherwise both run
per test and the plan's `suite_setup_per_test` says why (see
`docs/plan-schema.md`).

Each suite moves to its own file, named after the suite; a source file left
with only its package clause is removed. `s.Run(name, func() {...})` becomes
`t.Run` with the fixture pointed at the subtest's `t`, and a test that calls
`s.SetupTest()` itself keeps `SetupTest` as a fixture method.
`SetupSubTest` and `TearDownSubTest` become fixture methods that each converted
`s.Run` calls, in testify's order. A base suite that several suites embed
(`type UserSuite struct{ BaseSuite }`) becomes a shared `baseFixture` with
`newBaseFixture(t)`, which each derived fixture embeds, so its setup and
helpers stay written once (see `docs/rules/R001.md`). Mocks from
`testify/mock` stay in place (see `docs/rules/R005.md`).

`--verify` checks each changed package with `go vet` and
`go test -race -shuffle=on -count=<--count>` before anything is written, using
`-overlay` so the working tree is untouched. When a test fails only after
this run made it parallel, it is made sequential again, the package is
verified once more, and the test is listed under `flaky` with the failing
`-test.shuffle` seed. Packages that still fail are left unchanged and listed
under `verification`, with the go command output and whether the original
package fails too.

Agents: see [docs/agents.md](docs/agents.md) for a snippet to paste into your
repository's `AGENTS.md`. Contributors: see [AGENTS.md](AGENTS.md).
