package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
	"github.com/Go-Unsuite/unsuite/internal/plan"
	"github.com/Go-Unsuite/unsuite/internal/rewrite"
	"github.com/Go-Unsuite/unsuite/internal/stdlib"
	"github.com/Go-Unsuite/unsuite/internal/verify"
)

type subject struct {
	Package string `json:"package"`
	Suite   string `json:"suite"`
	Test    string `json:"test"`
}

type findingGroup struct {
	ID           string         `json:"id"`
	RuleID       string         `json:"rule_id"`
	Severity     string         `json:"severity"`
	Position     model.Position `json:"position"`
	Reason       string         `json:"reason"`
	SuggestedFix string         `json:"suggested_fix"`
	RuleURL      string         `json:"rule_url"`
	Effects      []string       `json:"effects"`
	Subjects     []subject      `json:"subjects"`
}

type summaryCounts struct {
	Suites      int `json:"suites"`
	Convertible int `json:"convertible_suites"`
	Tests       int `json:"tests"`
	Parallel    int `json:"parallel_eligible_tests"`
	Findings    int `json:"findings"`
	Groups      int `json:"finding_groups"`
	Skipped     int `json:"skipped_packages"`
}

type summaryReport struct {
	Schema       int                   `json:"schema"`
	Format       string                `json:"format"`
	Settings     options               `json:"settings"`
	NeedsReview  bool                  `json:"needs_review"`
	Counts       summaryCounts         `json:"counts"`
	Page         findingPage           `json:"page"`
	Findings     []findingGroup        `json:"findings"`
	Skipped      []load.Skipped        `json:"skipped"`
	Outcome      *migrationOutcome     `json:"outcome,omitempty"`
	Diagnostics  []rewrite.Diagnostic  `json:"diagnostics,omitempty"`
	Verification []verificationSummary `json:"verification,omitempty"`
	Flaky        []flakySummary        `json:"flaky,omitempty"`
	Assertions   []stdlib.Finding      `json:"assertions,omitempty"`
}

type findingPage struct {
	Rule     string `json:"rule,omitempty"`
	Offset   int    `json:"offset"`
	Limit    int    `json:"limit"`
	Total    int    `json:"total_groups"`
	Returned int    `json:"returned_groups"`
	Next     *int   `json:"next_offset,omitempty"`
}

type verificationSummary struct {
	Package        string `json:"package"`
	Step           string `json:"step"`
	Seed           string `json:"seed,omitempty"`
	AlreadyFailing bool   `json:"already_failing"`
}

type flakySummary struct {
	Package string   `json:"package"`
	Tests   []string `json:"tests"`
	Seed    string   `json:"seed"`
}

type migrationOutcome struct {
	State               string        `json:"state"`
	Files               []fileOutcome `json:"files"`
	RejectedPackages    []string      `json:"rejected_packages"`
	PlannedConversions  int           `json:"planned_conversions"`
	AcceptedConversions int           `json:"accepted_conversions"`
}

type fileOutcome struct {
	Path     string `json:"path"`
	Verified bool   `json:"verified"`
	Written  bool   `json:"written"`
}

func summarize(o options, report *analysis.Report) summaryReport {
	s := summaryReport{Schema: 1, Format: "summary", Settings: o, Findings: []findingGroup{}, Skipped: report.Skipped}
	if s.Skipped == nil {
		s.Skipped = []load.Skipped{}
	}
	s.Counts = summaryCounts{Suites: len(report.Suites), Findings: len(report.Findings), Skipped: len(report.Skipped)}
	for _, suite := range report.Suites {
		if suite.Convertible {
			s.Counts.Convertible++
		}
		for _, test := range suite.Tests {
			s.Counts.Tests++
			if test.CanRunInParallel {
				s.Counts.Parallel++
			}
		}
	}
	for _, test := range report.Tests {
		s.Counts.Tests++
		if test.CanRunInParallel {
			s.Counts.Parallel++
		}
	}
	groups := map[string]int{}
	for _, f := range report.Findings {
		encoded, _ := json.Marshal([]string{f.RuleID, f.Severity, f.Position.String(), f.Reason, f.SuggestedFix, f.RuleURL})
		key := string(encoded)
		i, found := groups[key]
		if !found {
			i = len(s.Findings)
			groups[key] = i
			s.Findings = append(s.Findings, findingGroup{ID: fmt.Sprintf("%x", sha256.Sum256(encoded)), RuleID: f.RuleID, Severity: f.Severity, Position: f.Position, Reason: f.Reason, SuggestedFix: f.SuggestedFix, RuleURL: f.RuleURL, Effects: []string{}, Subjects: []subject{}})
		}
		if (f.Suite != "" || f.Test != "") && len(s.Findings[i].Effects) == 0 {
			if f.Severity == "report" {
				s.Findings[i].Effects = append(s.Findings[i].Effects, "blocks-conversion")
			}
			if f.Severity == "error" || f.Severity == "blocks-parallel" || f.Severity == "report" || f.RuleID == "P007" {
				s.Findings[i].Effects = append(s.Findings[i].Effects, "blocks-parallel")
			}
		}
		s.Findings[i].Subjects = append(s.Findings[i].Subjects, subject{f.Package, f.Suite, f.Test})
	}
	for i := range s.Findings {
		g := &s.Findings[i]
		sort.Slice(g.Subjects, func(i, j int) bool {
			a, b := g.Subjects[i], g.Subjects[j]
			if a.Package != b.Package {
				return a.Package < b.Package
			}
			if a.Suite != b.Suite {
				return a.Suite < b.Suite
			}
			return a.Test < b.Test
		})
		unique := g.Subjects[:0]
		for _, subject := range g.Subjects {
			if len(unique) == 0 || unique[len(unique)-1] != subject {
				unique = append(unique, subject)
			}
		}
		g.Subjects = unique
	}
	sort.Slice(s.Findings, func(i, j int) bool {
		a, b := s.Findings[i], s.Findings[j]
		if a.Position.File != b.Position.File {
			return a.Position.File < b.Position.File
		}
		if a.Position.Line != b.Position.Line {
			return a.Position.Line < b.Position.Line
		}
		if a.Position.Column != b.Position.Column {
			return a.Position.Column < b.Position.Column
		}
		return a.ID < b.ID
	})
	s.Counts.Groups = len(s.Findings)
	s.NeedsReview = report.HasBlockers() || s.Counts.Convertible != s.Counts.Suites || s.Counts.Parallel != s.Counts.Tests || s.Counts.Skipped > 0
	selected := s.Findings[:0]
	for _, f := range s.Findings {
		if o.Rule == "" || f.RuleID == o.Rule {
			selected = append(selected, f)
		}
	}
	s.Page = findingPage{Rule: o.Rule, Offset: o.Offset, Limit: o.Limit, Total: len(selected)}
	start := min(o.Offset, len(selected))
	end := len(selected)
	if o.Limit > 0 && o.Limit < end-start {
		end = start + o.Limit
	}
	s.Findings = selected[start:end]
	s.Page.Returned = len(s.Findings)
	if end < len(selected) {
		next := end
		s.Page.Next = &next
	}
	return s
}

func printAnalysisSummary(o options, report *analysis.Report) error {
	return printSummary(o, summarize(o, report))
}

func printMigrationSummary(o options, report *analysis.Report, diagnostics []rewrite.Diagnostic, failures []verify.Failure, flakes []flaky, assertions []stdlib.Finding, skipped []load.Skipped, outcome migrationOutcome) error {
	report.Skipped = skipped
	s := summarize(o, report)
	s.Outcome = &outcome
	s.Diagnostics, s.Assertions = diagnostics, assertions
	for _, f := range failures {
		s.Verification = append(s.Verification, verificationSummary{f.Package, f.Step, f.Seed, f.AlreadyFailing})
	}
	for _, f := range flakes {
		s.Flaky = append(s.Flaky, flakySummary{f.Package, f.Tests, f.Seed})
	}
	s.NeedsReview = s.NeedsReview || len(diagnostics)+len(failures)+len(flakes)+len(assertions) > 0
	return printSummary(o, s)
}

func printSummary(o options, s summaryReport) error {
	if o.JSON {
		return json.NewEncoder(os.Stdout).Encode(s)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%d/%d suites convertible; %d/%d tests eligible for parallel execution; %d findings at %d distinct diagnostic groups; %d skipped packages; needs_review=%t\n", s.Counts.Convertible, s.Counts.Suites, s.Counts.Parallel, s.Counts.Tests, s.Counts.Findings, s.Counts.Groups, s.Counts.Skipped, s.NeedsReview)
	fmt.Fprintf(&out, "Showing %d of %d matching diagnostic groups (offset=%d, limit=%d)\n", s.Page.Returned, s.Page.Total, s.Page.Offset, s.Page.Limit)
	if s.Page.Next != nil {
		fmt.Fprintf(&out, "More findings: rerun with --summary --offset=%d and the same rule and package filters\n", *s.Page.Next)
	}
	for _, f := range s.Findings {
		fmt.Fprintf(&out, "%s %s %s (%s; %d subjects): %s\n  Fix: %s\n", f.RuleID, f.Severity, f.Position, strings.Join(f.Effects, ","), len(f.Subjects), f.Reason, f.SuggestedFix)
	}
	for _, d := range s.Diagnostics {
		for _, r := range d.Reasons {
			fmt.Fprintf(&out, "unchanged suite %s (%s): %s\n", d.Suite, d.Position, r.Message)
		}
	}
	for _, f := range s.Verification {
		fmt.Fprintf(&out, "rejected package %s: %s failed (baseline_failed=%t; seed=%s)\n", f.Package, f.Step, f.AlreadyFailing, f.Seed)
	}
	for _, f := range s.Flaky {
		fmt.Fprintf(&out, "kept sequential in %s: %s (seed=%s)\n", f.Package, strings.Join(f.Tests, ", "), f.Seed)
	}
	for _, a := range s.Assertions {
		fmt.Fprintf(&out, "kept assertion %s at %s: %s\n", a.Assertion, a.Position, a.Reason)
	}
	for _, skipped := range s.Skipped {
		fmt.Fprintf(&out, "skipped %s: %s\n", skipped.Package, skipped.Error)
	}
	if s.Outcome != nil {
		fmt.Fprintln(&out, outcomeText(*s.Outcome))
	}
	_, err := fmt.Fprint(os.Stdout, out.String())
	return err
}

func migrationResult(o options, changes []change, failures []verify.Failure) migrationOutcome {
	r := migrationOutcome{State: "preview", Files: []fileOutcome{}, RejectedPackages: []string{}}
	if o.Write {
		r.State = "written"
	}
	if len(changes) == 0 {
		r.State = "unchanged"
	}
	for _, c := range changes {
		r.Files = append(r.Files, fileOutcome{c.Path, o.Verify, o.Write})
	}
	for _, f := range failures {
		r.RejectedPackages = append(r.RejectedPackages, f.Package)
	}
	return r
}

func countConversions(outcome *migrationOutcome, planned *plan.Report) {
	rejected := map[string]bool{}
	for _, pkg := range outcome.RejectedPackages {
		rejected[pkg] = true
	}
	for _, file := range planned.Files {
		for _, suite := range file.Suites {
			if suite.Action == plan.Convert {
				outcome.PlannedConversions++
				if !rejected[path.Dir(file.Path)] {
					outcome.AcceptedConversions++
				}
			}
		}
	}
}

func outcomeText(r migrationOutcome) string {
	verified, written := 0, 0
	for _, f := range r.Files {
		if f.Verified {
			verified++
		}
		if f.Written {
			written++
		}
	}
	return fmt.Sprintf("%s: %d changed files, %d verified, %d written; %d packages rejected; %d/%d planned suite conversions accepted", r.State, len(r.Files), verified, written, len(r.RejectedPackages), r.AcceptedConversions, r.PlannedConversions)
}

func printOutcome(r migrationOutcome) { fmt.Fprintln(os.Stderr, outcomeText(r)) }

func reportError(args []string, err error) {
	wantsJSON := false
	for _, arg := range args {
		if arg == "--json" || arg == "-json" || arg == "--json=true" || arg == "-json=true" {
			wantsJSON = true
		}
		if arg == "--json=false" || arg == "-json=false" {
			wantsJSON = false
		}
	}
	if wantsJSON {
		command := ""
		if len(args) > 0 {
			command = args[0]
		}
		written := []string{}
		var failed *writeError
		if errors.As(err, &failed) {
			written = failed.Written
		}
		code := "tool_error"
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			code = "timeout"
		case errors.Is(err, context.Canceled):
			code = "canceled"
		case errors.Is(err, errSourceChanged):
			code = "source_changed"
		case failed != nil:
			code = "write_failed"
		}
		_ = json.NewEncoder(os.Stdout).Encode(struct {
			Schema  int      `json:"schema"`
			Format  string   `json:"format"`
			Command string   `json:"command"`
			Code    string   `json:"code"`
			Message string   `json:"message"`
			Written []string `json:"written"`
		}{1, "error", command, code, err.Error(), written})
	}
	fmt.Fprintln(os.Stderr, err)
}
