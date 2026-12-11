# Working on unsuite

unsuite rewrites testify suites into plain, parallel-safe Go tests. The spec is
`Suite-to-Parallel Migration Tool — Project Spec.md`. The README is the user
front door. User docs live in `docs/`: `tutorial.md`, `how-to.md`,
`cli.md`, `explanation.md`, `faq.md`, and `examples/`. The documentation index is `docs/README.md`.

## Layout

The pipeline runs in this order, one package per stage:

| Stage | Package | Notes |
| --- | --- | --- |
| Load | `internal/load` | `go/packages`; roots type-checked from source, dependencies from export data |
| Discover | `internal/model` | Suites, hooks, helpers, tests, subtests, call facts |
| Analyze | `internal/analysis` | Our rules (P001-P013) plus flakylint and testifylint |
| Plan | `internal/plan` | Deterministic JSON rewrite plan (`docs/plan-schema.md`) |
| Rewrite | `internal/rewrite` | `dst` rewrites that keep comments; in memory only |
| Verify | `internal/verify` | `go vet` and `go test -race -shuffle=on` through `-overlay` |
| CLI | `cmd/unsuite` | `analyze` and `migrate` |

`analyzer/` exports the active rules as a `go/analysis` pass, and
`cmd/unsuite-vet` runs it under `go vet -vettool`.

`bench/` pins real repositories and reproduces conversion and timing numbers
on them (`bench/README.md`). Run it after changing analysis or rewriting.

unsuite.dev is built from `site/` and `docs/` by `tools/sitegen`, a separate
module: `go -C tools/sitegen run . -root ../.. -out ../../_site`. `docs/` is
the only source of the manual; the build fails on a broken relative link.

Documentation navigation lives in `site/docs.js`. Run its dependency-free tests
with `node --test tests/site-navigation.test.cjs` (Node 18 or newer). The root
Go tests also exercise site generation through `docs/site_test.go`. The builder
fingerprints shared asset URLs; edit `site/`, never the generated `_site/`.

## Run the tests

```sh
go mod download
go -C tools/sitegen mod download
go test ./...
go test -race -shuffle=on ./...   # what CI should run
```

Tests are parallel; keep new ones parallel and keep every write inside
`t.TempDir()`. CLI tests share one built binary through `buildUnsuite(t)`.
Tests never fetch modules (`GOPROXY=off`), so a new dependency must already be
in the module cache and listed in `factory/trust/registry.yaml`.

`go test ./...` skips `testdata/`, so fixtures there are only loaded by tests.

Every test package must accept `go test ./... -update`, so a new test package
needs `import _ "github.com/mchau/unsuite/internal/testutil"`.

## Add a rule

1. Pick the next free ID (P003 and P005 are retired; never reuse an ID).
2. Add a fixture package under `testdata/analyze/<case>/sample_test.go` that
   triggers the rule, plus a clean counterpart if the rule has a near miss.
3. Implement it in `internal/analysis/analysis.go` through the `add(id,
   severity, suite, test, pos, reason, fix)` callback. Severity decides the
   effect: `error` and `blocks-parallel` block `t.Parallel()`, `report` also
   blocks suite conversion, `warning` informs only.
4. Write `docs/rules/<ID>.md`: what is unsafe, why, severity, and the exact fix.
   Reasons and fixes must name the file position and a concrete action, since
   agents act on them without reading the source.
5. Add the ID to the `active` set in `analyzer/analyzer.go` if it should run
   under `go vet`, and to the analyzer test lists.
6. Cover it in `cmd/unsuite/main_test.go` through the real binary (JSON and
   text output) and update `docs/rules/schema.md` if eligibility changes.

## Add a rewrite golden

1. Create `testdata/rewrite/<case>/before/` with the input package.
2. Register the case in `internal/rewrite/rewrite_test.go`: add it to the
   `TestRewriteGoldens` list, or call `checkRegressionGolden` from a test that
   builds a specific plan.
3. Run `go test ./internal/rewrite -run <that test> -update` to write `after/`
   (and `diagnostics.json` for `TestRewriteGoldens` cases).
4. Read the generated `after/` code as a reviewer would. It must be gofmt- and
   vet-clean and look hand-written; fix the rewriter rather than accept an
   awkward golden.

## Output contracts

JSON output is versioned (`"schema": 1`). Any breaking change bumps the schema.
Output is deterministic. Exit codes: 0 clean, 1 blockers or unchanged suites,
2 tool error.
