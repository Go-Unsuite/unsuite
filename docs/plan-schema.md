# Rewrite plan JSON schema 1

`plan.Build` produces a read-only plan from discovery and analysis. Encode its
result with `encoding/json`. The top-level `schema` is `1`; `files` is an array
ordered by package and original path. Paths use discovery's relative root and
forward slashes. Positions are `file:line:column` strings.

Each file has `package`, `path`, `suites`, and `tests`. Unlisted declarations and
ordinary tests stay in their original files. Each suite has `name`, `position`,
`action` (`convert` or `unchanged`), and `reasons`. A reason has `code`, `message`,
and optionally the complete original analysis `finding`. Unchanged suites omit
`conversion`. Report findings, missing convertible analysis, and naming
collisions leave a suite unchanged. A base suite and every suite embedding it
then stay unchanged together, with reason code `base`. `migrate` also leaves a
suite unchanged, with reason code `rewrite`, when the rewriter rejects it (for
example a hook declaring `f`, the generated fixture variable).

A conversion has:

- `new_file`: the destination in the source directory, from the suite stem in
  snake case plus `_test.go`. The stem removes a final `Suite`, then a final
  `Test`: `ProviderRepositoryTestSuite` moves to `provider_repository_test.go`,
  with fixture `providerRepositoryFixture` and tests named
  `TestProviderRepository_<Method>`.
- `rewrite_original`: present and true when `new_file` equals the original file.
  This rewrites only the suite declarations in place, preserving other code.
  Otherwise only the suite code moves to the destination, and a source file
  left with only its package clause is removed (migrate reports it with
  `"deleted": true` and a diff to `/dev/null`).
- `fixture`: `type`, `constructor`, carried-over `fields`, and `shared` when
  SetupSuite runs once. The embedded testify `suite.Suite` is excluded. A
  derived suite's fixture has `base` (`suite`, `type`, `constructor`): the
  fixture its embedded base suite becomes, which it embeds instead of the base.
  The derived suite's entry also has `base` naming the base suite. A base converts
  only when every suite embedding it does.
  RewardsSuite and rewardsSuite both produce `rewardsFixture`,
  `newRewardsFixture`, and `rewardsShared`.
  These names remain reserved when the rewriter omits a fixture and constructor
  because the suite has no fields, hooks, or helpers and all receiver uses can
  become direct calls. Other direct-call suites use a data-only fixture and
  helpers take `t` explicitly. Forms requiring the original receiver context,
  such as embedded bases or captured method values, retain assertion scaffolding.
- `hooks`: objects with the original `method` and `target`, in SetupSuite,
  SetupTest, BeforeTest, TearDownSuite, TearDownTest, AfterTest order.
  - SetupSuite targets `suite_once`: it runs once, under the first test's `t`,
    into the package variable named by `fixture.shared`, and every test's
    fixture starts as a copy of it. If it fails, later tests fail with
    "SetupSuite failed in an earlier test". A paired TearDownSuite targets
    `test_main`: it runs in a generated `TestMain` after all tests.
  - SetupSuite runs once only when its body (and the suite helpers it calls)
    uses the suite's `T()` just to log, fail or skip, since anything else
    (`TempDir`, `Cleanup`, `Context`, passing `T()` on) would end with the first
    test; and, with TearDownSuite, when TearDownSuite uses only suite fields
    (no assertions or helpers, as no test is left to report) and the package
    has no `TestMain` and no other suite already moving teardown there.
    Otherwise both hooks run per test as below, and
    `suite_setup_per_test` gives the reason.
  - Other constructor hooks target `fixture_constructor`. Cleanup hooks target
    `t.Cleanup`, in registration order TearDownSuite, TearDownTest, AfterTest,
    so execution is AfterTest, TearDownTest, TearDownSuite.
  - SetupSubTest and TearDownSubTest target `subtest`: each becomes a fixture
    method (`setupSubTest`, `tearDownSubTest`) that every converted
    `s.Run` subtest calls after pointing the fixture at the subtest's `t`,
    with the teardown deferred, as testify does.
- `helpers`: original methods that become fixture methods.
- `tests`: objects with the original `method`, generated `name`, and `parallel`.
  Names are `Test<CapitalizedStem>_<CapitalizedMethod>` after removing the
  method's `Test` prefix. `parallel` permits inserting `t.Parallel()` only if
  analysis permits it and no report, error, or blocks-parallel finding applies.
- `entry_points`: original suite runners to remove from their original files.

Ordinary test plans have `name`, `position`, `parallel`, and `subtests`, using
the same blocker rule. A blocked test does not prevent conversion of its suite.
`subtests` lists the test's direct `t.Run` calls in source order, each with
`name`, the `position` of the `t.Run` call, `parallel`, and a `reason` that is
empty exactly when `parallel` is true. A subtest is parallel only when its
parent is and adding `t.Parallel()` cannot change behavior: the callback is a
function literal with a named `*testing.T`, the file uses Go 1.22 or later, the
parent has no `defer`, and the callback neither uses the parent's `t`, writes
a variable it shares with the parent, nor coordinates with it through a
channel or a `sync` value. Nested subtests are not parallelized.

Generated file, fixture, constructor, and test names are reserved across suites
in the same directory, including internal and external test packages. Colliding
suites both remain unchanged. Existing files and package declarations are also
reserved; a suite's original file is allowed as its own rewrite destination.

Collections are arrays, including when empty; nested discovery values retain
the discovery schema (including null reference arrays). Fields, helpers, tests,
entry points, reasons, and suites sort by their complete JSON representation.
Hooks sort by the lifecycle order above. No source files or input values change.
