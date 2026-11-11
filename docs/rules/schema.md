# Analyze JSON schema 1

`unsuite analyze --json` writes one JSON document. Changes to this shape require
an increment of `schema`. All arrays are deterministic and all positions are
strings of the form `file:line:column`, relative to the working directory with
forward slashes. Findings sort by file, numeric line, numeric column, then rule
and subject.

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

Exit status is 1 if any finding has severity `error` or `blocks-parallel`,
0 otherwise, and 2 for a tool error. A report finding leaves the affected
construct unchanged. Analysis never modifies source files. Static analysis can
miss problems hidden behind interfaces and reflection; `--verify` is the
backstop. In this version the flag is accepted without additional behavior.

The separate rewrite planning schema is described in
[plan-schema.md](../plan-schema.md). Planning consumes analysis without changing
this report or its schema.
