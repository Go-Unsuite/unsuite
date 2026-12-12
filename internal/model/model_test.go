package model_test

import (
	"context"
	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
)

func TestAC2_ExactFieldAccessAndMethodCalls(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, _, err := load.Packages(context.Background(), dir, []string{"./testdata/discovery/helpers", "./testdata/discovery/hooks"})
	if err != nil {
		t.Fatalf("load valid suites including test files: %v", err)
	}
	report, err := model.Discover(packages, dir)
	if err != nil {
		t.Fatalf("discover loaded suites: %v", err)
	}
	if report == nil {
		t.Fatal("Discover returned nil report")
	}
	expected := map[string]map[string][3][]string{
		"HelperSuite": {
			"SetupTest": {nil, nil, {"reset"}},
			"reset":     {nil, {"Count"}, nil},
			"value":     {{"Count"}, nil, nil},
			"TestFlow":  {{"Count", "Label"}, {"Count", "Label"}, {"reset", "value"}},
		},
		"HookSuite": {
			"SetupSuite": {nil, nil, {"reset"}}, "reset": {nil, {"Count"}, nil},
			"TestWorks":     {{"Count"}, {"Count"}, nil},
			"TearDownSuite": {}, "SetupTest": {}, "TearDownTest": {}, "BeforeTest": {},
			"AfterTest": {}, "SetupSubTest": {}, "TearDownSubTest": {},
		},
	}
	for _, suite := range report.Suites {
		methods, ok := expected[suite.Name]
		if !ok {
			t.Errorf("unexpected suite %s", suite.Name)
			continue
		}
		for _, m := range append(append(append([]model.Method{}, suite.Hooks...), suite.Tests...), suite.Helpers...) {
			want, ok := methods[m.Name]
			if !ok {
				t.Errorf("unexpected method %s.%s", suite.Name, m.Name)
				continue
			}
			for i, got := range [][]string{m.Reads, m.Writes, m.Calls} {
				if len(got) != len(want[i]) || (len(got) > 0 && !reflect.DeepEqual(got, want[i])) {
					t.Errorf("%s.%s reference set %d = %v, want %v", suite.Name, m.Name, i, got, want[i])
				}
			}
			delete(methods, m.Name)
		}
		if len(methods) > 0 {
			t.Errorf("missing methods on %s: %v", suite.Name, methods)
		}
		delete(expected, suite.Name)
	}
	if len(expected) > 0 {
		t.Errorf("missing suites: %v", expected)
	}
}

func discoverFixture(t *testing.T, fixture string) *model.Report {
	t.Helper()
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, _, err := load.Packages(context.Background(), dir, []string{"./testdata/discovery/" + fixture})
	if err != nil {
		t.Fatalf("load %s fixture: %v", fixture, err)
	}
	report, err := model.Discover(packages, dir)
	if err != nil {
		t.Fatalf("discover %s fixture: %v", fixture, err)
	}
	if report == nil {
		t.Fatal("Discover returned nil report")
	}
	return report
}

func fixtureSuite(t *testing.T, report *model.Report, name string) model.Suite {
	t.Helper()
	for _, s := range report.Suites {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("expected suite %s, got %v", name, report.Suites)
	return model.Suite{}
}

func TestAC1_ExternalEntryPointRetainsSubtests(t *testing.T) {
	report := discoverFixture(t, "external")
	s := fixtureSuite(t, report, "S")
	for _, ordinary := range report.Tests {
		if ordinary.Name == "TestX" {
			t.Error("TestX starts S and must not appear as an ordinary test")
		}
	}
	if len(s.EntryPoints) != 1 || s.EntryPoints[0].Name != "TestX" {
		t.Fatalf("S entry points = %v, want only TestX", s.EntryPoints)
	}
	entry := s.EntryPoints[0]
	if entry.Package != "github.com/Go-Unsuite/unsuite/testdata/discovery/external_test" {
		t.Errorf("TestX package = %q, want external test package", entry.Package)
	}
	if len(entry.Subtests) != 1 || entry.Subtests[0].Name != "outer" {
		t.Fatalf("TestX subtests = %v, want outer", entry.Subtests)
	}
	nested := entry.Subtests[0].Subtests
	if len(nested) != 1 || nested[0].Name != "inner" {
		t.Errorf("outer subtests = %v, want inner", nested)
	}
}

func TestAC2_AddressWriteRecordsField(t *testing.T) {
	s := fixtureSuite(t, discoverFixture(t, "addresses"), "AddressSuite")
	for _, method := range s.Tests {
		if method.Name == "TestAddressWrite" {
			if !reflect.DeepEqual(method.Writes, []string{"Count"}) {
				t.Errorf("TestAddressWrite writes = %v, want [Count] for p := &s.Count; *p = 1", method.Writes)
			}
			return
		}
	}
	t.Fatal("missing AddressSuite.TestAddressWrite")
}

func TestAC3_MethodValuesAndGoCallsRecordCallee(t *testing.T) {
	s := fixtureSuite(t, discoverFixture(t, "addresses"), "AddressSuite")
	for _, name := range []string{"TestMethodValue", "TestGoCall"} {
		t.Run(name, func(t *testing.T) {
			for _, method := range s.Tests {
				if method.Name == name {
					if !reflect.DeepEqual(method.Calls, []string{"helper"}) {
						t.Errorf("%s calls = %v, want [helper]", name, method.Calls)
					}
					return
				}
			}
			t.Fatalf("missing AddressSuite.%s", name)
		})
	}
}

func TestAC4_TestVariantsDoNotDuplicateSuiteOrEntryPoint(t *testing.T) {
	report := discoverFixture(t, "external")
	if len(report.Suites) != 1 {
		t.Fatalf("suite count = %d, want exactly one S across test variants", len(report.Suites))
	}
	s := report.Suites[0]
	if s.Name != "S" {
		t.Fatalf("suite name = %q, want S", s.Name)
	}
	if len(s.EntryPoints) != 1 || s.EntryPoints[0].Name != "TestX" {
		t.Errorf("S entry points = %v, want exactly one TestX across test variants", s.EntryPoints)
	}
	if len(report.Tests) != 1 || report.Tests[0].Name != "TestOrdinary" {
		t.Errorf("ordinary tests = %v, want exactly one TestOrdinary", report.Tests)
	}
}

func TestDiscoveryPreservesLoaderMetadata(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := load.Packages(context.Background(), root, []string{"./testdata/analyze/clean"})
	if err != nil {
		t.Fatal(err)
	}
	report, err := model.Discover(loaded, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, facts := range report.Packages {
		matched := false
		for _, pkg := range loaded {
			if pkg.Types != facts.Types {
				continue
			}
			matched = true
			if facts.Fset == nil || facts.Fset != pkg.Fset {
				t.Errorf("%s: discovery must retain original loader FileSet", facts.Path)
			}
			if facts.TypesSizes == nil || facts.TypesSizes != pkg.TypesSizes {
				t.Errorf("%s: discovery must retain original loader TypesSizes", facts.Path)
			}
		}
		if !matched {
			t.Errorf("%s: no originating loaded package", facts.Path)
		}
	}
	if len(report.Packages) == 0 {
		t.Fatal("want discovered package metadata")
	}
}
