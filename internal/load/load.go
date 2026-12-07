package load

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"go/version"
	"os/exec"
	"runtime"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Package contains a loaded package, including test files and type information.
type Package struct {
	ID         string
	Name       string
	PkgPath    string
	Fset       *token.FileSet
	Syntax     []*ast.File
	Types      *types.Package
	TypesInfo  *types.Info
	TypesSizes types.Sizes
}

// Packages loads patterns relative to dir, defaulting to ./... for no patterns.
// Load, compilation, invalid-pattern and no-match errors return no packages.
// Loading only reads the analyzed code.
func Packages(ctx context.Context, dir string, patterns []string) ([]*Package, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	for _, pattern := range patterns {
		if strings.HasPrefix(pattern, "-") {
			return nil, fmt.Errorf("load packages: flags go before patterns: %q", pattern)
		}
	}
	goenv := exec.CommandContext(ctx, "go", "env", "GOVERSION")
	goenv.Dir = dir
	if out, err := goenv.Output(); err == nil {
		if err := checkToolchain(strings.TrimSpace(string(out)), runtime.Version()); err != nil {
			return nil, fmt.Errorf("load packages: %w", err)
		}
	}
	loaded, err := packages.Load(&packages.Config{
		Context: ctx,
		Dir:     dir,
		Tests:   true,
		Mode:    packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedTypesSizes | packages.NeedModule,
	}, patterns...)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	var diagnostics []string
	packages.Visit(loaded, nil, func(p *packages.Package) {
		for _, err := range p.Errors {
			// Without NeedDeps, go list compiles packages with gc for export data
			// and reports gc output ("# pkg ...") as a list error. Roots are still
			// type-checked from source, which accepts bodiless (assembly)
			// functions, and a dependency that fails to build still surfaces as a
			// type error on its importer, so the source check is the authority.
			if err.Kind == packages.ListError && strings.HasPrefix(err.Msg, "# ") {
				continue
			}
			diagnostics = append(diagnostics, err.Error())
		}
	})
	if len(diagnostics) > 0 {
		sort.Strings(diagnostics)
		return nil, fmt.Errorf("load packages: %s", strings.Join(diagnostics, "\n"))
	}
	if len(loaded) == 0 {
		return nil, fmt.Errorf("load packages: no packages matched %s", strings.Join(patterns, " "))
	}
	result := make([]*Package, 0, len(loaded))
	for _, p := range loaded {
		// The generated test executable contains no user declarations.
		if testMain(p) {
			continue
		}
		result = append(result, &Package{
			ID: p.ID, Name: p.Name, PkgPath: p.PkgPath,
			Fset: p.Fset, Syntax: p.Syntax, Types: p.Types, TypesInfo: p.TypesInfo,
			TypesSizes: p.TypesSizes,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

// testMain reports whether p is the generated test executable, which contains
// no user declarations.
func testMain(p *packages.Package) bool {
	return strings.HasSuffix(p.PkgPath, ".test") && p.Name == "main"
}

// checkToolchain rejects a target whose Go language version is newer than the
// one unsuite was built with: the type checker and export-data reader inside
// unsuite cannot read newer language features, and fail with internal errors.
func checkToolchain(target, built string) error {
	if !version.IsValid(target) || !version.IsValid(built) {
		return nil
	}
	if version.Compare(version.Lang(target), version.Lang(built)) <= 0 {
		return nil
	}
	return fmt.Errorf("this module builds with %s, but unsuite was built with %s and cannot read newer Go; rebuild unsuite with %s or later, for example GOTOOLCHAIN=%s go install github.com/mchau/unsuite/cmd/unsuite@latest", target, built, version.Lang(target), target)
}
