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

- `<repo>.analyze.json` and `<repo>.migrate.json`: raw unsuite output.
- `<repo>.before.txt` and `<repo>.after.txt`: `go test` output around the
  migration.
- `<repo>.summary.json`: the numbers derived from those files: suites and how
  many converted, why the rest stayed unchanged, blocking findings by rule,
  tests running in parallel, packages that failed verification, tests kept
  sequential after verification, and test wall time before and after.

Wall times depend on the machine and its load, so compare them only within one
run. CPU-bound suites gain little from `t.Parallel()`, and tests blocked by
P011 (shared database) show their speedup only once go-txdb isolation lands.
