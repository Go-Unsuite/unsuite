package analysis_test

import (
	"context"
	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
	"path/filepath"
	"testing"

	"github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
)

func TestAC3_AnalyzeWithOptionsHonorsExactTrust(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, _, err := load.Packages(context.Background(), root, []string{"./testdata/analyze/safetytrust"})
	if err != nil {
		t.Fatalf("load local fixture: %v", err)
	}
	discovered, err := model.Discover(packages, root)
	if err != nil {
		t.Fatal(err)
	}
	pkg := "github.com/Go-Unsuite/unsuite/testdata/analyze/safetyexternal"
	for _, tc := range []struct {
		name    string
		trust   []string
		warning bool
	}{
		{"untrusted", nil, true},
		{"parent is not exact", []string{"github.com/Go-Unsuite/unsuite/testdata/analyze"}, true},
		{"exact", []string{pkg}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := analysis.AnalyzeWithOptions(discovered, analysis.Options{Trust: tc.trust})
			if report == nil {
				t.Fatal("AnalyzeWithOptions returned nil; want a safety report")
			}
			found := false
			for _, f := range report.Findings {
				if f.RuleID == "P007" && f.Test == "TestDirect" {
					found = true
					if f.Severity != "warning" {
						t.Errorf("P007 severity=%s, want warning", f.Severity)
					}
				}
			}
			if found != tc.warning {
				t.Errorf("TestDirect P007=%v, want %v", found, tc.warning)
			}
			if report.HasBlockers() {
				t.Error("P007 warning alone must not count as blockers")
			}
			for _, test := range report.Tests {
				if test.Name == "TestDirect" && test.CanRunInParallel == tc.warning {
					t.Errorf("TestDirect parallel=%v, want %v", test.CanRunInParallel, !tc.warning)
				}
			}
		})
	}
}
