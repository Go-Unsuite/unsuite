package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
	"github.com/Go-Unsuite/unsuite/internal/plan"
	"github.com/Go-Unsuite/unsuite/internal/rewrite"
	"github.com/Go-Unsuite/unsuite/internal/stdlib"
	"github.com/Go-Unsuite/unsuite/internal/verify"
	"github.com/pmezard/go-difflib/difflib"
)

// migrateReport is the versioned JSON output of migrate.
type migrateReport struct {
	Outcome     migrationOutcome     `json:"outcome"`
	Schema      int                  `json:"schema"`
	Settings    options              `json:"settings"`
	Plan        *plan.Report         `json:"plan"`
	Diagnostics []rewrite.Diagnostic `json:"diagnostics"`
	// Verification lists packages left unchanged because --verify failed.
	Verification []verify.Failure `json:"verification"`
	// Flaky lists tests that failed only once parallelized; they were made
	// sequential and the package migrated.
	Flaky   []flaky  `json:"flaky"`
	Changes []change `json:"changes"`
	// Assertions lists testify assertions --assert=stdlib left unchanged
	// because they have no exact standard library form.
	Assertions []stdlib.Finding `json:"assertions"`
	// Skipped lists matched packages left out because they do not load.
	Skipped []load.Skipped `json:"skipped,omitempty"`
}

// flaky records tests kept sequential because they failed under
// go test -race -shuffle=on once parallelized. Seed reproduces the failure.
type flaky struct {
	Package string   `json:"package"`
	Tests   []string `json:"tests"`
	Seed    string   `json:"seed"`
	Output  string   `json:"output"`
}

// change is one created, modified or deleted file. Diff is a unified diff
// against the original, from /dev/null for a new file and to /dev/null for a
// deleted one.
type change struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
	Deleted bool   `json:"deleted,omitempty"`
	Diff    string `json:"diff"`
}

func migrate(ctx context.Context, o options, patterns []string) error {
	var suiteFilter *regexp.Regexp
	if o.Suite != "" {
		var err error
		if suiteFilter, err = regexp.Compile(o.Suite); err != nil {
			return fmt.Errorf("suite pattern %q: %w", o.Suite, err)
		}
	}
	if o.Verify && o.Shuffle == "on" {
		o.Shuffle = strconv.FormatInt(rand.Int64(), 10)
	}
	dir, discovered, analyzed, skipped, err := analyzeDir(ctx, "migrate", patterns, o.Trust, o)
	if err != nil {
		return err
	}
	progress(o, "Planning migration")
	done := o.metrics.measure("plan")
	planned, err := plan.Build(discovered, analyzed)
	done()
	if err != nil {
		return err
	}
	restrict(planned, suiteFilter, o.Parallelize)
	sources, err := readSources(dir, planned, discovered)
	if err != nil {
		return err
	}
	progress(o, "Rewriting in memory")
	done = o.metrics.measure("rewrite")
	result, err := apply(sources, planned)
	done()
	if err != nil {
		return err
	}
	changes := diffs(sources, result.Files)
	assertions, err := plainAssertions(ctx, dir, o, sources, result)
	if err != nil {
		return err
	}
	changes = diffs(sources, result.Files)
	failures := []verify.Failure{}
	flakes := []flaky{}
	if o.Verify {
		if failures, err = verifyChanges(ctx, dir, result.Files, changes, nil, o); err != nil {
			return err
		}
		// A test that fails only once parallelized loses t.Parallel(), and its
		// package is verified once more instead of being rolled back.
		retry := map[string]flaky{}
		remaining := []verify.Failure{}
		for _, f := range failures {
			if f.Step == "test" && !f.AlreadyFailing {
				if tests := sequentialize(planned, f.Package, failingTests(f.Output)); len(tests) > 0 {
					seed := ""
					if m := shuffleSeed.FindStringSubmatch(f.Output); m != nil {
						seed = m[1]
					}
					retry[f.Package] = flaky{Package: f.Package, Tests: tests, Seed: seed, Output: f.Output}
					continue
				}
			}
			remaining = append(remaining, f)
		}
		// If the package still fails, other parallel tests interfere with each
		// other too (for example through shared files), so every test this run
		// made parallel there goes back to sequential for a last try.
		for round := 0; len(retry) > 0; round++ {
			done = o.metrics.measure("rewrite")
			result, err = apply(sources, planned)
			done()
			if err != nil {
				return err
			}
			if assertions, err = plainAssertions(ctx, dir, o, sources, result); err != nil {
				return err
			}
			changes = diffs(sources, result.Files)
			again, err := verifyChanges(ctx, dir, result.Files, changes, retry, o)
			if err != nil {
				return err
			}
			next := map[string]flaky{}
			for _, f := range again {
				if round == 0 && f.Step == "test" && !f.AlreadyFailing {
					if tests := sequentialize(planned, f.Package, nil); len(tests) > 0 {
						fl := retry[f.Package]
						fl.Tests = append(fl.Tests, tests...)
						sort.Strings(fl.Tests)
						next[f.Package] = fl
						continue
					}
				}
				delete(retry, f.Package)
				remaining = append(remaining, f)
			}
			for pkg, f := range retry {
				if _, ok := next[pkg]; !ok {
					flakes = append(flakes, f)
				}
			}
			retry = next
		}
		sort.Slice(flakes, func(i, j int) bool { return flakes[i].Package < flakes[j].Package })
		sort.Slice(remaining, func(i, j int) bool { return remaining[i].Package < remaining[j].Package })
		failures = remaining
		failed := map[string]bool{}
		for _, f := range failures {
			failed[f.Package] = true
		}
		kept := []change{}
		for _, c := range changes {
			if !failed[path.Dir(c.Path)] {
				kept = append(kept, c)
			}
		}
		changes = kept
		left := []stdlib.Finding{}
		for _, a := range assertions {
			if !failed[path.Dir(a.Position.File)] {
				left = append(left, a)
			}
		}
		assertions = left
	}
	if o.Write && len(changes) > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		progress(o, "Writing replacements")
		done = o.metrics.measure("write")
		_, err = writeSources(ctx, dir, sources, result.Files, changes)
		done()
		if err != nil {
			return err
		}
	}
	outcome := migrationResult(o, changes, failures)
	countConversions(&outcome, planned)
	if o.Summary {
		err = printMigrationSummary(o, analyzed, result.Diagnostics, failures, flakes, assertions, skipped, outcome)
	} else {
		describe(changes, sources, result.Files)
		if o.JSON {
			err = json.NewEncoder(os.Stdout).Encode(migrateReport{Schema: 1, Settings: o, Plan: planned, Diagnostics: result.Diagnostics, Verification: failures, Flaky: flakes, Changes: changes, Assertions: assertions, Skipped: skipped, Outcome: outcome})
		} else {
			err = printMigration(o, changes, result.Diagnostics, failures, flakes, assertions)
			noteSkipped(skipped)
		}
	}
	if !o.JSON && !o.Summary {
		printOutcome(outcome)
	}
	if err != nil {
		return err
	}
	if len(result.Diagnostics) > 0 || len(failures) > 0 || len(flakes) > 0 || len(skipped) > 0 || len(assertions) > 0 || analyzed.HasBlockers() {
		return errBlockers
	}
	return nil
}

// plainAssertions rewrites, with --assert=stdlib, the testify assertions of
// every test file result changed, and returns the ones it left unchanged.
func plainAssertions(ctx context.Context, dir string, o options, sources map[string][]byte, result *rewrite.Result) ([]stdlib.Finding, error) {
	done := o.metrics.measure("assertions")
	defer done()
	if o.Assert != "stdlib" {
		return []stdlib.Finding{}, nil
	}
	files := map[string][]byte{}
	for name, data := range sources {
		files[name] = data
	}
	for name, data := range result.Files {
		files[name] = data
	}
	var changed []string
	for _, c := range diffs(sources, result.Files) {
		if !c.Deleted {
			changed = append(changed, c.Path)
		}
	}
	rewritten, findings, err := stdlib.Apply(ctx, dir, files, changed)
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	for _, name := range changed {
		result.Files[name] = rewritten[name]
	}
	return findings, nil
}

// apply rewrites the sources, leaving any suite the rewriter rejects
// unchanged with its reason instead of failing the whole run.
func apply(sources map[string][]byte, planned *plan.Report) (*rewrite.Result, error) {
	for {
		result, err := rewrite.Apply(sources, planned)
		var rejected *rewrite.SuiteError
		if !errors.As(err, &rejected) {
			if err != nil {
				return nil, fmt.Errorf("migrate: %w", err)
			}
			return result, nil
		}
		found := false
		for i := range planned.Files {
			for j := range planned.Files[i].Suites {
				s := &planned.Files[i].Suites[j]
				if planned.Files[i].Package == rejected.Package && s.Name == rejected.Suite && s.Position == rejected.Position && s.Action == plan.Convert {
					s.Action, s.Conversion = plan.Unchanged, nil
					s.Reasons = append(s.Reasons, plan.Reason{Code: "rewrite", Message: rejected.Err.Error()})
					found = true
				}
			}
		}
		if !found {
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
}

// verifyChanges verifies the changed files, limited to the packages in only
// when it is not nil.
func verifyChanges(ctx context.Context, dir string, rewritten map[string][]byte, changes []change, only map[string]flaky, o options) ([]verify.Failure, error) {
	files := map[string][]byte{}
	for _, c := range changes {
		if _, ok := only[path.Dir(c.Path)]; only == nil || ok {
			files[c.Path] = rewritten[c.Path]
		}
	}
	done := o.metrics.measure("verify")
	defer done()
	return verify.PackagesWithOptions(ctx, dir, files, verify.Options{Count: o.Count, Jobs: o.Jobs, Seed: o.Shuffle, Progress: func(pkg, step string) { progress(o, "Verifying "+pkg+": "+step) }})
}

var (
	failLine    = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)`)
	shuffleSeed = regexp.MustCompile(`-test\.shuffle (\d+)`)
)

// failingTests returns the top-level names of tests that failed in go test
// output; a failing subtest counts against its top-level test.
func failingTests(output string) map[string]bool {
	names := map[string]bool{}
	for _, m := range failLine.FindAllStringSubmatch(output, -1) {
		top, _, _ := strings.Cut(m[1], "/")
		names[top] = true
	}
	return names
}

// sequentialize turns off t.Parallel() for the named tests in pkg, or for
// every test there when names is nil, including their subtests. It returns
// the tests it changed, in sorted order. An empty result means the failure
// was not caused by parallelism this run added.
func sequentialize(planned *plan.Report, pkg string, names map[string]bool) []string {
	all := names == nil
	changed := []string{}
	for i := range planned.Files {
		f := &planned.Files[i]
		if path.Dir(f.Path) != pkg {
			continue
		}
		for _, s := range f.Suites {
			if s.Conversion == nil {
				continue
			}
			for j := range s.Conversion.Tests {
				if test := &s.Conversion.Tests[j]; (all || names[test.Name]) && test.Parallel {
					test.Parallel = false
					changed = append(changed, test.Name)
				}
			}
		}
		for j := range f.Tests {
			test := &f.Tests[j]
			if !all && !names[test.Name] {
				continue
			}
			was := test.Parallel
			test.Parallel = false
			for k := range test.Subtests {
				if sub := &test.Subtests[k]; sub.Parallel {
					sub.Parallel, sub.Reason = false, "it failed under go test -race -shuffle=on once parallelized"
					was = true
				}
			}
			if was {
				changed = append(changed, test.Name)
			}
		}
	}
	sort.Strings(changed)
	return changed
}

// restrict drops suites outside --suite and, without --parallelize, ordinary
// test changes. Dropped entries are absent from the plan, so their code stays.
func restrict(planned *plan.Report, suiteFilter *regexp.Regexp, parallelize bool) {
	for i := range planned.Files {
		f := &planned.Files[i]
		if suiteFilter != nil {
			kept := []plan.Suite{}
			for _, s := range f.Suites {
				if suiteFilter.MatchString(s.Name) {
					kept = append(kept, s)
				}
			}
			f.Suites = kept
		}
		if !parallelize {
			f.Tests = []plan.Test{}
		}
	}
}

// readSources reads every Go file in each planned file's directory, because
// rewrite checks sibling files for methods and name collisions.
func readSources(dir string, planned *plan.Report, discovered *model.Report) (map[string][]byte, error) {
	sources := map[string][]byte{}
	seen := map[string]bool{}
	for _, f := range planned.Files {
		pkgDir := path.Dir(f.Path)
		if seen[pkgDir] {
			continue
		}
		seen[pkgDir] = true
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(pkgDir)))
		if err != nil {
			return nil, fmt.Errorf("migrate: read %s: %w", pkgDir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			name := path.Join(pkgDir, e.Name())
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil {
				return nil, fmt.Errorf("migrate: %w", err)
			}
			sources[name] = data
		}
	}
	for _, pkg := range discovered.Packages {
		for name, hash := range pkg.SourceHashes {
			if !seen[path.Dir(name)] {
				continue
			}
			if data, ok := sources[name]; !ok || sha256.Sum256(data) != hash {
				return nil, fmt.Errorf("migrate: %w during analysis: %s", errSourceChanged, name)
			}
		}
	}
	return sources, nil
}

// diffs lists the files after differs from before in; describe adds the text.
func diffs(before, after map[string][]byte) []change {
	changes := []change{}
	for name, data := range after {
		old, existed := before[name]
		if existed && string(old) == string(data) {
			continue
		}
		changes = append(changes, change{Path: name, Created: !existed, Deleted: data == nil})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}

// describe fills in the unified diff of each change, once, for output.
func describe(changes []change, before, after map[string][]byte) {
	for i, c := range changes {
		from, to := "a/"+c.Path, "b/"+c.Path
		if c.Created {
			from = "/dev/null"
		}
		if c.Deleted {
			to = "/dev/null"
		}
		text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
			A: lines(before[c.Path]), B: lines(after[c.Path]),
			FromFile: from, ToFile: to, Context: 3,
		})
		if err != nil {
			// GetUnifiedDiffString fails only when writing to its buffer fails.
			panic(err)
		}
		changes[i].Diff = text
	}
}

// lines splits data after each newline. Unlike difflib.SplitLines it adds no
// empty line at the end, and returns nothing for an empty file.
func lines(data []byte) []string {
	l := strings.SplitAfter(string(data), "\n")
	if l[len(l)-1] == "" {
		l = l[:len(l)-1]
	}
	return l
}

// printMigration writes the diff to stdout, so dry-run output can be piped to
// git apply, and unchanged suites with their reasons to stderr.
func printMigration(o options, changes []change, diagnostics []rewrite.Diagnostic, failures []verify.Failure, flakes []flaky, assertions []stdlib.Finding) error {
	var out strings.Builder
	for _, c := range changes {
		out.WriteString(c.Diff)
	}
	if _, err := fmt.Fprint(os.Stdout, out.String()); err != nil {
		return err
	}
	var notes strings.Builder
	for _, d := range diagnostics {
		fmt.Fprintf(&notes, "unchanged suite %s (%s:%d:%d)\n", d.Suite, d.Position.File, d.Position.Line, d.Position.Column)
		for _, r := range d.Reasons {
			fmt.Fprintf(&notes, "  %s: %s\n", r.Code, r.Message)
		}
	}
	for _, f := range failures {
		cause := "the baseline passed"
		if f.AlreadyFailing {
			cause = "it also fails without the migration"
		}
		fmt.Fprintf(&notes, "unchanged package %s: go %s failed and %s\n", f.Package, f.Step, cause)
		for _, line := range strings.Split(strings.TrimRight(f.Output, "\n"), "\n") {
			fmt.Fprintf(&notes, "  %s\n", line)
		}
	}
	for _, a := range assertions {
		fmt.Fprintf(&notes, "kept %s (%s:%d:%d): %s\n", a.Assertion, a.Position.File, a.Position.Line, a.Position.Column, a.Reason)
	}
	for _, f := range flakes {
		fmt.Fprintf(&notes, "flaky in package %s: %s failed once parallelized (-test.shuffle %s); kept sequential\n", f.Package, strings.Join(f.Tests, ", "), f.Seed)
	}
	if o.Write && len(changes) > 0 {
		removed := 0
		for _, c := range changes {
			if c.Deleted {
				removed++
			}
		}
		files := func(n int) string {
			if n == 1 {
				return "1 file"
			}
			return strconv.Itoa(n) + " files"
		}
		if removed == 0 {
			fmt.Fprintf(&notes, "wrote %s\n", files(len(changes)))
		} else {
			fmt.Fprintf(&notes, "wrote %s, removed %s\n", files(len(changes)-removed), files(removed))
		}
	}
	_, err := fmt.Fprint(os.Stderr, notes.String())
	return err
}
