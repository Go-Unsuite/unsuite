package load_test

import (
	"context"
	"github.com/mchau/unsuite/internal/load"
	_ "github.com/mchau/unsuite/internal/testutil"
	"go/ast"
	"path/filepath"
	"testing"
)

func TestAC1_LoadTestFilesWithFullTypes(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, err := load.Packages(context.Background(), dir, []string{"./testdata/discovery/plain"})
	if err != nil {
		t.Fatalf("load valid sample: %v", err)
	}
	found := false
	for _, p := range packages {
		if p.Fset == nil || p.Types == nil || p.TypesInfo == nil {
			t.Errorf("package %s lacks full type information", p.ID)
			continue
		}
		for _, file := range p.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				if decl, ok := n.(*ast.TypeSpec); ok && decl.Name.Name == "PlainSuite" {
					found = true
					if p.TypesInfo.Defs[decl.Name] == nil {
						t.Error("PlainSuite declaration has no resolved type")
					}
					if filepath.Base(p.Fset.Position(decl.Pos()).Filename) != "sample_test.go" {
						t.Error("suite must come from its test file")
					}
				}
				return true
			})
		}
	}
	if !found {
		t.Fatal("test-only PlainSuite was not loaded")
	}
}
