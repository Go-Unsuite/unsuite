# Suite-to-Parallel Migration Tool — Project Spec

Nov 9, 2026 · @Michael Chau

## Summary

`unsuite` (working name) is an open-source Go CLI that rewrites testify `suite` tests into plain, parallel-safe Go tests built on helpers and `t.Cleanup`. It converts what it can prove safe and reports precisely what it cannot.

Beyond suites, it parallelizes ordinary testify tests where safe (`--parallelize`) and can convert testify assertions to the standard library (`--assert=stdlib`), making it a general "modernize Go tests" migrator.

The problem: testify suites share one mutable struct across all test methods, so they cannot safely use `t.Parallel()`. The upstream request ([stretchr/testify#187](https://github.com/stretchr/testify/issues/187)) has been open for years, and maintainers have said fixing it needs breaking changes. Existing parallel-suite forks are small and mostly unmaintained. Modern Go (`t.Cleanup`, `t.TempDir`, `t.Setenv`, `t.Context`) makes suites largely unnecessary.

Goals, in priority order:

1. **Portfolio value:** a finished, well-engineered Go tool showing `go/ast` rewriting, static analysis, and concurrency judgment.
2. **Adoption:** teams with large testify suite codebases use it to migrate, including agent-driven migrations.
3. **Optional revenue:** a later paid tier under inspectedbyai.com, only if adoption shows demand.

## Scope and non-goals

v1 targets testify-based tests on Go 1.22+ codebases: suite removal, parallelization of any test, and optional stdlib assertions. `testify/mock` stays in place.

**In scope for v1:**

- `analyze`: scan packages, report each suite's convertibility and every test's parallel-safety blockers, including integrated flakylint and testifylint passes.
- `migrate`: rewrite convertible suites into plain tests, as a dry-run diff by default.
- `migrate --parallelize`: add `t.Parallel()` to non-suite tests (and their table subtests) that have no blockers.
- Per-test fixtures generated from suite fields and `SetupTest`/`TearDownTest`.
- `SetupSuite`/`TearDownSuite` converted to a shared, read-only fixture.
- Human-readable and JSON output.

**Non-goals for v1:**

- Converting `testify/mock`. Mock usage is reported and left in place.
- A new suite library or runtime dependency. Output is standard-library Go plus, by default, testify `assert`/`require`.
- Other test frameworks (Ginkgo, GoConvey) or other languages.
- Guessing. Anything not provably safe is left unchanged and reported.
- Hosted services or a paid tier.

## Target output pattern

Every converted test owns a fresh fixture: a per-test copy of the suite struct that embeds testify's assertions and holds `t`. Suite calls keep their shape (`s.Equal` becomes `f.Equal`, `s.AssertValidReward` becomes `f.AssertValidReward`), so test bodies stay flat and diffs stay small, without shared state.

Before:

```go
type RewardsSuite struct {
    suite.Suite
    db  *sql.DB
    svc *loyalty.Service
}

func (s *RewardsSuite) SetupTest() {
    s.db = testdb.Open()
    s.svc = loyalty.New(s.db)
}

func (s *RewardsSuite) TearDownTest() { s.db.Close() }

func (s *RewardsSuite) AssertValidReward(r loyalty.Reward) {
    s.NotEmpty(r.ID)
    s.True(r.ExpiresAt.After(time.Now()))
}

func (s *RewardsSuite) TestGrantsReward() {
    r, err := s.svc.Grant("u1")
    s.Require().NoError(err)
    s.AssertValidReward(r)
}

func TestRewardsSuite(t *testing.T) { suite.Run(t, new(RewardsSuite)) }
```

After:

```go
type rewardsFixture struct {
    *assert.Assertions
    t   *testing.T
    db  *sql.DB
    svc *loyalty.Service
}

func newRewardsFixture(t *testing.T) *rewardsFixture {
    t.Helper()
    f := &rewardsFixture{Assertions: assert.New(t), t: t}
    f.db = testdb.Open()
    f.svc = loyalty.New(f.db)
    t.Cleanup(func() { f.db.Close() })
    return f
}

func (f *rewardsFixture) Require() *require.Assertions { return require.New(f.t) }

func (f *rewardsFixture) AssertValidReward(r loyalty.Reward) {
    f.t.Helper()
    f.NotEmpty(r.ID)
    f.True(r.ExpiresAt.After(time.Now()))
}

func TestRewards_GrantsReward(t *testing.T) {
    t.Parallel()
    f := newRewardsFixture(t)

    r, err := f.svc.Grant("u1")
    f.Require().NoError(err)
    f.AssertValidReward(r)
}
```

Output rules:

- One test file per former suite (`rewards_test.go`), so the file outline lists exactly that group.
- Test names are `Test<SuiteStem>_<Method>`, so tests sort together in outlines and existing `-run` patterns map predictably.
- Custom suite helper methods become fixture methods with the same name and signature, with `f.t.Helper()` added.
- Inside `t.Run`, the fixture is built from the subtest's `t`, never the parent's, so failures report against the right test.
- `t.Parallel()` is emitted only when the analyzer finds no blockers for that test.
- `--style=functions` instead emits plain `assert.Equal(t, …)` / `require.NoError(t, …)` calls and helpers taking `t`, for teams that prefer it.
- Generated code passes `gofmt` and `go vet` with no manual edits.

## Transformation rules

Each suite construct has one mapping. A construct marked "report" is left unchanged and listed in the output with a reason.

| Suite construct | Plain-Go output (default `--style=fixture`) | v1 handling |
| --- | --- | --- |
| Suite struct fields | Fields on a per-test fixture struct, plus embedded `*assert.Assertions` and `t` | Convert |
| `SetupTest` | Body of `new<Name>Fixture(t)` | Convert |
| `TearDownTest` | `t.Cleanup` registered in the fixture helper | Convert |
| `SetupSuite` | Package-level fixture built once via `sync.Once`, or `TestMain` when it needs process setup | Convert if the result is read-only; otherwise report |
| `TearDownSuite` | `TestMain` after `m.Run()` | Convert when paired with `TestMain` setup; otherwise report |
| `BeforeTest` / `AfterTest` | Inline calls in each generated test | Convert if they use only test name and fixture; otherwise report |
| `SetupSubTest` / `TearDownSubTest` | Fixture helper called inside each `t.Run` with the subtest's `t` | Convert |
| `s.Run(name, fn)` | `t.Run(name, func(t *testing.T) { f := new<Name>Fixture(t); … })` | Convert |
| `s.T()` | `f.t` (or `t` in the test body) | Convert |
| `s.Equal(…)`, `s.NoError(…)` | `f.Equal(…)`, `f.NoError(…)` | Convert |
| `s.Require().X(…)` | `f.Require().X(…)` | Convert |
| Custom suite helper methods (`s.AssertValidReward(r)`) | Fixture methods with the same name and signature | Convert |
| Methods called across tests that mutate suite fields | Fixture method | Convert; mark test non-parallel if shared |
| Embedded custom base suites | Flattened into the fixture | Report in v1; convert in v1.x |
| `suite.SetupAllSuite` and other interfaces implemented indirectly | — | Report |
| Tests relying on method execution order | — | Report; never parallelize |

With `--style=functions`, assertion rows instead emit `assert.Equal(t, …)` and `require.NoError(t, …)`, and helper methods become package functions taking `t` as the first argument.

## Safety analysis

A test gets `t.Parallel()` only when static analysis finds no blocker and, optionally, a dynamic check passes. Conversion and parallelization are separate decisions: a suite can convert cleanly while some of its tests stay sequential.

`analyze` runs our rules plus the analyzers from [flakylint](https://pkg.go.dev/github.com/malikov73/flakylint) and [testifylint](https://github.com/Antonboom/testifylint) as `go/analysis` passes, and merges all findings into one report. We don't reimplement checks those tools already do well; our rules cover what only a migration tool needs: suite state, hook semantics, and fixture correctness.

P008 is an error, not a warning, because the fixture style embeds an assertion object. An assertion object that crosses into a subtest reports failures against the wrong test, a known testify anti-pattern.

| ID | Blocker | Detection | Action |
| --- | --- | --- | --- |
| P001 | `os.Setenv`, `t.Setenv`, `os.Unsetenv` | Call-graph scan of test and helpers | No `t.Parallel()`; suggest moving config to a parameter |
| P002 | `os.Chdir`, `t.Chdir` | Call-graph scan | No `t.Parallel()` |
| P004 | Writes to `SetupSuite` state after setup | Store analysis on the shared fixture | Report; suite not converted |
| P006 | Test depends on prior test's side effects | Field read in test N with write only in test M | Report; never parallelize |
| P007 | Unknown calls into non-analyzed packages that touch globals | Conservative default | Warn; leave sequential unless `--trust` lists the package |
| P008 | Fixture or assertion object built from a parent `t` used inside `t.Run` | Data-flow check on fixture constructor arguments | **Error**; build the fixture from the subtest's `t` |
| P009 | Suite method that looks like a hook but never ran (`SetUpTest`, `TeardownTest`) | Edit-distance match against testify hook names | Report before migration; the hook was silently skipped |
| P010 | Parent-level shared resource or `defer` teardown with parallel subtests | Resource created in parent, captured by children that call `t.Parallel()` | No `t.Parallel()` on children; suggest per-child resource |
| P011 | Shared database handle (`*sql.DB`, pgx pool) written by parallel tests | Write-method calls on a package-level or `SetupSuite` DB handle | No `t.Parallel()`; suggest transaction-per-test (go-txdb) or template databases |

P003 (package-variable writes) and P005 (fixed ports) are retired: flakylint's `parallelglobal` and `hardport` checks cover them, and `analyze` runs those checks directly (see below).

Dynamic verification (`analyze --verify`) runs converted packages with `-race`, `-shuffle=on`, and `-count=N`. A test that fails only under those flags loses its `t.Parallel()` and is reported as flaky with the failing seed.

Static analysis will have false negatives, especially through interfaces and reflection. The tool states this plainly in output and docs, and `--verify` is the backstop.

## Architecture

One Go binary with two commands, built on `golang.org/x/tools` (`go/packages`, `go/analysis`, SSA) and `dst` for comment-preserving rewrites. The analyzer is also published as a standard `go/analysis` pass so it runs inside `golangci-lint` and `go vet -vettool`.

Pipeline for `migrate`:

1. **Load:** `go/packages` loads test packages with full type info.
2. **Discover:** find types embedding `suite.Suite` and their `suite.Run` entry points.
3. **Model:** build a suite model (fields, hooks, test methods, helpers, call graph).
4. **Analyze:** run our rules plus flakylint and testifylint passes per test; decide convert/report and parallel/sequential.
5. **Plan:** produce a rewrite plan per file, serializable to JSON.
6. **Rewrite:** apply the plan with `dst`, preserving comments and formatting.
7. **Verify:** `go build`, `go vet`, and optionally `go test -race -shuffle=on` on changed packages; roll back any package that fails.

Repository layout:

```
cmd/unsuite/          CLI entry point
internal/load/        package loading
internal/model/       suite model and discovery
internal/analysis/    blocker checks (also exported as a go/analysis pass)
internal/plan/        rewrite plan + JSON schema
internal/rewrite/     dst-based code generation
internal/verify/      build/vet/test runner
testdata/             before/after golden fixtures, one dir per case
docs/                 user docs, rule reference (P001…), agent guide
```

Key CLI flags: `--dry-run` (default), `--write`, `--json`, `--verify`, `--count=N`, `--trust=<pkg>`, `--suite=<regex>`.

**Assertion style:** `--assert=testify` (default) rewrites `s.Equal` to `assert.Equal(t, …)`; `--assert=stdlib` emits plain `if got != want { t.Errorf(…) }`, with `t.Fatalf` for `require`. The setting can also live in `.unsuite.yaml` at the repo root; the flag overrides the file. There is no interactive prompt, because agents and CI cannot answer one; in a terminal with neither set, the tool prints which default it used. In stdlib mode, assertions without a clean equivalent (`ElementsMatch`, `JSONEq`, `Eventually`) are reported, not guessed.

**Parallelizing non-suite tests:** `--parallelize` runs the same blocker checks from analyze on every `func TestX(t *testing.T)` and its `t.Run` subtests, and inserts `t.Parallel()` only where none apply. It can run alone or together with suite migration, and `--assert=stdlib` applies to all tests the run touches, not just converted suites.

**Output style:** `--style=fixture` (default) generates fixtures that embed testify assertions and hold `t`, preserving suite-style calls like `f.Equal` and custom helpers like `f.AssertValidReward`. `--style=functions` generates plain calls with `t` passed explicitly. Both are settable in `.unsuite.yaml`. `--assert=stdlib` combined with `--style=fixture` generates fixture assertion methods backed by the standard library.

## Agent-first design

Agents are first-class users: every diagnostic names the file, line, rule, reason, and an exact fix, and every command has stable JSON output. An agent should be able to run a full migration loop from tool output alone.

Diagnostic shape (`--json`):

```json
{
  "rule": "P001",
  "severity": "blocks-parallel",
  "suite": "RewardsSuite",
  "test": "TestExpiresReward",
  "pos": "rewards_test.go:84:2",
  "reason": "calls os.Setenv(\"REWARD_TTL\") via helper setTTL",
  "fix": "pass TTL into loyalty.New via an option; then re-run analyze",
  "docs": "docs/rules/P001.md"
}
```

Commitments:

- **Stable schema:** JSON output is versioned (`"schema": 1`); breaking changes bump the version.
- **Deterministic output:** same input, same plan and diff, so agents can compare runs.
- **Exit codes mean something:** 0 = clean, 1 = blockers found, 2 = tool error.
- **One rule, one page:** `docs/rules/P00N.md` explains why the pattern is unsafe, with a before/after fix.
- **Ship an `AGENTS.md` snippet** users paste into their repo: how to run `analyze`, interpret results, fix blockers, and re-run.
- **The project's own repo has an `AGENTS.md`** covering how to add a rule, add a golden fixture, and run the test suite.

## Validation strategy

The tool's correctness bar: converted tests must pass and keep the same test count as the original suite, on real codebases, not just fixtures.

- **Golden tests:** each case in `testdata/` has `before/`, `after/`, and `diagnostics.json`; `go test ./... -update` regenerates goldens.
- **Behavioral equivalence:** for every golden case, run the before and after packages and compare pass/fail per test name.
- **Analyzer tests:** standard `analysistest` with `// want` annotations for each rule.
- **Real-world corpus:** a CI job clones 10–20 open-source repos that use testify suites, runs `migrate --write --verify`, and records conversion rate, blockers by rule, and test-count parity.
- **Self-hosting:** the tool's own tests are plain parallel Go tests, run with `-race -shuffle=on` in CI.

Success metrics for v1: at least 80% of suites in the corpus convert with zero manual edits, 100% test-count parity on converted suites, and zero cases where a converted test passes but the original failed (or vice versa).

## Benchmarks

The tool must prove three claims with published, reproducible numbers: migrated suites run faster, they are no less correct, and migration takes little human effort. Every release from v1.0 on ships a benchmark report on inspectedbyai.com; numbers in the README link to it.

**Metrics**

| Metric | Definition | v1.0 target |
| --- | --- | --- |
| Wall-clock speedup | Median `go test ./...` time before ÷ after, on the same machine | ≥ 2× on suites with I/O-bound tests; reported honestly when lower |
| Package-level speedup | Per-package before/after time, to show where gains come from | Reported for every package, no target |
| Test-count parity | Tests run after ÷ tests run before | 100% |
| Outcome parity | Tests whose pass/fail result changed after migration | 0 |
| Flake rate | Failures across `-count=20 -race -shuffle=on` runs, before vs after | No increase |
| Conversion rate | Suites converted with zero manual edits ÷ total suites | ≥ 80% |
| Parallelized share | Tests with `t.Parallel()` after ÷ total tests | Reported, no target |
| Tool runtime | Time for `analyze` and `migrate` on the repo | < 60 s on a 100k-line repo |
| Diff size | Lines changed per converted test | Reported, to show reviewability |
| CI cost estimate | Minutes saved per run × runs per month × a published per-minute runner price | Reported with the price source and date |

**Corpus**

- 10–20 public Go repos that use testify suites, chosen before any results are seen and listed with pinned commit SHAs.
- A mix of pure-unit, HTTP-handler, and database-backed suites, so the report doesn't cherry-pick easy wins.
- Suites the tool refuses to convert are counted and reported, not dropped.

**Method**

1. Pin Go version, repo commit, tool version, and machine (CPU count, RAM) in the report header.
2. Run the original suite 5 times with a warm module cache and `-count=1` to bypass test caching; record the median.
3. Run `migrate --write --verify`, then repeat step 2 on the migrated code.
4. Run both versions with `-count=20 -race -shuffle=on` and record failures per test.
5. Repeat on two core counts (e.g. 2 and 8) to show how speedup scales with parallelism.

**Reproducibility**

- A `bench/` directory holds the corpus list, a single script that reproduces every number, and raw JSON results per run.
- CI reruns the benchmark on each release tag and fails the release if parity metrics regress.
- The report states limits plainly: CPU-bound suites gain little, and suites blocked by P011 (shared database) show their speedup only after M6.

**Report format**

One page per release: a headline chart of before/after time per repo, the metrics table, the flake comparison, and a short "where it didn't help" section. The first case study pairs this with a narrative migration of one real codebase.

## Milestones

Seven milestones, each ending in something publishable, sized for evenings and weekends alongside a full-time job. Durations are rough estimates.

1. **M0 — Spike (1–2 weeks):** load packages, discover suites, print a suite model. Gate: correctly lists every suite in 3 real repos.
2. **M1 — `analyze` (2–3 weeks):** our rules (P001–P011) for suite and non-suite tests, flakylint and testifylint integrated as passes, text and JSON output, rule docs. Gate: release v0.1; run it on 20–30 popular Go repos.
3. **M2 — Audit writeup (1 week):** publish findings ("X% of Go tests could run in parallel today") on inspectedbyai.com and Go community channels. Gate: measure stars, issues, inbound interest.
4. **M3 — `migrate` core (4–6 weeks):** suite fixtures, hooks, assertion rewriting, `--parallelize`, `--dry-run`/`--write`, golden tests. Gate: v0.2; 80% suite conversion on the corpus.
5. **M4 — `--verify` and v1.0 (2–3 weeks):** dynamic checks, rollback, `go/analysis` export, `AGENTS.md` snippet. Gate: v1.0 release, a migration case study on a real codebase, and the first published benchmark report.
6. **M5 — `--assert=stdlib` (v1.x, 2–4 weeks):** stdlib assertion rewriting for all tests, small generated helpers where needed, reporting for assertions without a clean equivalent. Gate: v1.1 with golden coverage of the 20 most-used testify assertions.
7. **M6 — Database isolation (v1.x, 3–4 weeks):** optional generation of transaction-per-test wiring (go-txdb) in fixtures that P011 flags. Gate: v1.2; a converted DB-backed suite runs in parallel with no shared-row failures.

`analyze` ships before `migrate` on purpose: it is smaller, useful on its own, and the audit writeup tests demand before the larger build.

## Branding and monetization

The tool gets a neutral name and an MIT license; inspectedbyai.com is the umbrella site for docs, audit writeups, benchmark reports, and case studies.

- **Import path:** use the GitHub path for v1. Switch to an `inspectedbyai.com/...` vanity path only if you commit to renewing the domain indefinitely.
- **Revenue is upside, not plan.** Rough odds of more than $10k/year directly from this: about 5%. The realistic payoff is career leverage: a published case study showing CI time cut is strong evidence for devtools, CI, and platform-team roles.
- **No hosted dashboard.** Flaky-test analytics is already bundled by CI vendors (Blacksmith's console, Mergify Test Engine); a standalone dashboard would compete with free add-ons to paid compute.
- **1. Paid migration engagements:** teams with large testify suite codebases; the free tool is the lead generator and makes each engagement fast.
- **2. Content and sponsorship:** benchmark reports and case studies on inspectedbyai.com; GitHub Sponsors and devtools sponsorships once there are users.
- **3. Partnerships and integrations:** CI vendors whose customers have slow Go suites (Blacksmith, Mergify) linking to or integrating the tool. Test interest at the M2 audit writeup.

## Community complaints and coverage

We surveyed blogs, issue trackers, and Q&A threads for recurring Go testing complaints. The tool addresses five directly, partly addresses two, delegates two to existing linters, plans one for v1.x, and leaves mocks out of scope. This table is the source for the public "what we address" docs page.

| Complaint | Coverage | How the tool handles it | Source |
| --- | --- | --- | --- |
| Parallel tests race on shared state; the top flaky-test pattern in Go suites | Addressed | Per-test fixtures replace the shared suite struct; P001, P002, P004, P006 | [Mergify](https://mergify.com/learn/flaky-tests/go) |
| Misnamed suite hooks (`SetUpTest`) silently never run | Addressed | P009 reports them before migration; explicit helper calls remove the bug class | [Against Testify](https://tychoish.com/post/against-testify/) |
| Assertion objects wrapping `t` report failures at the wrong level | Partly addressed | Fixture built per subtest; P008 is an error. Residual risk with hand-written code | [Against Testify](https://tychoish.com/post/against-testify/) |
| Parent `t.Cleanup` or shared resource races parallel subtests | Addressed | P010 flags parent-level resources captured by parallel children | [Cleanup order trap](https://dev.to/gabrielanhaia/sub-tests-done-right-trun-tparallel-and-the-cleanup-order-trap-o02) |
| Plain Go tests need more boilerplate than suites | Addressed | Default `--style=fixture` keeps suite-like brevity (`f.Equal`, custom helpers) | [buildkite/agent#630](https://github.com/buildkite/agent/pull/630) |
| Go has no per-test setup/teardown hooks | Addressed | Go maintainers prefer explicit helpers; generated fixtures follow that guidance | [golang/go#27927](https://golang.org/issue/27927) |
| Confusing testify argument order (`Equal` vs `Len`) | Delegated | testifylint `expected-actual` runs inside `analyze` | [testifylint](https://github.com/Antonboom/testifylint) |
| Testify failure output breaks editor jump-to-failure | Partly addressed | `--assert=stdlib` emits standard `file:line` failures | [Against Testify](https://tychoish.com/post/against-testify/) |
| Sleeps, leaked `httptest` servers, fixed ports, map-order asserts | Delegated | flakylint checks run inside `analyze` | [flakylint](https://pkg.go.dev/github.com/malikov73/flakylint) |
| Shared test database blocks parallelism | Planned | P011 diagnoses in v1; M6 generates transaction-per-test wiring (go-txdb) | [pgcleaner](https://pkg.go.dev/github.com/mokevnin/pgcleaner), [Lifecycle in Go tests](https://rednafi.com/go/lifecycle-management-in-tests/) |
| Brittle, over-specified mocks; string-based testify/mock API | Out of scope | Mock usage reported and left in place; the fix is fakes, a design change | [gomock pitfalls](https://tillitsdone.com/blogs/common-pitfalls-using-gomock), [DEV](https://dev.to/vickodev/professional-testing-experience-in-golang-4en0) |

One finding shaped scope: flakylint's `parallelglobal` check found no package-variable races across Kubernetes, Grafana, and Prometheus. In mature codebases the real parallel blocker is suite struct state, which only a migration tool fixes.

## Open decisions

- [ ] Final project name (`unsuite` is a placeholder).
- [ ] License (decided): MIT (matches testify).
- [ ] Minimum Go version for the tool itself and for generated code (decided: 1.22).
- [ ] Assertion style (decided): `--assert=testify|stdlib` flag, default `testify`, also settable in `.unsuite.yaml`. No interactive prompt (see Architecture).
- [ ] GitHub path vs inspectedbyai.com vanity import path.
