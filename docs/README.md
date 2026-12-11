# unsuite documentation

unsuite rewrites testify suites into plain Go tests and adds `t.Parallel()` only where its rules allow it. These pages are the user docs. [AGENTS.md](../AGENTS.md) is the contributor guide.

## Start here

| Page | What it covers |
| --- | --- |
| [Tutorial](tutorial.md) | One suite, from `suite.Run` to a fixture, in four steps |
| [How-to](how-to.md) | Analyze, migrate with `--verify`, trust a package, run under `go vet`, toolchain mismatch |
| [CLI reference](cli.md) | Every command and flag, `.unsuite.yaml`, exit status, rules, `go vet` |
| [Why it works this way](explanation.md) | Load, discover, analyze, plan, rewrite, optional stdlib assertions, verify. Fixtures, `t.Parallel()`, what stays unchanged, JSON schema |
| [FAQ](faq.md) | Skipped packages, toolchain mismatch, testify/mock, kept assertions, exit code 1 |

## Examples

[examples/README.md](examples/README.md) is one line per example, saying when to read it. Each page has a testify suite or plain tests, the command, the output from that run, and the file unsuite wrote.

| Page | Scenario |
| --- | --- |
| [SetupTest and TearDownTest](examples/setup-test.md) | One fixture per test, teardown in `t.Cleanup` |
| [SetupSuite and TearDownSuite](examples/setup-suite.md) | Shared setup once, and the per-test fallback |
| [Subtests](examples/subtests.md) | `s.Run`, `SetupSubTest`, `TearDownSubTest`, and a test that calls `SetupTest` itself |
| [Embedded base suite](examples/base-suite.md) | Several suites embed one base, which becomes `baseFixture` |
| [Stdlib assertions](examples/stdlib-assertions.md) | `--assert=stdlib`, including assertions that stay testify |
| [Ordinary tests](examples/parallelize.md) | `--parallelize` |
| [Subtests on an ordinary test](examples/ordinary-subtests.md) | A direct `t.Run` that must stay sequential |
| [Suites and tests left alone](examples/unchanged.md) | P001, P004, P013, and R001, and the edit that clears each one |
| [Verify](examples/verify.md) | `--verify` rolls a package back, or keeps a flaky test sequential |
| [JSON for CI and agents](examples/json.md) | `--json` |
| [Names the rewrite produces](examples/names.md) | File, fixture, constructor, and test names, and a collision |

## Reference

| Page | What it covers |
| --- | --- |
| [Plan schema](plan-schema.md) | The JSON plan `migrate` builds before it edits |
| [Analysis schema](rules/schema.md) | The JSON `analyze --json` prints |
| [Compact report schema](summary-schema.md) | Grouped findings, identities, effects, and migration outcomes |
| [Agent snippet](agents.md) | A section to paste into a repository's `AGENTS.md` |
| [Benchmark corpus](../bench/README.md) | Pinned repositories and how to reproduce the numbers |

## Rules

Own rules are one page each. P003 and P005 are retired and are never emitted.

| Rule | Severity | What it stops |
| --- | --- | --- |
| [P001](rules/P001.md) | blocks-parallel | Environment changes (`os.Setenv`, `t.Setenv`, and the rest) |
| [P002](rules/P002.md) | blocks-parallel | Working-directory changes |
| [P004](rules/P004.md) | report | A test writes a field `SetupSuite` initialized. The suite stays a suite |
| [P006](rules/P006.md) | blocks-parallel | A test reads a field another test writes. The suite still converts |
| [P007](rules/P007.md) | warning | A call into a package that was not analyzed. The test stays sequential |
| [P008](rules/P008.md) | error | A fixture uses the parent test's `t` inside a subtest |
| [P009](rules/P009.md) | report | A method name is a misspelled hook testify would skip |
| [P010](rules/P010.md) | blocks-parallel | Parallel children capture a resource the parent created |
| [P011](rules/P011.md) | blocks-parallel | A write through a shared `*sql.DB` or pgx pool |
| [P012](rules/P012.md) | blocks-parallel | A write to a package-level variable |
| [P013](rules/P013.md) | blocks-parallel | A file create, change, or remove through a relative path |
| [R001](rules/R001.md) | report | An embedded base suite that cannot become a shared fixture |
| [R002](rules/R002.md) | report | A hook implemented only through embedding |
| [R003](rules/R003.md) | report | `BeforeTest` or `AfterTest` uses its name parameters |
| [R004](rules/R004.md) | report | `TearDownSuite` without a convertible `SetupSuite` |
| [R005](rules/R005.md) | warning, or blocks-parallel | `testify/mock`. Blocks parallel only when `SetupSuite` creates the mock |
| [R006](rules/R006.md) | report | The `suite.Run` entry point does more than run the suite |
