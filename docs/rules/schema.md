# Analyze JSON schema 1

`unsuite analyze --json` writes one JSON document. Changes to this shape require
an increment of `schema`. All arrays are deterministic and all positions are
strings of the form `file:line:column`, relative to the working directory with
forward slashes. Findings are de-duplicated and sort by file, numeric line,
numeric column, then rule and subject.

The top-level object contains:

- `schema`: the integer `1`.
- `findings`: an array of objects with string fields `rule_id`, `severity`,
  `suite`, `test`, `position`, `reason`, `suggested_fix`, and `rule_url`.
  Severity is `error`, `blocks-parallel`, `warning`, or `report`. An ordinary
  test has an empty `suite`. A suite-level finding has an empty `test`.
  `rule_url` is `docs/rules/<rule_id>.md`.
- `suites`: an array of suite objects with `name`, `package`, `position`,
  `entry_points`, `fields`, `hooks`, `tests`, `helpers`, and boolean `convertible`.
  Each suite test also has boolean `can_run_in_parallel`.
- `tests`: an array of ordinary test objects with `name`, `package`, `position`,
  `subtests`, and boolean `can_run_in_parallel`.

Fields have `name`, `type`, and `position`. Methods have `name`, `position`,
`reads`, `writes`, and `calls`; the last three are arrays of names. Entry points
have `name`, `package`, `position`, and `subtests`. Subtests have `name`,
`position`, and recursively nested `subtests`. Discovery collections without
members may be null; top-level arrays and suite test arrays are always arrays.

[P004](P004.md) reports writes to state initialized by `SetupSuite`, and
[P009](P009.md) reports misspelled hooks that testify silently skipped. Both
have severity `report` and set the affected suite's `convertible` to false;
its tests have `can_run_in_parallel` set to false.
[P006](P006.md) has severity `blocks-parallel` and sets only the reading test's
`can_run_in_parallel` to false. It does not block suite conversion or change
other tests' eligibility. Other findings can independently affect these flags.

[P001](P001.md) reports environment changes, [P002](P002.md) reports
working-directory changes, [P012](P012.md) reports shared package-variable
writes, and [P013](P013.md) reports file writes to relative paths. These have severity `blocks-parallel` and mark affected tests unable
to run in parallel. P012 retains the former shared-variable check; P003 and
P005 are retired and are never emitted. Pointer receiver and pointer parameter
writes are attributed to the calling test's package variable as P012, including
through helper chains. Value copies do not write the original variable.

[P010](P010.md) blocks a test when parallel children capture a parent variable
that the parent tears down through `defer`, or that children
write or take the address of. Pure reads without parent teardown leave the
test eligible. Deferred teardown includes values from the same assignment or
value specification and their aliases. `t.Cleanup` runs after all subtests
complete and does not itself block parallel execution. Planning checks the
same condition before parallelizing children.

P001, P002, and [P007](P007.md) follow calls into helper functions and methods
for suite tests, ordinary tests, and their `t.Run` subtests. Each subtest gets
its own findings. Call positions point to the actual offending call, including
calls in helper files, rather than the test's call to the helper. P001 emits
one finding per distinct reachable environment call site and names the variable
and helper route in its reason. Its suggested fix moves configuration into a
parameter. Recursive helpers are visited once per test so scanning terminates.

P007 warns about calls into non-analyzed, non-standard-library packages. Its
severity is `warning`, but it still keeps the affected test sequential.
Repeatable `--trust=<exact import path>` flags suppress only P007 for exactly
matching packages; parent or partial paths do not match. Trust does not suppress
P001 or P002. Analysis uses local source only, without network access or
executing analyzed packages. Discovery fields remain unchanged.

Exit status is 1 if any finding has severity `error` or `blocks-parallel`,
0 otherwise, and 2 for a tool error. A report finding leaves the affected
construct unchanged. Analysis never modifies source files. Static analysis can
miss problems hidden behind interfaces and reflection; `--verify` is the
backstop. `analyze --verify` is rejected; use `migrate --verify` to verify an overlay.

The separate rewrite planning schema is described in
[plan-schema.md](../plan-schema.md). Planning consumes analysis without changing
this report or its schema.

External findings use `flakylint/<check>` or `testifylint/<check>` ids and
link to the corresponding upstream tool instead of a local rule page.
All enabled flakylint checks have severity `blocks-parallel`; testifylint
checks have severity `warning` and leave eligibility unchanged. Findings
outside tests are attributed to callers where available; otherwise they do
not change any test's eligibility. P012 remains active and takes precedence
over parallelglobal only for the same write at the same source position.

`--summary` selects the separate [compact schema](../summary-schema.md).
With `--json`, tool errors use the error document described in the
[CLI reference](../cli.md#reporting-and-write-safety).
