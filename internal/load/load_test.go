package load_test

import (
	"context"
	"github.com/Go-Unsuite/unsuite/internal/load"
	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
	"go/ast"
	"go/types"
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
	packages, _, err := load.Packages(context.Background(), dir, []string{"./testdata/discovery/plain"})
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

func TestLoaderRecordsTargetTypesSizes(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "386")
	t.Setenv("CGO_ENABLED", "0")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := load.Packages(context.Background(), root, []string{"./testdata/analyze/clean"})
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range loaded {
		if pkg.TypesSizes == nil {
			t.Errorf("%s: missing loader-recorded target sizes", pkg.ID)
			continue
		}
		if got := pkg.TypesSizes.Sizeof(types.Typ[types.Int]); got != 4 {
			t.Errorf("%s: target int size=%d, want 386 size 4", pkg.ID, got)
		}
	}
}
