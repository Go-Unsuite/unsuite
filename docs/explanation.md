# Why unsuite rewrites suites this way

testify's `suite` runs every `Test*` method on one struct value, in order, in one process. Setup that stores into the struct is visible to the next method. That is convenient, and it is the opposite of what `t.Parallel()` allows. Two methods on the same struct will race, or worse, pass only because of the order they happened to run.

unsuite's job is to keep the setup you wrote and give each test a value of its own, then add `t.Parallel()` only where a test cannot see another test's writes.

## The pipeline

```text
patterns
   |
   v
load        go/packages. A package that fails to load is skipped.
   |        If nothing loads, or a pattern is invalid, the command fails.
   v
discover    Suites, hooks, helpers, tests, subtests, and what they read,
   |        write, and call. No safety judgment yet.
   v
analyze     Own rules plus flakylint and testifylint.
   |        Sets convertible and can_run_in_parallel. Does not edit files.
   v
plan        A deterministic JSON plan: convert, or leave unchanged, and why.
   |
   v
rewrite     In memory. Comments stay on the lines they described.
   |
   v
assert      Optional, with --assert=stdlib. Only files this run already changed.
   |
   v
verify      Optional. go vet and go test -race -shuffle=on, via -overlay.
   |        The working tree is still the original files.
   v
write       Only with --write, and only packages that passed verify.
```

Each stage reads the previous stage's value and does not reach back to edit it. The plan is the contract between "what is safe" and "what the file will look like". You can read it with `migrate --json` without writing anything. The schema is [plan-schema.md](plan-schema.md). The analysis document is [rules/schema.md](rules/schema.md).

`analyze` stops after the analyze stage. `--json` selects JSON, `--summary` groups findings, and `--trust` changes call trust. Progress, timings, and timeout are available on both commands. Migration-only flags are rejected by `analyze`. `migrate` continues through the rest of the pipeline.

`"schema": 1` is the current value on both JSON documents. The same inputs produce the same document: suites, findings, plan entries, and diffs are ordered. Positions are `file:line:column`, relative to the working directory, with forward slashes. `migrate --json` records the settings that were actually used, including defaults (`assert` is `testify`, `style` is `fixture`, `count` is `1`, `dry-run` is true until `--write`). An empty `assertions` list is `[]`, with or without `--verify`. `skipped` is omitted when no package was skipped. A real document is in [examples/json.md](examples/json.md).

## Why a fixture, and not a pile of functions

A suite method calls other methods on the receiver: helpers, `s.Equal`, `s.Require()`, `s.Run`, `s.T()`. Those calls have to land somewhere after the receiver is gone.

For suites with direct receiver calls, the fixture keeps only the suite's data. Assertions become calls such as `assert.Equal(t, want, got)` and `require.NoError(t, err)`. Helpers stay methods and receive `t` as their first parameter. Subtests pass their own `t` to those helpers. A suite with no fields, hooks, or helpers needs no fixture or constructor.

`SetupTest` becomes the constructor. Cleanup hooks become `t.Cleanup` in registration order, which means they run in reverse: `AfterTest`, then `TearDownTest`, then a per-test `TearDownSuite`.

Embedded base suites, once-per-package setup, receiver values passed around, and captured method values retain the fixture's stored `t`, embedded `*assert.Assertions`, and `Require` adapter. These forms preserve the original receiver context. Closures that capture the receiver outside a direct `s.Run` callback also keep that context. A local variable shadowing an assertion package name keeps the original fixture form.

`--style=functions` would lift those methods out to plain functions. It is reserved but unimplemented, and every migration requesting it fails before loading packages. The fixture style is the one the rewriter implements.

Assertions stay testify unless you pass `--assert=stdlib`. Mixing the suite rewrite and every `Equal` in one default diff makes the diff harder to review, and some testify helpers do not have a single Go expression with the same result. The stdlib rewriter refuses those and lists them, instead of emitting a check that fails a different set of values. `assert.Nil` on an interface is the usual example: testify treats a typed nil inside the interface as nil, and `== nil` does not. The replacement is an `if` at the call site, so the failure is reported on that line. There is no generated `Equal` method on the fixture.

## Why SetupSuite is copied

A setup that runs once should not re-open a database for every test, and it cannot live on a struct that every parallel test shares.

unsuite runs that body once, behind `sync.Once`, on a fixture stored in a package variable. Each test copies the struct, then swaps in its own `t` and its own assertions, then runs `SetupTest` on the copy. Number and string fields, and structs stored by value, are a snapshot. Pointers, slices, maps, and channels still share the value setup created. `TearDownSuite` runs from `TestMain` on the stored fixture, after `m.Run` returns, which is why it may only touch those shared fields. There is no `*testing.T` left to fail.

The once-per-package form is the one used when `SetupSuite` only uses `T()` to log, fail, or skip, and `TearDownSuite` only touches suite fields. It is refused when `SetupSuite` calls `t.TempDir`, `t.Cleanup`, `t.Context`, or passes `t` into something that outlives the first test. A `t.TempDir` directory would be removed when the first test finished, while other tests still held the path. Both hooks then run inside every constructor and `t.Cleanup`. The plan field `suite_setup_per_test` says why. The session run recorded `SetupSuite uses s.T() for something that would end with the first test`. Both forms are in [examples/setup-suite.md](examples/setup-suite.md).

`TearDownSuite` also falls back to per-test cleanup when it calls assertions or helpers, when the package already has `TestMain`, or when another suite in the directory already took `TestMain`.

A package has one `TestMain`. Two suites that both need it cannot both have it. The suite whose position sorts first gets `TestMain`. The other falls back to per-test setup.

## Why the analysis is suspicious of other packages

P001 and P002 follow calls through helpers until they reach `os.Setenv` or `os.Chdir`, including inside a file you did not think of as the test. The finding points at the call, and the reason names the helper chain.

P007 is the case analysis cannot finish. The callee is in a package outside the packages you named, and it is not in the standard library. unsuite does not fetch it and does not run it. The test stays sequential. `--trust=example.com/project/client` says you have checked that package and the packages it calls. The path must be exact.

That will mark more tests sequential than a person who knows the code would. The alternative is a `t.Parallel()` on a test that mutates a global inside a client library. `--verify` is the backstop for the other direction: a race the rules cannot see, usually through an interface, a shared file, or a port. A test that fails only when parallel is recorded under `flaky`, rewritten without `t.Parallel()`, and the package is tested again. The shuffle seed is in the report so you can replay it.

## How t.Parallel() is decided

Analysis sets `can_run_in_parallel` on each suite test and each ordinary test. The plan sets `parallel` on a test only when analysis allows it and no `report`, `error`, or `blocks-parallel` finding applies to it.

A `blocks-parallel` finding (P001, P002, P006, P010, P011, P012, P013, and the enabled flakylint checks) keeps that test sequential. The suite can still convert. P006 is the order case: one test reads a field another test writes, so the reader stays sequential and the other tests can still be parallel. [examples/unchanged.md](examples/unchanged.md) shows P001 and P013. [examples/verify.md](examples/verify.md) shows P006.

A `report` finding (P004, P009, R001 through R004, R006) sets `convertible` to false. The suite stays a suite. [examples/unchanged.md](examples/unchanged.md) shows P004 and R001.

A `warning` informs. P007 is a warning that still keeps the test sequential. testifylint warnings do not change conversion or `t.Parallel()`.

Ordinary tests are left byte for byte unless you pass `--parallelize`. With that flag, a safe test gets `t.Parallel()` as its first statement, and a safe direct `t.Run` gets it too. A subtest stays sequential when the callback is not a function literal with a named `*testing.T`, the file is older than Go 1.22, the parent has a `defer`, the callback uses the parent's `t`, the callback writes a variable it shares with the parent, or it coordinates through a channel or a `sync` value. Nested `t.Run` calls are not parallelized. The parent's `parallel` flag in text output can still be true when a child is not. The plan's `subtests[].reason` is the rule that fired. [examples/parallelize.md](examples/parallelize.md) and [examples/ordinary-subtests.md](examples/ordinary-subtests.md) run this.

`--verify` can take `t.Parallel()` back off. A test that fails only once it is parallel is rewritten without `t.Parallel()`, and the package is tested again. The shuffle seed is in the report. A package that still fails `go vet` or `go test` is not written.

## What the rewrite will not invent

- Code that is not part of the suite. In the ledger example, `openDB` and the `db` type stayed in `store_test.go`. The suite moved to `ledger_test.go`. See [examples/setup-suite.md](examples/setup-suite.md).
- A suite with a `report` finding, a naming collision, or a rewrite the tool rejects. The base and every suite that embeds it stay together when one of them cannot convert. Reason code `base` is that case. A collision is in [examples/names.md](examples/names.md).
- A hook testify does not actually call. `P009` reports a near-miss name (`Setupsuite`, `SetUpTest`) because testify skips it silently. The suite stays unchanged until you rename the method.
- An entry point that does work besides `suite.Run`. That work would vanish with the entry point. `R006` asks you to move it into a hook first.
- A second copy of a base suite's setup. If the base can convert, every derived fixture embeds one shared fixture type. If one of them cannot convert, none of them do.
- `t.Parallel()` on a subtest that would change behavior: a parent `defer`, a write to a variable the parent also sees, the parent's `t`, a channel or a `sync` value shared with the parent, a Go version before 1.22, or a callback that is not a function literal with a named `*testing.T`.
- Ordinary tests, unless you pass `--parallelize`.
- Assertions with no exact standard-library form, under `--assert=stdlib`. See [examples/stdlib-assertions.md](examples/stdlib-assertions.md).
- A package `--verify` rejects. The original files stay.

Comments are kept by rewriting the decorated syntax tree (`github.com/dave/dst`) rather than printing a fresh file from types. A comment that sat on `TearDownTest` still sits on the `t.Cleanup` that replaced it.

## What this does not try to be

unsuite is not a general test rewriter. It does not split table tests, rename production code, or decide that two tests are independent because their names look independent. Order dependence counts only when one test reads a field another test writes, or when a rule above matches a call.

It also does not replace `testify/mock`. A mock built in `SetupTest` or in the test belongs to that fixture after conversion, and the finding is a warning. A mock built in `SetupSuite` is shared, so the tests stay sequential. Building a fake is left to you. See [rules/R005.md](rules/R005.md).
