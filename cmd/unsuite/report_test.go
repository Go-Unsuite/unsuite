package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/model"
)

func TestSummaryGroupsWithoutLosingSubjects(t *testing.T) {
	t.Parallel()
	f := model.Finding{Package: "a", RuleID: "P007", Severity: "warning", Test: "TestA", Position: model.Position{File: "helper.go", Line: 12, Column: 3}, Reason: "unknown call", SuggestedFix: "review", RuleURL: "docs/rules/P007.md"}
	g := f
	g.Package = "b"
	report := &analysis.Report{Findings: []model.Finding{f, g, f}}
	s := summarize(options{}, report)
	if len(s.Findings) != 1 || len(s.Findings[0].Subjects) != 2 || len(s.Findings[0].Effects) != 1 || s.Findings[0].Effects[0] != "blocks-parallel" {
		t.Fatalf("lost grouping or effects: %+v", s)
	}
	report.Findings = []model.Finding{g, f}
	again := summarize(options{}, report)
	a, _ := json.Marshal(s.Findings)
	b, _ := json.Marshal(again.Findings)
	if string(a) != string(b) {
		t.Errorf("unstable groups: %s vs %s", a, b)
	}
}

func TestSummaryPackageDiagnosticsDoNotInventEligibilityEffects(t *testing.T) {
	t.Parallel()
	f := model.Finding{Package: "a", RuleID: "flakylint/sleepassert", Severity: "blocks-parallel", Position: model.Position{File: "helper.go", Line: 3, Column: 1}}
	report := &analysis.Report{Findings: []model.Finding{f}}
	s := summarize(options{}, report)
	if len(s.Findings[0].Effects) != 0 {
		t.Errorf("uncalled helper blocks no test: %+v", s.Findings)
	}
	f.Test = "TestCaller"
	report.Findings = append(report.Findings, f)
	s = summarize(options{}, report)
	if len(s.Findings) != 1 || len(s.Findings[0].Effects) != 1 || len(s.Findings[0].Subjects) != 2 {
		t.Errorf("missing caller eligibility: %+v", s.Findings)
	}
}

func TestSummaryReportsReviewEvenWithExitZero(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []string{"hookspelling", "safetytrust"} {
		r := runUnsuite(t, binary, root, "0", "analyze", "--json", "--summary", "./testdata/analyze/"+fixture)
		requireCode(t, r, 0)
		var s struct {
			Format      string
			NeedsReview bool `json:"needs_review"`
			Findings    []struct {
				ID       string
				Subjects []subject
			}
		}
		if err := json.Unmarshal([]byte(r.stdout), &s); err != nil {
			t.Fatal(err)
		}
		if s.Format != "summary" || !s.NeedsReview || len(s.Findings) == 0 {
			t.Fatalf("missing review status: %s", r.stdout)
		}
		for _, f := range s.Findings {
			if len(f.ID) != 64 || len(f.Subjects) == 0 || f.Subjects[0].Package == "" {
				t.Errorf("missing identity or subject: %+v", f)
			}
		}
	}
}

func TestJSONErrorsAndIgnoredFlags(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, args := range [][]string{{"analyze", "--verify"}, {"analyze", "--assert=testify"}, {"analyze", "--suite=A"}, {"analyze", "--parallelize"}, {"migrate", "--count=2"}, {"migrate", "--jobs=2"}, {"migrate", "--shuffle=7"}, {"migrate", "--style=functions"}, {"analyze", "--timeout=-1s"}, {"analyze", "--limit=2"}, {"analyze", "--summary", "--limit=-1"}, {"analyze", "--summary", "--offset=-1"}, {"analyze", "--rule=P007"}} {
		args = append(args, "--json")
		r := runUnsuite(t, binary, repository(t, ""), "0", args...)
		requireCode(t, r, 2)
		var e struct {
			Schema                int
			Format, Code, Message string
			Written               []string
		}
		if err := json.Unmarshal([]byte(r.stdout), &e); err != nil {
			t.Fatal(err, r.stdout)
		}
		if e.Schema != 1 || e.Format != "error" || e.Code != "tool_error" || e.Message == "" || e.Written == nil {
			t.Errorf("incomplete error: %s", r.stdout)
		}
	}
}

func TestMigrationSummaryOutcomesAndTelemetry(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, write := range []bool{false, true} {
		dir := migrationRepository(t, rewardsSample)
		args := []string{"migrate", "--json", "--summary", "--verify", "--shuffle=37", "--jobs=2", "--timings", "--progress"}
		if write {
			args = append(args, "--write")
		}
		r := runUnsuite(t, binary, dir, "0", args...)
		requireCode(t, r, 0)
		var s struct {
			Outcome  *migrationOutcome
			Settings options
		}
		if err := json.Unmarshal([]byte(r.stdout), &s); err != nil {
			t.Fatal(err)
		}
		if s.Outcome == nil || len(s.Outcome.Files) != 1 || !s.Outcome.Files[0].Verified || s.Outcome.Files[0].Written != write || s.Outcome.AcceptedConversions != 1 || s.Settings.Shuffle != "37" {
			t.Fatalf("incorrect outcome: %s", r.stdout)
		}
		for _, want := range []string{"Loading packages", "Verifying .: test", `"stage_seconds"`, `"load"`, `"rewrite"`, `"verify"`} {
			if !strings.Contains(r.stderr, want) {
				t.Errorf("missing %q: %s", want, r.stderr)
			}
		}
		if strings.Contains(r.stdout, `"diff"`) || strings.Contains(r.stdout, `"plan"`) {
			t.Errorf("summary contains full details: %s", r.stdout)
		}
	}
}

func TestVersionAndTimeout(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := repository(t, "")
	r := runUnsuite(t, binary, dir, "0", "--version")
	requireCode(t, r, 0)
	if !strings.Contains(r.stdout, "unsuite") || !strings.Contains(r.stdout, "go1.") {
		t.Error(r.stdout)
	}
	r = runUnsuite(t, binary, dir, "0", "analyze", "--json", "--timeout=1ns")
	requireCode(t, r, 2)
	if !json.Valid([]byte(r.stdout)) || !strings.Contains(r.stdout, "deadline exceeded") {
		t.Errorf("missing timeout error: %+v", r)
	}
}

func TestSummaryPagesRetainGlobalStatusAndCounts(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		offset, rule string
		returned     int
	}{{"0", "P009", 2}, {"2", "P009", 2}, {"4", "P009", 2}, {"6", "P009", 0}, {"0", "P001", 0}} {
		r := runUnsuite(t, binary, root, "0", "analyze", "--json", "--summary", "--limit=2", "--offset="+tc.offset, "--rule="+tc.rule, "./testdata/analyze/hookspelling")
		requireCode(t, r, 0)
		var s struct {
			Page        findingPage
			Counts      summaryCounts
			NeedsReview bool `json:"needs_review"`
			Findings    []json.RawMessage
		}
		if err := json.Unmarshal([]byte(r.stdout), &s); err != nil {
			t.Fatal(err)
		}
		if !s.NeedsReview || s.Counts.Groups != 6 || len(s.Findings) != tc.returned || s.Page.Returned != tc.returned {
			t.Errorf("lost global counts or paging: %s", r.stdout)
		}
		if tc.offset == "0" && tc.rule == "P009" && (s.Page.Next == nil || *s.Page.Next != 2 || s.Page.Total != 6) {
			t.Errorf("missing continuation: %s", r.stdout)
		}
	}
}
