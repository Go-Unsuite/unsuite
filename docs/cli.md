# CLI reference

`unsuite` has two commands.

```text
unsuite <analyze|migrate> [flags] [packages]
```

Package patterns use the `go test` syntax and default to `./...`. Flags go before patterns. A pattern that starts with `-` is an error: `flags go before patterns`.

```sh
unsuite analyze --json ./pkg/...
unsuite migrate --write --verify --suite='^Store' ./...
```

Build from this repository with `go build -o unsuite ./cmd/unsuite`, or install with `go install github.com/mchau/unsuite/cmd/unsuite@latest`.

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
| `verification` | Packages `--verify` rejected. `step` is `vet` or `test`. `already_failing` is true when the original package fails that step too |
| `flaky` | Tests that failed only after this run made them parallel. They were put back to sequential and the package was kept. `seed` is the `-test.shuffle` seed |
| `changes` | `path`, `created`, `deleted`, and a unified `diff` |
| `assertions` | testify calls `--assert=stdlib` could not rewrite, with `position`, `assertion`, and `reason` |
| `skipped` | Matched packages that did not load or type-check |

A file the rewrite emptied down to its package clause is a change with `deleted: true` and a diff to `/dev/null`.

## Flags

Flags before the blank row are accepted by both commands. On `analyze`, only `--json` and `--trust` change the report. The others are parsed and checked, then ignored.

| Flag | Default | Effect |
| --- | --- | --- |
| `--json` | false | Print the versioned JSON document instead of text |
| `--trust` | none | Repeatable. Exact import path whose calls (and the packages those calls reach) do not raise P007. Does not hide P001 or P002 |
| `--verify` | false | `migrate` only, in effect. Run `go vet` and `go test -race -shuffle=on -count=<n>` through an overlay before writing |
| `--count` | `1` | Integer `>= 1`. Passed to `go test -count` when verifying |
| `--suite` | empty | `migrate` only, in effect. Regular expression. Suites whose names do not match are dropped from the plan and stay as they are |
| `--parallelize` | false | `migrate` only, in effect. Also add `t.Parallel()` to eligible ordinary tests and their direct subtests |
| `--assert` | `testify` | `testify` or `stdlib`. `stdlib` rewrites assertions in files the run changes |
| `--dry-run` | true | `migrate` only. Preview. This is the default |
| `--write` | false | `migrate` only. Write files. Cannot be combined with `--dry-run` |
| `--style` | `fixture` | `migrate` only. `fixture` is the only implemented style. `functions` fails with no files changed when the run would have written some |

`--help` on the command itself prints this usage plus the flag list. `unsuite --help` prints the usage line and exits 0.

## Config file

`.unsuite.yaml` is optional. unsuite looks for it in the current directory, then in parents, and stops at the first directory that contains `go.mod` or `.git`. Missing file means defaults.

```yaml
assert: testify # testify or stdlib
style: fixture  # fixture or functions
```

Those are the only keys. A duplicate key, an unknown key, or a value other than the two listed for that key is an error and nothing is written. A flag on the command line wins over the file. An inline comment starts at ` #`. Surrounding quotes are removed.

When stdout is a terminal, `assert` was not passed, and the file does not set it, unsuite prints `Using default assert=testify` to stderr. `UNSUITE_TERMINAL=1` forces that notice. `UNSUITE_TERMINAL=0` suppresses it.

## Exit status

| Status | Meaning |
| --- | --- |
| 0 | The command finished and did not need a person to look |
| 1 | A person should look. See below |
| 2 | The command itself failed: bad flags, a package pattern that matches nothing, an unreadable config, a Go toolchain newer than this binary, `--style=functions` when files would change |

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

The module `github.com/mchau/unsuite/analyzer` exports `Analyzer`, a `golang.org/x/tools/go/analysis` pass named `unsuite`. It runs the active own rules: P001, P002, P004, and P006 through P013. It does not run the R rules, flakylint, or testifylint. Those run inside `unsuite analyze`.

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
| `github.com/mchau/unsuite/analyzer` | The `analysis.Analyzer` for `go vet` and golangci-lint |
| `github.com/mchau/unsuite/cmd/unsuite` | The command `main` |

JSON documents from `analyze` and `migrate` are the stable output. A breaking change increments `schema`.
