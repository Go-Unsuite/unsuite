# How-to guides

The walkthrough for a suite that already converts cleanly is [tutorial.md](tutorial.md). Flag and exit-status details are in [cli.md](cli.md).

## How to analyze a module before changing it

You want the list of suites that cannot convert, and the tests that must stay sequential, without touching files.

1. From the module root, run:

   ```sh
   unsuite analyze --json ./...
   ```

2. Read stderr for `skipped package`. Those packages did not load. The command still analyzes the packages that did, and exits 1.

3. In the JSON, use the fields rather than the exit status alone:

   - `suites[].convertible` is false when a `report` finding blocks conversion. The suite will be left unchanged.
   - `suites[].tests[].can_run_in_parallel` and `tests[].can_run_in_parallel` decide `t.Parallel()`.
   - `findings[].suggested_fix` is the edit to make. `findings[].position` is `file:line:column`, relative to the working directory.

4. Confirm the command's status:

   ```text
   0  no error or blocks-parallel finding, and nothing skipped
   1  a blocker, or a skipped package
   2  the command failed; the message is on stderr
   ```

   A `report` or a P007 warning can leave the status at 0 while still keeping a suite or a test out of the parallel rewrite. Check the booleans.

## How to migrate a module and keep the tests green

You want the rewrite on disk only where `go test -race` agrees.

1. Preview one suite if the module is large. The pattern is a regular expression on the suite name:

   ```sh
   unsuite migrate --json --suite='^Store' ./...
   ```

   Suites that do not match are absent from the plan, so their files are not rewritten. Read `diagnostics` for suites that matched and still stayed unchanged. `reasons[].code` is a `report` rule id, `collision`, `base`, `analysis`, or `rewrite` (the rewriter refused the suite, for example because a hook uses a name the fixture reserves).

2. Run verification before writing:

   ```sh
   unsuite migrate --json --verify ./...
   ```

   This does not modify the module. `verification[].output` is the `go vet` or `go test` output. `already_failing: true` means the package fails that step on the original files too. Fix that first. The migration did not cause it.

3. Write the packages that passed:

   ```sh
   unsuite migrate --write --verify ./...
   ```

   Packages listed under `verification` are not written. Tests listed under `flaky` are written without `t.Parallel()`. Replay one with the reported seed:

   ```sh
   go test -race -shuffle=SEED ./the/package -run TestName
   ```

   The usual cause is shared state the rules cannot see: a file path, a port, or a global behind an interface.

4. If you also want testify assertions rewritten:

   ```sh
   unsuite migrate --write --verify --assert=stdlib ./...
   ```

   Anything left as testify is in `assertions`, and the status is 1. The rewritten checks are in the diff. Decide each leftover by hand. The reasons are specific (`ElementsMatch` has no single expression, `Nil` on an interface does not match `== nil`).

5. Run the package tests yourself and compare the number of tests with the count from before the migration. A dropped `Test*` method means a method was not covered by the plan. The rewriter refuses that case rather than deleting the method, and the suite stays unchanged.

## How to parallelize ordinary tests

You want `t.Parallel()` on tests that are already functions, not suite methods.

```sh
unsuite migrate --write --verify --parallelize ./...
```

Without `--parallelize`, ordinary tests are dropped from the plan and stay byte for byte. With it, a test that analysis marks safe gets `t.Parallel()` as its first statement. A direct `t.Run` whose callback is safe gets it too. The parent stays sequential when any child is unsafe.

Read the plan's `tests[].subtests[].reason` when a child you expected to be parallel was left sequential. The wording is the rule that fired (`the parent defers teardown`, `it writes got, which the parent and other subtests share`, and the others in [plan-schema.md](plan-schema.md)).

## How to trust a package you have reviewed

You want P007 to stop flagging a client library whose calls do not touch process-wide state.

1. Find the import path in the finding's reason. It is quoted.

2. Re-run with that exact path:

   ```sh
   unsuite analyze --trust=example.com/project/client ./...
   ```

   Repeat the flag for each path. A parent path does not cover a child path when the test calls the child directly. Trusting a package covers packages that it calls.

3. P001 and P002 inside that package are still findings. Trust does not mean "this package may set environment variables".

## How to run the rules from go vet

You want the own rules in an existing `go vet` or golangci-lint run, without the migrate command.

```sh
go build -o unsuitevet ./cmd/unsuite-vet
go vet -vettool="$PWD/unsuitevet" ./...
```

The pass reports P001, P002, P004, and P006 through P013. Suite-conversion rules (R001 through R006), flakylint, and testifylint run only in `unsuite analyze`. A golangci-lint integration should use the analyzer named `unsuite` from `github.com/Go-Unsuite/unsuite/analyzer`.

## How to migrate with an agent

Paste [agents.md](agents.md) into the target repository's `AGENTS.md`. The loop is analyze, apply `suggested_fix`, analyze again, start with `--json --summary`, preview with `--json --verify`, then `--write --verify`. The agent should not add `t.Parallel()` by hand to a test the report marks unsafe.

## Troubleshooting

| What you see | What to do |
| --- | --- |
| `flags go before patterns` | Put every flag before the package patterns. |
| `--dry-run and --write cannot be used together` | Drop one of them. The default is a preview. |
| `--style=functions is not implemented; use fixture` | Stay on `fixture`, or set `style: fixture` in `.unsuite.yaml`. No files were written. |
| `this module builds with go1.x, but unsuite was built with go1.y` | Rebuild unsuite with the module's toolchain or a newer one. See below. |
| `skipped package` on stderr | That package does not type-check. Other packages were still processed. Fix the load error or narrow the pattern. |
| Exit 1 and a suite in `diagnostics` | Read `reasons`. A `report` rule wants a source edit. `collision` means a generated name is already taken. `base` means a suite that embeds this one, or that this one embeds, stayed unchanged. |
| Exit 1 and an empty diff | Analysis found a blocker, or every suite was unchanged. The status is asking you to read the report. |
| `verification` with `already_failing: false` | The rewritten package fails `go vet` or `go test`. It was not written. The output is in the report. |
| `flaky` with a seed | The package was written. Those tests are sequential. Replay with the seed before forcing `t.Parallel()`. |
| `assertions` entries | The suite rewrite happened. Those testify calls are still testify, on purpose. |

### Toolchain mismatch

unsuite has to be built with a Go at least as new as the module it reads. The binary type-checks that module with the standard library it was compiled with.

With `GOTOOLCHAIN=local` and a `go.mod` that says `go 1.99`, `unsuite analyze` printed this and exited 2:

```text
load packages: err: exit status 1: stderr: go: go.mod requires go >= 1.99 (running go 1.26.1; GOTOOLCHAIN=local)
```

`1.99` was written into that `go.mod` to force the failure. The same wrapper appears for any version the `go` command rejects.

Separately, unsuite compares `go env GOVERSION` with the Go that compiled the binary. When the selected toolchain is newer, loading stops before any rewrite. The error names both versions and tells you to rebuild, for example `GOTOOLCHAIN=go1.27 go install github.com/Go-Unsuite/unsuite/cmd/unsuite@latest`. Use the version the error names. That second message is the text the tool formats. It was not captured from a run with two toolchains.
