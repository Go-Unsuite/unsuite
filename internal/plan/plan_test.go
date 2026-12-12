package plan_test

import (
	"bytes"
	"context"
	"encoding/json"
	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
	"github.com/Go-Unsuite/unsuite/internal/plan"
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
	packages, _, err := load.Packages(context.Background(), root, patterns)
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// checkSamplePlan compares the complete public JSON plan and verifies Build is
// read-only for both its reports and every source file in the sample.
func checkSamplePlan(t *testing.T, sample string) *plan.Report {
	t.Helper()
	d, a := input(t, sample)
	beforeD, beforeA := encode(t, d), encode(t, a)
	dir := filepath.Join("../../testdata/plan", sample)
	sources, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	for _, source := range sources {
		b, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		before[source] = b
	}
	got := build(t, d, a)
	expected, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var wantJSON, gotJSON any
	if err := json.Unmarshal(expected, &wantJSON); err != nil {
		t.Fatalf("decode %s expected.json: %v", sample, err)
	}
	if err := json.Unmarshal(encode(t, got), &gotJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Errorf("%s plan differs from expected.json\ngot:\n%s\nwant:\n%s", sample, encode(t, got), expected)
	}
	if !bytes.Equal(beforeD, encode(t, d)) || !bytes.Equal(beforeA, encode(t, a)) {
		t.Error("Build modified its inputs")
	}
	for source, want := range before {
		after, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, want) {
			t.Errorf("Build modified source %s", source)
		}
	}
	return got
}

func TestAC1_ExistingSamplesMatchFullGoldenPlans(t *testing.T) {
	t.Parallel()
	for _, sample := range []string{"clean", "mixed", "reported", "collision"} {
		t.Run(sample, func(t *testing.T) { checkSamplePlan(t, sample) })
	}
}

func singleConversion(t *testing.T, got *plan.Report) *plan.Conversion {
	t.Helper()
	if len(got.Files) != 1 || len(got.Files[0].Suites) != 1 {
		t.Fatalf("want one suite in one file, got %+v", got.Files)
	}
	s := got.Files[0].Suites[0]
	if s.Action != plan.Convert || s.Conversion == nil {
		t.Fatalf("want convertible suite, got %+v", s)
	}
	return s.Conversion
}

func TestAC2_UnexportedSuiteUsesCapitalizedGeneratedNames(t *testing.T) {
	t.Parallel()
	c := singleConversion(t, checkSamplePlan(t, "unexported"))
	if c.Fixture.Type != "rewardsFixture" || c.Fixture.Constructor != "newRewardsFixture" {
		t.Errorf("want rewardsFixture and newRewardsFixture, got %+v", c.Fixture)
	}
	if len(c.Tests) != 1 || c.Tests[0].Name != "TestRewards_X" {
		t.Errorf("want TestRewards_X, got %+v", c.Tests)
	}
}

func TestAC3_LifecycleHooksFollowSetupAndCleanupRegistrationOrder(t *testing.T) {
	t.Parallel()
	c := singleConversion(t, checkSamplePlan(t, "lifecycle"))
	want := []string{"SetupSuite", "SetupTest", "BeforeTest", "TearDownSuite", "TearDownTest", "AfterTest"}
	if len(c.Hooks) != len(want) {
		t.Fatalf("want six lifecycle hooks, got %+v", c.Hooks)
	}
	// Suite hooks run once: SetupSuite into the shared fixture, TearDownSuite
	// in TestMain. Per-test hooks stay in the constructor and t.Cleanup.
	targets := []plan.HookTarget{plan.SuiteOnce, plan.FixtureConstructor, plan.FixtureConstructor, plan.TestMain, plan.Cleanup, plan.Cleanup}
	for i, name := range want {
		if h := c.Hooks[i]; h.Method.Name != name || h.Target != targets[i] {
			t.Errorf("hook %d = %+v, want %s targeting %s", i, h, name, targets[i])
		}
	}
	if c.Fixture.Shared != "lifecycleShared" || c.SuiteSetupPerTest != "" {
		t.Errorf("shared = %q, per-test reason = %q; want lifecycleShared and none", c.Fixture.Shared, c.SuiteSetupPerTest)
	}
}

func TestSubtestHooksTargetSubtests(t *testing.T) {
	t.Parallel()
	got := checkSamplePlan(t, "subtesthook")
	s := got.Files[0].Suites[0]
	if s.Action != plan.Convert || s.Conversion == nil || len(s.Conversion.Hooks) != 1 || s.Conversion.Hooks[0].Target != plan.SubtestHook {
		t.Errorf("want SetupSubTest converted with target subtest, got %+v", s)
	}
}

func TestAC4_OrdinaryNameCollisionStaysUnchanged(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ sample, reason string }{
		{"ordinarycollision", "collision"},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			got := checkSamplePlan(t, tc.sample)
			if len(got.Files) == 0 {
				t.Fatal("want planned files")
			}
			count := 0
			for _, f := range got.Files {
				for _, s := range f.Suites {
					count++
					if s.Action != plan.Unchanged || s.Conversion != nil {
						t.Errorf("want unchanged suite without conversion, got %+v", s)
					}
					found := false
					for _, r := range s.Reasons {
						found = found || r.Code == tc.reason
					}
					if !found {
						t.Errorf("want reason %q, got %+v", tc.reason, s.Reasons)
					}
				}
			}
			if count != 1 {
				t.Errorf("want one unchanged suite, got %d", count)
			}
		})
	}
}

func TestAC5_InternalAndExternalPackagesShareNewFileCollision(t *testing.T) {
	t.Parallel()
	got := checkSamplePlan(t, "packagecollision")
	if len(got.Files) != 2 || got.Files[0].Package == got.Files[1].Package {
		t.Fatalf("want files in distinct p and p_test packages, got %+v", got.Files)
	}
	for _, f := range got.Files {
		if len(f.Suites) != 1 {
			t.Fatalf("want one suite per package, got %+v", f)
		}
		s := f.Suites[0]
		if s.Action != plan.Unchanged || s.Conversion != nil {
			t.Errorf("shared new file must not be written: %+v", s)
		}
		found := false
		for _, r := range s.Reasons {
			found = found || r.Code == "collision"
		}
		if !found {
			t.Errorf("want shared-file collision reason, got %+v", s.Reasons)
		}
	}
}
