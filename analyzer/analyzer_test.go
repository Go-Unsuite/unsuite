package analyzer_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Go-Unsuite/unsuite/analyzer"
	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestAC3_StandardPassReportsEveryActiveRule(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GO111MODULE", "on")
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	var pass *analysis.Analyzer = analyzer.Analyzer
	if pass == nil {
		t.Fatal("want exported standard analysis analyzer")
	}
	results := analysistest.Run(t, root, pass, "./testdata/analyze/ownpass", "./testdata/analyze/pointerwrites", "./testdata/analyze/readonlycapture", "./testdata/analyze/deferredcancel")
	seen := map[string]bool{}
	for _, result := range results {
		for _, diagnostic := range result.Diagnostics {
			for _, id := range []string{"P001", "P002", "P004", "P006", "P007", "P008", "P009", "P010", "P011", "P012", "P013"} {
				if strings.Contains(diagnostic.Message, id) {
					seen[id] = true
				}
			}
			if strings.Contains(diagnostic.Message, "P003") || strings.Contains(diagnostic.Message, "P005") {
				t.Errorf("retired rule: %s", diagnostic.Message)
			}
		}
	}
	for _, id := range []string{"P001", "P002", "P004", "P006", "P007", "P008", "P009", "P010", "P011", "P012", "P013"} {
		if !seen[id] {
			t.Errorf("missing active rule %s", id)
		}
	}
}
