package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mchau/unsuite/internal/analysis"
	"github.com/mchau/unsuite/internal/load"
	"github.com/mchau/unsuite/internal/model"
	"github.com/mchau/unsuite/internal/plan"
	"github.com/mchau/unsuite/internal/rewrite"
	"github.com/mchau/unsuite/internal/verify"
	"github.com/pmezard/go-difflib/difflib"
)

// migrateReport is the versioned JSON output of migrate.
type migrateReport struct {
	Schema      int                  `json:"schema"`
	Settings    options              `json:"settings"`
	Plan        *plan.Report         `json:"plan"`
	Diagnostics []rewrite.Diagnostic `json:"diagnostics"`
	// Verification lists packages left unchanged because --verify failed.
	Verification []verify.Failure `json:"verification"`
	Changes      []change         `json:"changes"`
}

// change is one created or modified file. Diff is a unified diff against the
// original, or against /dev/null for a new file.
type change struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
	Diff    string `json:"diff"`
}

func migrate(o options, patterns []string) error {
	var suiteFilter *regexp.Regexp
	if o.Suite != "" {
		var err error
		if suiteFilter, err = regexp.Compile(o.Suite); err != nil {
			return fmt.Errorf("suite pattern %q: %w", o.Suite, err)
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("migrate: working directory: %w", err)
	}
	ctx := context.Background()
	packages, err := load.Packages(ctx, dir, patterns)
	if err != nil {
		return err
	}
	discovered, err := model.Discover(packages, dir)
	if err != nil {
		return err
	}
	analyzed := analysis.AnalyzeWithOptions(discovered, analysis.Options{Trust: o.Trust, Dir: dir, Context: ctx})
	planned, err := plan.Build(discovered, analyzed)
	if err != nil {
		return err
	}
	restrict(planned, suiteFilter, o.Parallelize)
	sources, err := readSources(dir, planned)
	if err != nil {
		return err
	}
	result, err := rewrite.Apply(sources, planned)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	changes := diffs(sources, result.Files)
	if len(changes) > 0 {
		// ponytail: refuse rather than silently emit testify fixtures; lift each
		// check as its milestone lands (functions style, M5 stdlib).
		for _, unsupported := range []struct {
			on   bool
			name string
		}{{o.Style != "fixture", "--style=" + o.Style}, {o.Assert != "testify", "--assert=" + o.Assert}} {
			if unsupported.on {
				return fmt.Errorf("migrate: %s is not implemented yet; no files were changed", unsupported.name)
			}
		}
	}
	failures := []verify.Failure{}
	if o.Verify {
		files := map[string][]byte{}
		for _, c := range changes {
			files[c.Path] = result.Files[c.Path]
		}
		if failures, err = verify.Packages(ctx, dir, files, o.Count); err != nil {
			return err
		}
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
	}
	if o.Write {
		for _, c := range changes {
			if err := writeSource(dir, c.Path, result.Files[c.Path]); err != nil {
				return err
			}
		}
	}
	if o.JSON {
		err = json.NewEncoder(os.Stdout).Encode(migrateReport{Schema: 1, Settings: o, Plan: planned, Diagnostics: result.Diagnostics, Verification: failures, Changes: changes})
	} else {
		err = printMigration(o, changes, result.Diagnostics, failures)
	}
	if err != nil {
		return err
	}
	if len(result.Diagnostics) > 0 || len(failures) > 0 || analyzed.HasBlockers() {
		return errBlockers
	}
	return nil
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
func readSources(dir string, planned *plan.Report) (map[string][]byte, error) {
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
	return sources, nil
}

func diffs(before, after map[string][]byte) []change {
	changes := []change{}
	for name, data := range after {
		old, existed := before[name]
		if existed && string(old) == string(data) {
			continue
		}
		from := "a/" + name
		if !existed {
			from = "/dev/null"
		}
		text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
			A: difflib.SplitLines(string(old)), B: difflib.SplitLines(string(data)),
			FromFile: from, ToFile: "b/" + name, Context: 3,
		})
		if err != nil {
			// GetUnifiedDiffString fails only when writing to its buffer fails.
			panic(err)
		}
		changes = append(changes, change{Path: name, Created: !existed, Diff: text})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}

func writeSource(dir, name string, data []byte) error {
	target := filepath.Join(dir, filepath.FromSlash(name))
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := os.WriteFile(target, data, mode); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// printMigration writes the diff to stdout, so dry-run output can be piped to
// git apply, and unchanged suites with their reasons to stderr.
func printMigration(o options, changes []change, diagnostics []rewrite.Diagnostic, failures []verify.Failure) error {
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
		cause := "the migration broke it"
		if f.AlreadyFailing {
			cause = "it also fails without the migration"
		}
		fmt.Fprintf(&notes, "unchanged package %s: go %s failed and %s\n", f.Package, f.Step, cause)
		for _, line := range strings.Split(strings.TrimRight(f.Output, "\n"), "\n") {
			fmt.Fprintf(&notes, "  %s\n", line)
		}
	}
	if o.Write && len(changes) > 0 {
		fmt.Fprintf(&notes, "wrote %d files\n", len(changes))
	}
	_, err := fmt.Fprint(os.Stderr, notes.String())
	return err
}
