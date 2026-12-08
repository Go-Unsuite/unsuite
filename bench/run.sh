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

# timed runs the module's tests, saves their output to $1, and prints the exit
# code and wall time as JSON.
timed() {
	local start code=0
	start=$(date +%s)
	go test -count=1 ./... > "$1" 2>&1 || code=$?
	printf '{"exit": %d, "seconds": %d}' "$code" $(( $(date +%s) - start ))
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
	code=0
	"$work/unsuite" analyze --json ./... > "$out/$name.analyze.json" || code=$?
	[ "$code" -le 1 ] || { echo "analyze failed for $repo" >&2; exit 2; }
	code=0
	"$work/unsuite" migrate --parallelize --verify --write --json ./... > "$out/$name.migrate.json" || code=$?
	[ "$code" -le 1 ] || { echo "migrate failed for $repo" >&2; exit 2; }
	after=$(timed "$out/$name.after.txt")
	jq -n --arg repo "$repo" --arg commit "$commit" --arg go "$(go env GOVERSION)" \
		--argjson before "$before" --argjson after "$after" \
		--slurpfile a "$out/$name.analyze.json" --slurpfile m "$out/$name.migrate.json" '
		[$m[0].plan.files[].suites[]] as $suites |
		def counts: group_by(.) | map({(.[0]): length}) | add // {};
		{repo: $repo, commit: $commit, go: $go,
		 suites: ($suites | length),
		 converted: ($suites | map(select(.action == "convert")) | length),
		 unchanged_by_reason: ([$suites[].reasons[].code] | counts),
		 blockers_by_rule: ([$a[0].findings[] | select(.severity != "warning") | .rule_id] | counts),
		 parallel_tests: ([$suites[].conversion.tests[]? | select(.parallel)] + [$m[0].plan.files[].tests[]? | select(.parallel)] | length),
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
