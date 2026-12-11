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

## Latest run: `results/2bfcf64`

| Repository | Suites converted | Tests parallel | Kept sequential by `--verify` | `go test ./...` before → after |
| --- | --- | --- | --- | --- |
| goravel/framework | 113 of 129 | 1391 | 101 | 48 s → 41 s, both passing |
| temporalio/sdk-go | 12 of 20 | 276 | 0 | 50 s → 50 s, both passing |
| gotify/server | 16 of 17 | 21 | 0 | 23 s → 32 s, same failures before and after |

gotify/server already fails without migration: `ui` embeds unbuilt assets,
`test` compares paths that macOS reaches through `/private`, and `database`
has a test that fails under `-shuffle=on`. Verification left those packages
unchanged, along with `plugin` and `plugin/compat`. Their fixtures each open a
copy of a Go plugin, and Go loads a plugin once per process, so they fail
when they run in parallel. Few gotify tests run in parallel, because every
suite calls `mode.Set`, which writes a shared package variable (P012).

Wall time barely changes: the slowest packages stay sequential (P012 shared
package variables, P013 working-directory files) or are bound by a few long
tests, which `t.Parallel()` cannot split. Times vary by several seconds
between runs, so the gotify difference is noise. The first run,
`results/de07345` (146 s → 89 s), was taken under heavy machine load and
overstates the gain.

`results/de07345` also shows the one miss before P013: goravel's
`broadcasting/console` passed verification but failed afterwards, because two
tests created and deleted `app/` in the shared working directory. P013 now
keeps such tests sequential. `results/155abf4` was not kept: there
`foundation/console` failed the same way through `support.EnvFilePath`, a
package variable holding `".env"`, which P013 now follows.
