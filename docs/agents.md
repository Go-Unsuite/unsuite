# AGENTS.md snippet for repositories using unsuite

Paste the section below into your repository's `AGENTS.md`. The human-facing
walkthrough is [tutorial.md](tutorial.md), and the flag list is [cli.md](cli.md).

---

## Migrating testify suites with unsuite

Use `unsuite` to turn testify suites into plain, parallel Go tests. Start with
`--json --summary`; grouped findings retain source positions, fixes, stable IDs,
and every affected package, suite, and test within each returned group.
Summary defaults to 50 groups: follow `page.next_offset`, or filter with
`--rule=P007`. Counts and `needs_review` always describe the whole analysis.
Omit `--summary` for full detail, or use `--limit=0` for all groups.

1. **Analyze.** `unsuite analyze --json --summary ./...`
   - Exit 0 does not mean every suite can convert or every test can run in
     parallel. Inspect `needs_review`, counts, finding `effects`, and `skipped`.
     Exit 1 means blockers or skipped packages. Exit 2 is a tool error; with
     `--json`, stdout contains an error document with `code`, `message`, and
     paths already `written` if a write failed partway through. A `source_changed`
     error means to preserve the edit and re-analyze; `timeout` and `canceled`
     indicate an interrupted operation. Never retry a partial write blindly.
   - Each grouped finding has `id`, `rule_id`, `severity`, `position`, `reason`,
     `suggested_fix`, `rule_url`, `effects`, and `subjects`. Match a subject by
     package as well as suite and test. IDs identify diagnostic content, not
     occurrences that survive source edits.
   - `report` keeps a suite unconverted. `error`, `blocks-parallel`, and P007
     keep affected tests sequential. P007 has severity `warning` but still
     blocks parallelization; other warnings are informational.
   - Full analysis JSON has `suites[].convertible` and per-test
     `can_run_in_parallel`. Those booleans are authoritative.
2. **Fix blockers you own.** Apply `suggested_fix` at `position`, for example
   passing configuration as a parameter instead of `os.Setenv` (P001). Do not
   add `t.Parallel()` by hand to tests the tool reports as unsafe.
   For P007 (calls into an unanalyzed package), review that package for global
   state and, only if it has none, add `--trust=<exact import path>`.
3. **Re-run analyze** until the remaining findings are ones you accept.
4. **Preview.** `unsuite migrate --json --verify --progress ./...` returns the plan, a
   unified diff per file in `changes`, suites left unchanged with reasons in
   `diagnostics`, and packages that failed `go vet` or
   `go test -race -shuffle=on` in `verification`.
5. **Apply.** `unsuite migrate --json --write --verify --progress ./...` writes only packages that
   pass verification. Tests listed under `flaky` failed once parallelized and
   were kept sequential; reproduce with the reported `-test.shuffle` seed and
   look for shared state the analyzer could not see (files, ports, globals
   behind interfaces). A `verification` entry with `already_failing: true` fails
   without the migration too; fix that test first. Rewritten tests, their
   baselines, and sequential retries use the same recorded shuffle seed.
   Replay with `--shuffle=<seed> --verify`. `outcome.files` states which paths
   were verified and written; `outcome.rejected_packages` were not written.
   Never infer applied changes solely from `plan` or exit status.
6. **Confirm.** Run the package tests and check the test count did not drop.

Add `--assert=stdlib` to also turn testify assertions into plain `if` checks;
each one left as testify is listed in `assertions` with the reason.
Add `--parallelize` to also add `t.Parallel()` to safe ordinary tests, and
`--suite=<regex>` to migrate one suite at a time for smaller reviews.

Use `--jobs=2 --verify` to verify at most two packages concurrently; leave the
serial default for tests that share external services. `--timeout=10m` bounds
the operation, and `--timings` writes stage durations to stderr. Start with
`--summary` for triage, then rerun without it for diffs and verification logs.
Do not use migration-only flags with `analyze`; they are errors.
