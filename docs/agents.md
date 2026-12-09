# AGENTS.md snippet for repositories using unsuite

Paste the section below into your repository's `AGENTS.md`. The human-facing
walkthrough is [tutorial.md](tutorial.md), and the flag list is [cli.md](cli.md).

---

## Migrating testify suites with unsuite

Use `unsuite` to turn testify suites into plain, parallel Go tests. Always use
`--json`; every finding names the file position, rule, reason, and exact fix.

1. **Analyze.** `unsuite analyze --json ./...`
   - Exit 0: nothing blocks migration. Exit 1: blockers found. Exit 2: tool error
     (read stderr).
   - Each entry in `findings` has `rule_id`, `severity`, `position`, `reason`,
     `suggested_fix`, and `rule_url` (`docs/rules/<ID>.md` in the unsuite repo).
   - `error` and `blocks-parallel` keep a test sequential; `report` keeps a
     whole suite unconverted; `warning` is informational.
2. **Fix blockers you own.** Apply `suggested_fix` at `position`, for example
   passing configuration as a parameter instead of `os.Setenv` (P001). Do not
   add `t.Parallel()` by hand to tests the tool reports as unsafe.
   For P007 (calls into an unanalyzed package), review that package for global
   state and, only if it has none, add `--trust=<exact import path>`.
3. **Re-run analyze** until the remaining findings are ones you accept.
4. **Preview.** `unsuite migrate --json --verify ./...` returns the plan, a
   unified diff per file in `changes`, suites left unchanged with reasons in
   `diagnostics`, and packages that failed `go vet` or
   `go test -race -shuffle=on` in `verification`.
5. **Apply.** `unsuite migrate --write --verify ./...` writes only packages that
   pass verification. Tests listed under `flaky` failed once parallelized and
   were kept sequential; reproduce with the reported `-test.shuffle` seed and
   look for shared state the analyzer could not see (files, ports, globals
   behind interfaces). A `verification` entry with `already_failing: true` fails
   without the migration too; fix that test first.
6. **Confirm.** Run the package tests and check the test count did not drop.

Add `--assert=stdlib` to also turn testify assertions into plain `if` checks;
each one left as testify is listed in `assertions` with the reason.
Add `--parallelize` to also add `t.Parallel()` to safe ordinary tests, and
`--suite=<regex>` to migrate one suite at a time for smaller reviews.
