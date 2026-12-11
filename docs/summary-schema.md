# Compact report schema 1

Use `unsuite analyze --json --summary ./...` for triage, or
`unsuite migrate --json --summary --verify ./...` for a compact migration
outcome. Omit `--summary` to retrieve full discovery, plans, diffs, and logs.
The default report formats remain available.

The compact JSON document has `schema: 1`, `format: "summary"`, resolved
`settings`, `needs_review`, `counts`, `page`, `findings`, and `skipped`.
Collections and identities are deterministic for the same inputs and settings;
verification's random seed is resolved and recorded when verification runs.

`counts` contains `suites`, `convertible_suites`, `tests`,
`parallel_eligible_tests`, `findings`, `finding_groups`, and
`skipped_packages`. Test counts include top-level ordinary tests and suite
methods, not nested subtests. These counts describe analysis eligibility,
not applied changes. `needs_review` is true when suites cannot convert,
tests cannot run in parallel, packages were skipped, or migration encountered
diagnostics, verification failures, sequential fallbacks, or kept assertions.
It can be true even when the exit code is 0.

By default only 50 diagnostic groups are returned. `--limit=0` returns all;
`--limit=<n> --offset=<n>` selects a page. `--rule=P007` filters groups by exact
rule ID. These flags require `--summary` and do not change analysis, migration,
exit status, global counts, or `needs_review`. Each returned group still retains
every affected subject. `page` contains `offset`, `limit`, `total_groups`,
`returned_groups`, optional `rule`, and `next_offset` when another page exists.
`total_groups` is the count after the rule filter; `counts.finding_groups` is
the count before filtering. Use the same source, settings, and rule filter for
subsequent pages; source edits may change the ordering.

```sh
unsuite analyze --json --summary --rule=P007 --limit=20 ./...
unsuite analyze --json --summary --rule=P007 --limit=20 --offset=20 ./...
```

Each grouped finding includes:

| Field | Meaning |
| --- | --- |
| `id` | SHA-256 hex digest of the JSON array `[rule_id, severity, position, reason, suggested_fix, rule_url]`. Stable across subject order; changes when diagnostic content or position changes |
| `rule_id`, `severity` | Same values as the full analysis report |
| `position` | Relative `file:line:column` string |
| `reason`, `suggested_fix`, `rule_url` | Diagnostic explanation, action, and documentation link |
| `effects` | Array containing `blocks-conversion` for `report`, and `blocks-parallel` for `error`, `blocks-parallel`, `report`, or P007. Other warnings and package-only findings without an eligibility subject have an empty array |
| `subjects` | Unique, sorted objects with `package`, `suite`, and `test`. An empty suite denotes an ordinary test; empty test denotes a suite or package diagnostic |

Grouping combines only findings with identical diagnostic content. It retains
all affected subjects. Positions sort by file, numeric line, numeric column,
then ID. Subjects sort by package, suite, then test. Group IDs do not identify
a test across renames or source edits. A full report is still needed for exact
per-test eligibility and analysis of nested subtests.

Migration adds `outcome`, and nonempty `diagnostics`, `verification`, `flaky`,
and `assertions`. `outcome` has the same shape as in the full migration report:

```json
{
  "state": "preview",
  "files": [{"path": "cart_test.go", "verified": true, "written": false}],
  "rejected_packages": [],
  "planned_conversions": 1,
  "accepted_conversions": 1
}
```

`state` is `preview`, `written`, or `unchanged` if there are no accepted file
changes. A preview may be verified; inspect each file's booleans. Verification
failures remove the package's files from accepted changes and reduce accepted
conversions. Counts do not imply a speedup.

Compact `verification` entries contain `package`, `step`, `already_failing`,
and a test `seed` when available. Compact `flaky` entries contain `package`,
`tests`, and `seed`. Raw rewritten and baseline logs are omitted from compact
output. `diagnostics`, `assertions`, and `skipped` retain their full diagnostic
content. [CLI error documents](cli.md#reporting-and-write-safety) are used for
exit 2 with or without `--summary`.

Consumers should tolerate additional fields. A breaking change to this
compact format increments its schema independently of the full analysis and
rewrite-plan schemas.
