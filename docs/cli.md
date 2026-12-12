# CLI reference

`unsuite` has two commands. `unsuite --version` prints its module version,
compiled Go version, and available revision metadata.

```text
unsuite <analyze|migrate> [flags] [packages]
```

Package patterns use the `go test` syntax and default to `./...`. Flags go before patterns. A pattern that starts with `-` is an error: `flags go before patterns`. `unsuite migrate . --json` exits 2:

```text
flags go before patterns: "--json"
```

```sh
unsuite analyze --json ./pkg/...
unsuite migrate --write --verify --suite='^Store' ./...
```

Build from this repository with `go build -o unsuite ./cmd/unsuite`, or install with `go install github.com/Go-Unsuite/unsuite/cmd/unsuite@latest`.

## Commands

### analyze

Load the packages, discover suites and ordinary tests, and print the safety report. Analysis does not modify files.

```sh
unsuite analyze [flags] [packages]
```

Text output lists each suite (entry points, fields, hooks, helpers, tests, and whether it is convertible), then ordinary tests, then findings. The last line of text output is a reminder that interfaces and reflection can hide problems `--verify` is meant to catch.

`--json` prints one document instead. The fields are specified in [rules/schema.md](rules/schema.md). `schema` is `1`.

### migrate

Build a rewrite plan from that same report and rewrite eligible suites in memory.

```sh
unsuite migrate [flags] [packages]
```

The default prints a unified diff and writes nothing. `--write` applies the diff. `--json` prints one document instead of the diff. Its top-level fields:

| Field | Contents |
| --- | --- |
| `schema` | `1` |
| `settings` | The flags and config that were actually used |
| `plan` | The rewrite plan. Shape: [plan-schema.md](plan-schema.md) |
| `diagnostics` | Suites left unchanged, with the plan's reasons |
| `verification` | Packages `--verify` rejected. `step` is `vet` or `test`. `already_failing` says the original package failed that step too; `baseline_output` records its output. Test failures also record the shared `seed` |
| `flaky` | Tests that failed only after this run made them parallel. They were put back to sequential and the package was kept. `seed` is the `-test.shuffle` seed |
| `changes` | `path`, `created`, `deleted`, and a unified `diff` |
| `outcome` | `state` (`preview`, `written`, or `unchanged`), `files` with `path`, `verified`, and `written`, `rejected_packages`, `planned_conversions`, and `accepted_conversions`. Rejected packages may still appear as conversions in `plan`; use `outcome` to determine accepted work |
| `assertions` | testify calls `--assert=stdlib` could not rewrite, with `position`, `assertion`, and `reason` |
| `skipped` | Matched packages that did not load or type-check |

A file the rewrite emptied down to its package clause is a change with `deleted: true` and a diff to `/dev/null`.

## Flags

`unsuite --help` prints usage, examples, and the default package pattern, then
exits 0. Its first line is:

```text
Usage: unsuite <analyze|migrate> [settings] [packages]
```

`unsuite analyze --help` and `unsuite migrate --help` print that line and the flag list on stderr, then exit 0. The help text uses one dash. The double-dash form in the examples is the same flag. `analyze --help` does not list `--dry-run`, `--write`, or `--style`. Those exist only on `migrate`.

Common flags are `--json`, `--summary`, `--limit`, `--offset`, `--rule`, `--trust`, `--progress`, `--timings`, and `--timeout`. All other flags below are migration-only; `analyze` rejects them. Explicit `--count`, `--jobs`, and `--shuffle` require `--verify`. The examples use the cart suite in [examples/setup-test.md](examples/setup-test.md) unless the cell says otherwise.

| Flag | Default | What it does | Example |
| --- | --- | --- | --- |
| `--json` | false | Print the versioned JSON document instead of text | `unsuite analyze --json .` prints the document in [examples/json.md](examples/json.md). Exit 0 |
| `--trust` | none | Repeatable. Exact import path whose calls, and the packages those calls reach, do not raise P007. Does not hide P001 or P002. A parent path does not match a child path | On a test that calls `example.com/catalog/client`, `unsuite analyze ./shop` reports P007 and `parallel=false`. `unsuite analyze --trust=example.com/catalog/client ./shop` drops that finding and reports `parallel=true`. Exit 0 both times |
| `--verify` | false | `migrate` only. Run `go vet` and `go test -race -shuffle=on -count=<n>` through an overlay before writing | `unsuite migrate --write --verify .` on the cart suite exits 0 and prints `wrote 1 file` on stderr. A package that fails is in [examples/verify.md](examples/verify.md) |
| `--count` | `1` | Whole number 1 or more. Passed to `go test -count` when `--verify` runs. Help does not print a default | `unsuite migrate --json --verify --count=2 .` records `"count": 2` in `settings`. `--count=0` and `--count=nope` exit 2. The first stderr line is `invalid value "0" for flag -count: count must be a whole number 1 or more` (or `"nope"`), then the usage text |
| `--suite` | empty | `migrate` only. Regular expression. Suites whose names do not match are dropped from the plan and stay as they are | `unsuite migrate --suite='^Cart' .` printed the same diff as `unsuite migrate .` and exited 0. `unsuite migrate --suite='^Other' .` printed nothing and exited 0. A pattern of `(` exits 2. The stderr line is below this table |
| `--parallelize` | false | `migrate` only. Add `t.Parallel()` to safe ordinary tests and their direct subtests. Suite methods follow their own rules with or without this flag. The help text is `add t.Parallel() to safe ordinary tests and their subtests` | `unsuite migrate .` on the discount tests printed nothing and exited 1. `unsuite migrate --parallelize .` added `t.Parallel()`. See [examples/parallelize.md](examples/parallelize.md) |
| `--assert` | `testify` | `testify` or `stdlib`. `stdlib` rewrites assertions in files the run changes | `unsuite migrate --assert=stdlib .` on the price suite rewrote `Equal` and kept `ElementsMatch` and `Nil`. Stderr names both kept calls. Exit 1. See [examples/stdlib-assertions.md](examples/stdlib-assertions.md) |
| `--dry-run` | true | `migrate` only. Preview. This is the default. Cannot be combined with `--write` | `unsuite migrate --dry-run .` on the cart suite printed the diff and exited 0. `unsuite migrate --dry-run --write .` exits 2: `--dry-run and --write cannot be used together` |
| `--write` | false | `migrate` only. Write files. Passing it turns dry-run off | `unsuite migrate --write --verify .` writes after verification. Stderr on the cart suite: `wrote 1 file` |
| `--style` | `fixture` | `migrate` only. Only `fixture` is supported. `functions` always fails before loading packages | `unsuite migrate --style=functions .` exits 2: `--style=functions is not implemented; use fixture` |
| `--summary` | false | Both commands. Group repeated findings; omit discovery details, plans, diffs, and raw verification logs | `unsuite analyze --json --summary ./...`. See [summary schema](summary-schema.md) |
| `--limit` | `50` | Maximum diagnostic groups in a summary page; `0` returns all. Requires `--summary` | `unsuite analyze --json --summary --limit=20 ./...` |
| `--offset` | `0` | Skip this many matching groups. Requires `--summary` | `unsuite analyze --json --summary --limit=20 --offset=20 ./...` |
| `--rule` | empty | Exact rule ID to show in summary findings. Requires `--summary`; global counts, review status, migration, and exit status are unchanged | `unsuite analyze --json --summary --rule=P007 ./...` |
| `--jobs` | `1` | Maximum packages verified concurrently. Requires `--verify`; `1` is serial | `unsuite migrate --verify --jobs=2 ./...` |
| `--shuffle` | `on` | Signed 64-bit integer seed or `on` to choose one. Requires `--verify`; the resolved seed is recorded in settings and reused for baselines and retries | `unsuite migrate --verify --shuffle=37 .` |
| `--progress` | false | Print phase and per-package verification progress on stderr; stdout remains the requested report | `unsuite migrate --verify --progress ./...` |
| `--timings` | false | Print one JSON line with `stage_seconds` on stderr; repeated stages accumulate | `unsuite analyze --timings ./...` |
| `--timeout` | `0` | Overall time limit. Go duration such as `30s` or `10m`; zero means no limit. Timeout exits 2 before writes if it expires during verification | `unsuite migrate --verify --timeout=10m ./...` |

`unsuite migrate --suite='(' .` exits 2. Stderr:

```text
suite pattern "(": error parsing regexp: missing closing ): `(`
```

## Config file

`.unsuite.yaml` is optional. unsuite looks for it in the current directory, then in parents, and stops at the first directory that contains `go.mod` or `.git`. Missing file means defaults.

```yaml
assert: testify # testify or stdlib
style: fixture  # only supported style
```

Those are the only keys. A duplicate key, an unknown key, or a value other than the two listed for that key is an error and nothing is written. A flag on the command line wins over the file. An inline comment starts at ` #`. Surrounding quotes are removed.

`.unsuite.yaml` with `assert: maybe` exits 2: `.unsuite.yaml: assert "maybe": expected testify or stdlib`. A duplicate key exits 2: `.unsuite.yaml: duplicate setting "assert"`. An unknown key exits 2: `.unsuite.yaml: unrecognized setting "unknown"`. `style: functions` in the file produces the same "not implemented" error as the flag on every migration, including a no-op run. Command-line `--style=fixture` overrides it.

On `migrate`, when stdout is a terminal, `assert` was not passed, and the file does not set it, unsuite prints `Using default assert=testify` to stderr. `UNSUITE_TERMINAL=1` forces that notice. `UNSUITE_TERMINAL=0` suppresses it. The cart run with `UNSUITE_TERMINAL=1` printed the notice and the diff, and exited 0.

## Exit status

| Status | Meaning |
| --- | --- |
| 0 | The command finished and did not need a person to look |
| 1 | A person should look. See below |
| 2 | The command itself failed: bad flags, a package pattern that matches nothing, an unreadable config, a Go toolchain newer than this binary, `--style=functions` |

`analyze` exits 1 when a finding has severity `error` or `blocks-parallel`, or when any matched package was skipped because it did not load. Severity `report` and `warning` do not, by themselves, change the status. P007 is a warning that still keeps the test sequential. The test's `can_run_in_parallel` field is the source of truth, not the exit status.

`migrate` exits 1 when any of these is non-empty: `diagnostics`, `verification`, `flaky`, `skipped`, `assertions`, or analysis findings of severity `error` or `blocks-parallel`. Files for packages that passed are still written when `--write` is set. A flaky test is written in its sequential form. A package in `verification` is not written. A non-zero status here means "look at the report", not "the rewrite was discarded".

## What is trusted by default

Calls into these packages, and packages they call, do not raise P007:

- `github.com/stretchr/testify/assert`
- `github.com/stretchr/testify/require`
- `github.com/stretchr/testify/suite`
- `github.com/stretchr/testify/mock`

P001 (environment) and P002 (working directory) are still reported inside trusted packages. `--trust` adds exact paths. `example.com/project/client` does not trust `example.com/project/client/cache`.

## go vet

The module `github.com/Go-Unsuite/unsuite/analyzer` exports `Analyzer`, a `golang.org/x/tools/go/analysis` pass named `unsuite`. It runs the active own rules: P001, P002, P004, and P006 through P013. It does not run the R rules, flakylint, or testifylint. Those run inside `unsuite analyze`.

```sh
go build -o unsuitevet ./cmd/unsuite-vet
go vet -vettool="$(pwd)/unsuitevet" ./...
```

A diagnostic in an imported helper is anchored at the caller in the package under test. The message still starts with the helper's `file:line:column`.

## Rules

Own rules are `docs/rules/<ID>.md`. P003 and P005 are retired and are never emitted.

| ID | Severity | What it stops |
| --- | --- | --- |
| [P001](rules/P001.md) | blocks-parallel | `os.Setenv`, `os.Unsetenv`, `os.Clearenv`, `t.Setenv` |
| [P002](rules/P002.md) | blocks-parallel | `os.Chdir`, `t.Chdir` |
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

flakylint checks are reported as `flakylint/<name>` with severity `blocks-parallel`. The enabled checks are `eventuallyeffect`, `exitfatal`, `hardport`, `httptestclose`, `maporder`, `parallelglobal`, and `sleepassert`. A `parallelglobal` finding at the same position as P012 is dropped. P012 is the one that remains.

testifylint checks are `testifylint/<category>` with severity `warning`. They do not change conversion or `t.Parallel()`.

## Library packages

The command is the supported interface. The stage packages under `internal/` can change without a version bump of the JSON schema. Two names are importable on purpose:

| Import | Use |
| --- | --- |
| `github.com/Go-Unsuite/unsuite/analyzer` | The `analysis.Analyzer` for `go vet` and golangci-lint |
| `github.com/Go-Unsuite/unsuite/cmd/unsuite` | The command `main` |

JSON documents from `analyze` and `migrate` are the stable output. A breaking change increments `schema`.

An empty `assertions` list is `[]`, with or without `--verify`. `skipped` is omitted when no package was skipped. A dry-run `migrate --json` on the cart suite and a `migrate --json --verify` on the same suite both printed `"assertions": []`.

## Reporting and write safety

`--summary` is a separate compact format, specified in
[summary-schema.md](summary-schema.md). It works as text or JSON. Omit it for
full findings, discovery, plans, diffs, and verification output. Neither a
successful exit nor a large plan proves that all changes were applied.

With `--json`, tool errors (exit 2) print one document on stdout:

```json
{"schema":1,"format":"error","command":"migrate","code":"tool_error","message":"...","written":[]}
```

`code` is `timeout`, `canceled`, `source_changed`, `write_failed`, or the
general `tool_error`. `message` is human-readable; do not parse it as a stable
error code. `written`
is a sorted list of paths already applied if a write failed partway through.
Errors also print on stderr. Exit 1 still returns the normal report, and can
mean some changes were successfully written.

The loader hashes the exact source bytes it parses. Migration compares those
hashes with the source snapshot before rewriting, then checks that snapshot
again before applying changes. This catches edits made during loading,
analysis, and verification. Existing file symlinks and other non-regular
targets are refused. Every replacement is staged beside its target, synced,
and closed before any target is changed; permissions are preserved, and each
replacement uses an atomic rename. A multi-file migration is not a filesystem
transaction. An interruption or later filesystem error can leave some files
applied. There is also a small race between the final content check and each
rename; coordinate edits when running a migration.

Verification uses one resolved shuffle seed for rewritten tests, baseline
comparisons, and sequential retries. A baseline passing once does not prove
that a failure was caused by migration. `--count` repeats tests with that seed;
rerun with other seeds when investigating order dependence. `--jobs=1` avoids
adding concurrency between package verification processes. Higher values are
opt-in because packages may share databases or services.

SIGINT and SIGTERM cancel the operation. On Linux and macOS, verification
cancellation kills the Go command's process group, including test children.
On other platforms only the direct Go process is guaranteed to be killed.
`--timings` excludes report rendering; its stages are `load`, `discover`,
`analyze`, and, for migration, `plan`, `rewrite`, `assertions`, `verify`, and
`write` when those phases run. `verify` includes baseline checks and retries;
`rewrite` includes sequential fallback rewrites. Durations are observational
and never change the default deterministic stdout.
