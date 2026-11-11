package model_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mchau/unsuite/internal/load"
	"github.com/mchau/unsuite/internal/model"
)

func TestAC2_ExactFieldAccessAndMethodCalls(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, err := load.Packages(context.Background(), dir, []string{"./testdata/discovery/helpers", "./testdata/discovery/hooks"})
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
