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

## Latest run: `results/de07345`

| Repository | Suites converted | Tests parallel | Kept sequential by `--verify` | `go test ./...` before → after |
| --- | --- | --- | --- | --- |
| goravel/framework | 113 of 129 | 1480 | 90 | 146 s → 89 s |
| temporalio/sdk-go | 12 of 20 | 276 | 0 | 83 s → 65 s |

Suites left unchanged are mostly R006 (entry points that do setup) and R004.
Verification rolled back nothing that the migration broke; four goravel
packages already fail under `-race -shuffle=on` and stay unchanged.

Where it fell short: goravel's `broadcasting/console` passed one verification
run but failed the later `go test`, because two of its tests now create and
delete `app/` in the working directory at the same time. Analysis does not see
filesystem paths, and one `-race -shuffle=on` run did not hit the overlap; a
higher `--count` makes such flakes likelier to surface during verification.
The machine was heavily loaded during this run, so the times are indicative.
