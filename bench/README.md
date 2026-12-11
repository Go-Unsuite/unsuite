# Benchmark corpus

`corpus.tsv` pins each repository to a commit. `run.sh` reproduces every
number: for each repository it times `go test -count=1 ./...`, runs
`unsuite analyze`, runs `unsuite migrate --parallelize --verify --write`, and
times the tests again. Both versions are warmed once, then measured five times
by default. `seconds` is the median; individual samples, min/max, standard
deviation, and every measured exit code are retained. Python 3 and jq are
required. `BENCH_REPEAT=3` selects three measured runs per version.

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
- `<repo>.analyze.timings.json` and `<repo>.migrate.timings.json`: stage durations
  from `--timings`.
- `<repo>.summary.json`: the numbers derived from those files: suites and how
  many converted, why the rest stayed unchanged, blocking findings by rule,
  tests running in parallel, packages that failed verification, tests kept
  sequential after verification, and test wall time before and after. It also records complete analysis and
  migration wall times and their stage timings. Conversion and parallel counts
  exclude packages rejected by verification, rather than counting the plan
  as applied work.

Wall times depend on the machine and its load, so compare them only within one
run. Keep the machine otherwise idle. The harness runs the original version
first and rewritten version second; warmups reduce build-cache bias but do not
eliminate drift or external-service variation. Failed test runs remain visible
and must not be treated as successful speedups. CPU-bound suites gain little from `t.Parallel()`, and tests blocked by
P011 (shared database) show their speedup only once go-txdb isolation lands.

## Latest run: `results/a37a695`

This run uses one warmup and five measured test runs per version. It records
accepted conversions separately from the plan:

| Repository | Accepted / total suites (planned) | Parallel tests | Median tests before - after | Test result |
| --- | --- | --- | --- | --- |
| goravel/framework | 109 / 129 (113 planned) | 1310 | 38.44 s - 38.01 s | Fails before and after |
| temporalio/sdk-go | 12 / 20 (12 planned) | 261 | 50.34 s - 50.47 s | All measured runs pass |
| gotify/server | 10 / 17 (16 planned) | 11 | 19.90 s - 19.78 s | Fails before and after |

The measured differences do not establish a speedup. No new failing packages
appeared in the repeated post-migration runs. Goravel already fails in
`database/migration`, `route/console`, and `support/debug`. Gotify already fails
in its root, `router`, `ui`, and `test` packages. Inspect the retained logs for
individual failures; a failing benchmark is not a successful performance result.

Verification leaves additional packages unchanged when they fail race tests,
shuffle tests, or vet. Those rejected packages are excluded from conversion
and parallel-test counts, even when the original plan says `convert`.
Goravel kept 39 newly parallelized tests sequential after verification.

| Repository | Total migration | Verification | Share spent verifying |
| --- | --- | --- | --- |
| goravel/framework | 512.13 s | 498.42 s | 97.3% |
| temporalio/sdk-go | 172.19 s | 163.70 s | 95.1% |
| gotify/server | 103.94 s | 103.01 s | 99.1% |

These are single migration runs, not medians. Verification defaults to one
package at a time. `--jobs=2` enables bounded package concurrency when the
repository's tests can share the machine and external services safely. Stage
measurements show why verification is the first optimization target; they do
not justify weakening its checks.

## Earlier runs

`results/2bfcf64` recorded one test run per version: Goravel 48 s - 41 s,
Temporal 50 s - 50 s, and Gotify 23 s - 32 s. Its conversion and parallel
counts describe the plan and can include packages verification rejected.
Use the current harness for accepted counts and repeated samples.

`results/de07345` (Goravel 146 s - 89 s) was taken under heavy machine load
and overstates the gain. It also shows a miss before P013: Goravel's
`broadcasting/console` passed verification but failed afterwards because tests
created and deleted `app/` in the shared working directory. P013 now keeps
such tests sequential. `results/155abf4` was not retained: its
`foundation/console` failed similarly through `support.EnvFilePath`, a package
variable holding `".env"`, which P013 now follows.
