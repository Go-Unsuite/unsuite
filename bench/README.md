# Benchmark corpus

`corpus.tsv` pins each repository to a commit. `run.sh` reproduces every
number: for each repository it times `go test -count=1 ./...`, runs
`unsuite analyze`, runs `unsuite migrate --parallelize --verify --write`, and
times the tests again.

```sh
GOTOOLCHAIN=go1.27.0 bench/run.sh            # writes bench/results/<unsuite commit>/
BENCH_WORK=~/bench-clones bench/run.sh out/  # reuse clones, choose the output
```

Build unsuite with a Go release at least as new as every repository's
toolchain (see the `go` line in each `go.mod`); otherwise unsuite stops with an
error naming the version it needs.

Each run directory holds, per repository:

- `<repo>.analyze.json.gz` and `<repo>.migrate.json.gz`: raw unsuite output,
  gzipped (`gzip -dc` reads it back).
- `<repo>.before.txt.gz` and `<repo>.after.txt.gz`: `go test` output around
  the migration.
- `<repo>.summary.json`: the numbers derived from those files: suites and how
  many converted, why the rest stayed unchanged, blocking findings by rule,
  tests running in parallel, packages that failed verification, tests kept
  sequential after verification, and test wall time before and after.

Wall times depend on the machine and its load, so compare them only within one
run. CPU-bound suites gain little from `t.Parallel()`, and tests blocked by
P011 (shared database) show their speedup only once go-txdb isolation lands.

## Latest run: `results/2d6d1ae`

| Repository | Suites converted | Tests parallel | Kept sequential by `--verify` | `go test ./...` before → after |
| --- | --- | --- | --- | --- |
| goravel/framework | 113 of 129 | 1388 | 107 | 56 s → 54 s, both passing |
| temporalio/sdk-go | 12 of 20 | 276 | 0 | 51 s → 51 s, both passing |

Suites left unchanged are mostly R006 (entry points that do setup) and R004.
Verification rolled back nothing that the migration broke; three goravel
packages already fail under `-race -shuffle=on` and stay unchanged.

Wall time barely changes on these two repositories: their slowest packages
stay sequential (P012 shared package variables, P013 working-directory
files) or are bound by a few long tests, which `t.Parallel()` cannot split.
The earlier run, `results/de07345` (146 s → 89 s), was taken under heavy
machine load and overstates the gain.

`results/de07345` also shows the one miss before P013: goravel's
`broadcasting/console` passed verification but failed afterwards, because two
tests created and deleted `app/` in the shared working directory. P013 now
keeps such tests sequential.
