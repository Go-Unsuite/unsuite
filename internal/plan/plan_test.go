package plan_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mchau/unsuite/internal/analysis"
	"github.com/mchau/unsuite/internal/load"
	"github.com/mchau/unsuite/internal/model"
	"github.com/mchau/unsuite/internal/plan"
)

func input(t *testing.T, samples ...string) (*model.Report, *analysis.Report) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	patterns := make([]string, len(samples))
	for i, sample := range samples {
		patterns[i] = "./testdata/plan/" + sample
	}
	packages, err := load.Packages(context.Background(), root, patterns)
	if err != nil {
		t.Fatalf("load planning samples: %v", err)
	}
	discovered, err := model.Discover(packages, root)
	if err != nil {
		t.Fatalf("discover planning samples: %v", err)
	}
	return discovered, analysis.Analyze(discovered)
}

func build(t *testing.T, d *model.Report, a *analysis.Report) *plan.Report {
	t.Helper()
	got, err := plan.Build(d, a)
	if err != nil {
		t.Fatalf("expected rewrite plan, got error: %v", err)
	}
	if got == nil {
		t.Fatal("expected non-nil rewrite plan")
	}
	if got.Schema != 1 {
		t.Errorf("schema = %d, want 1", got.Schema)
	}
	return got
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAC1_CleanSuiteMatchesGoldenPlan(t *testing.T) {
	d, a := input(t, "clean")
	if len(a.Suites) != 1 || !a.Suites[0].Convertible {
		t.Fatalf("expected clean convertible suite: %+v", a)
	}
	beforeD, beforeA := encode(t, d), encode(t, a)
	source := "../../testdata/plan/clean/sample_test.go"
	beforeSource, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	got := build(t, d, a)
	expected, err := os.ReadFile("../../testdata/plan/clean/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	// Compare JSON values so indentation is not part of the schema contract.
	var wantJSON, gotJSON any
	if err := json.Unmarshal(expected, &wantJSON); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encode(t, got), &gotJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Errorf("plan differs from expected.json\ngot:\n%s\nwant:\n%s", encode(t, got), expected)
	}
	if !bytes.Equal(beforeD, encode(t, d)) || !bytes.Equal(beforeA, encode(t, a)) {
		t.Error("Build modified its inputs")
	}
	afterSource, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeSource, afterSource) {
		t.Error("Build modified source")
	}
}

func TestAC2_ReportFindingsAndCollisionsLeaveSuitesUnchanged(t *testing.T) {
	for _, sample := range []string{"reported", "collision"} {
		t.Run(sample, func(t *testing.T) {
			d, a := input(t, sample)
			if sample == "reported" && (len(a.Findings) == 0 || a.Findings[0].Severity != "report") {
				t.Fatal("fixture must have a report finding")
			}
			got := build(t, d, a)
			count := 0
			for _, f := range got.Files {
				for _, s := range f.Suites {
					count++
					if s.Action != plan.Unchanged || s.Conversion != nil {
						t.Errorf("%s: expected unchanged with no conversion, got %+v", s.Name, s)
					}
					if len(s.Reasons) == 0 {
						t.Errorf("%s: missing unchanged reason", s.Name)
					}
					if sample == "collision" {
						found := false
						for _, r := range s.Reasons {
							found = found || strings.Contains(strings.ToLower(r.Code+" "+r.Message), "collision")
						}
						if !found {
							t.Errorf("%s: missing collision reason: %+v", s.Name, s.Reasons)
						}
					} else {
						for _, finding := range a.Findings {
							found := false
							for _, r := range s.Reasons {
								if r.Finding != nil && *r.Finding == finding {
									found = true
								}
							}
							if !found {
								t.Errorf("missing original analysis finding: %+v", finding)
							}
						}
					}
				}
			}
			want := 1
			if sample == "collision" {
				want = 2
			}
			if count != want {
				t.Errorf("planned %d suites, want %d", count, want)
			}
		})
	}
}

func TestAC3_OnlyUnblockedSuiteTestsRunInParallel(t *testing.T) {
	d, a := input(t, "mixed")
	got := build(t, d, a)
	want := map[string]bool{"TestMixed_Safe": true, "TestMixed_Shared": false, "TestMixed_Process": false}
	seen := map[string]bool{}
	for _, f := range got.Files {
		for _, s := range f.Suites {
			if s.Action != plan.Convert || s.Conversion == nil {
				t.Fatalf("mixed suite must still convert: %+v", s)
			}
			for _, test := range s.Conversion.Tests {
				parallel, ok := want[test.Name]
				if !ok {
					t.Errorf("unexpected suite test %s", test.Name)
					continue
				}
				if test.Parallel != parallel {
					t.Errorf("%s parallel = %v, want %v", test.Name, test.Parallel, parallel)
				}
				seen[test.Name] = true
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("planned tests %v, want %v", seen, want)
	}
}

func TestAC4_OrdinaryTestsStayInSharedFileWithSelectiveParallel(t *testing.T) {
	d, a := input(t, "mixed")
	got := build(t, d, a)
	if len(got.Files) != 1 {
		t.Fatalf("expected one original file, got %+v", got.Files)
	}
	f := got.Files[0]
	if f.Path != "testdata/plan/mixed/sample_test.go" {
		t.Errorf("original file = %q", f.Path)
	}
	want := map[string]bool{"TestOrdinarySafe": true, "TestOrdinaryShared": false, "TestOrdinaryProcess": false}
	if len(f.Tests) != len(want) {
		t.Fatalf("ordinary tests = %+v, want three tests excluding runner", f.Tests)
	}
	for _, test := range f.Tests {
		parallel, ok := want[test.Name]
		if !ok || test.Parallel != parallel {
			t.Errorf("unexpected ordinary test plan: %+v", test)
		}
		if test.Position.File != f.Path {
			t.Errorf("ordinary test moved: %+v", test)
		}
		delete(want, test.Name)
	}
	if len(want) != 0 {
		t.Errorf("missing ordinary tests: %v", want)
	}
	if len(f.Suites) != 1 || f.Suites[0].Conversion == nil {
		t.Fatalf("missing suite conversion: %+v", f.Suites)
	}
	c := f.Suites[0].Conversion
	if c.NewFile != "testdata/plan/mixed/mixed_test.go" {
		t.Errorf("new file = %q", c.NewFile)
	}
	if len(c.EntryPoints) != 1 || c.EntryPoints[0].Name != "TestMixedSuite" {
		t.Errorf("runner removal = %+v", c.EntryPoints)
	}
	for _, test := range c.Tests {
		if strings.Contains(test.Name, "Ordinary") {
			t.Errorf("ordinary test incorrectly moved into suite: %+v", test)
		}
	}
}

func TestAC5_InputOrderDoesNotChangePlanJSON(t *testing.T) {
	d, a := input(t, "clean", "mixed", "collision", "reported")
	baseline := encode(t, build(t, d, a))
	// Reverse each independently: matching analysis to discovery must use identity.
	for _, reverse := range []func(){
		func() { slices.Reverse(d.Packages) },
		func() { slices.Reverse(d.Suites) },
		func() { slices.Reverse(d.Tests) },
		func() { slices.Reverse(a.Suites) },
		func() { slices.Reverse(a.Tests) },
		func() { slices.Reverse(a.Findings) },
	} {
		reverse()
		for repeat := 0; repeat < 2; repeat++ {
			if got := encode(t, build(t, d, a)); !bytes.Equal(got, baseline) {
				t.Fatalf("input order changed JSON\ngot %s\nwant %s", got, baseline)
			}
		}
	}
}
