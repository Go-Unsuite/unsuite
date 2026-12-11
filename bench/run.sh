#!/usr/bin/env bash
# Reproduces every number in bench/results: for each pinned repository in
# corpus.tsv, it times the original tests, runs analyze, runs
# migrate --parallelize --verify --write, and times the tests again.
#
# Usage: bench/run.sh [results-dir]
# The default results dir is bench/results/<unsuite commit>. Clones go to
# $BENCH_WORK (default: a fresh temp dir). unsuite must be built with a Go
# release at least as new as every repository's toolchain; set GOTOOLCHAIN to
# choose it, for example GOTOOLCHAIN=go1.27.0 bench/run.sh.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-$root/bench/results/$(git -C "$root" rev-parse --short HEAD)}
work=${BENCH_WORK:-$(mktemp -d)}
mkdir -p "$out" "$work"
out=$(cd "$out" && pwd)

(cd "$root" && go build -o "$work/unsuite" ./cmd/unsuite)

# Warm both versions once and retain repeated samples at subsecond precision.
repeat=${BENCH_REPEAT:-5}
case "$repeat" in ''|*[!0-9]*) echo "BENCH_REPEAT must be positive" >&2; exit 2;; esac
[ "$repeat" -ge 1 ] || { echo "BENCH_REPEAT must be positive" >&2; exit 2; }
timed() {
	python3 "$root/bench/measure.py" --warmup 1 --repeat "$repeat" --out "$1" -- go test -count=1 ./...
}

grep -v '^#' "$root/bench/corpus.tsv" | while IFS=$'\t' read -r repo commit; do
	name=${repo//\//_}
	dir=$work/$name
	echo "== $repo@${commit:0:12}" >&2
	if [ ! -d "$dir/.git" ]; then
		git init -q "$dir"
		git -C "$dir" fetch -q --depth 1 "https://github.com/$repo" "$commit"
	fi
	git -C "$dir" checkout -q --force "$commit"
	git -C "$dir" clean -qfdx
	cd "$dir"
	go mod download
	before=$(timed "$out/$name.before.txt")
	analyze=$(python3 "$root/bench/measure.py" --out "$out/$name.analyze.timings.json" --stdout "$out/$name.analyze.json" -- "$work/unsuite" analyze --json --timings ./...)
	jq -e '(.exit == 0 or .exit == 1)' <<< "$analyze" >/dev/null || { echo "analyze failed for $repo" >&2; exit 2; }
	migrate=$(python3 "$root/bench/measure.py" --out "$out/$name.migrate.timings.json" --stdout "$out/$name.migrate.json" -- "$work/unsuite" migrate --parallelize --verify --write --json --timings ./...)
	jq -e '(.exit == 0 or .exit == 1)' <<< "$migrate" >/dev/null || { echo "migrate failed for $repo" >&2; exit 2; }
	after=$(timed "$out/$name.after.txt")
	jq -n --arg repo "$repo" --arg commit "$commit" --arg go "$(go env GOVERSION)" \
		--argjson before "$before" --argjson after "$after" --argjson analyze "$analyze" --argjson migrate "$migrate" \
	--slurpfile at "$out/$name.analyze.timings.json" --slurpfile mt "$out/$name.migrate.timings.json" \
		--slurpfile a "$out/$name.analyze.json" --slurpfile m "$out/$name.migrate.json" '
		[$m[0].plan.files[].suites[]] as $suites |
	def directory: split("/") | if length == 1 then "." else .[0:-1] | join("/") end;
	($m[0].changes | map(.path | directory) | unique) as $changed |
	[$m[0].plan.files[] | select((.path | directory) as $dir | $changed | index($dir))] as $accepted |
		def counts: group_by(.) | map({(.[0]): length}) | add // {};
		{repo: $repo, commit: $commit, go: $go,
		 suites: ($suites | length),
		 converted: $m[0].outcome.accepted_conversions,
	planned_conversions: $m[0].outcome.planned_conversions,
	analyze_seconds: $analyze.seconds, migrate_seconds: $migrate.seconds,
	analyze_stages: $at[-1].stage_seconds, migrate_stages: $mt[-1].stage_seconds,
		 unchanged_by_reason: ([$suites[].reasons[].code] | counts),
		 blockers_by_rule: ([$a[0].findings[] | select(.severity != "warning") | .rule_id] | counts),
		 parallel_tests: ([$accepted[].suites[].conversion.tests[]? | select(.parallel)] + [$accepted[].tests[]? | select(.parallel)] | length),
		 verification_failures: [$m[0].verification[] | {package, step, already_failing}],
		 kept_sequential_after_verify: ([$m[0].flaky[].tests[]] | length),
		 files_changed: ($m[0].changes | length),
		 test_before: $before, test_after: $after}' > "$out/$name.summary.json"
	# Keep machine-specific paths out of the published output.
	for f in "$out/$name".{analyze.json,migrate.json,before.txt,after.txt}; do
		sed -i.orig -e "s|$work|\$BENCH_WORK|g" -e "s|$HOME|~|g" "$f" && rm "$f.orig"
	done
	# Raw output compresses about 25x; zcat or gzip -dc reads it back.
	gzip -9f "$out/$name".{analyze.json,migrate.json,before.txt,after.txt}
	cat "$out/$name.summary.json"
done
