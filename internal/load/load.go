package load

import (
	"context"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"go/version"
	"os/exec"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// Package contains a loaded package, including test files and type information.
type Package struct {
	ID           string
	Name         string
	PkgPath      string
	Fset         *token.FileSet
	Syntax       []*ast.File
	Types        *types.Package
	TypesInfo    *types.Info
	TypesSizes   types.Sizes
	SourceHashes map[string][32]byte
}

// Skipped is a matched package left out because it does not load or
// type-check, such as one embedding build output that is not checked in.
type Skipped struct {
	Package string `json:"package"`
	Error   string `json:"error"`
}

// Packages loads patterns relative to dir, defaulting to ./... for no patterns.
// Like go test, it ignores packages whose files build constraints exclude. A
// package that fails to load or type-check, with its test variants, is left
// out and returned in skipped; if no package loads, or a pattern is invalid or
// matches nothing, Packages returns an error. Loading only reads the analyzed
// code.
func Packages(ctx context.Context, dir string, patterns []string) ([]*Package, []Skipped, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	for _, pattern := range patterns {
		if strings.HasPrefix(pattern, "-") {
			return nil, nil, fmt.Errorf("load packages: flags go before patterns: %q", pattern)
		}
	}
	goenv := exec.CommandContext(ctx, "go", "env", "GOVERSION")
	goenv.Dir = dir
	if out, err := goenv.Output(); err == nil {
		if err := checkToolchain(strings.TrimSpace(string(out)), runtime.Version()); err != nil {
			return nil, nil, fmt.Errorf("load packages: %w", err)
		}
	}
	hashes := map[string][32]byte{}
	var hashMu sync.Mutex
	loaded, err := packages.Load(&packages.Config{
		Context: ctx,
		Dir:     dir,
		Tests:   true,
		Mode:    packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedTypesSizes | packages.NeedModule,
		ParseFile: func(fset *token.FileSet, filename string, src []byte) (*ast.File, error) {
			hash := sha256.Sum256(src)
			hashMu.Lock()
			hashes[filename] = hash
			hashMu.Unlock()
			return parser.ParseFile(fset, filename, src, parser.AllErrors|parser.ParseComments)
		},
	}, patterns...)
	if err != nil {
		return nil, nil, fmt.Errorf("load packages: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, fmt.Errorf("load packages: %w", err)
	}
	// Errors are grouped by package path, so a failing test variant also
	// leaves out the package it belongs to.
	failed := map[string][]string{}
	excluded := map[string]bool{}
	for _, p := range loaded {
		for _, err := range p.Errors {
			// Without NeedDeps, go list compiles packages with gc for export data
			// and reports gc output ("# pkg ...") as a list error. Roots are still
			// type-checked from source, which accepts bodiless (assembly)
			// functions, and a dependency that fails to build still surfaces as a
			// type error on its importer, so the source check is the authority.
			if err.Kind == packages.ListError && strings.HasPrefix(err.Msg, "# ") {
				continue
			}
			if strings.Contains(err.Msg, "build constraints exclude all Go files") {
				excluded[group(p)] = true
				continue
			}
			failed[group(p)] = append(failed[group(p)], err.Error())
		}
	}
	var result []*Package
	for _, p := range loaded {
		// The generated test executable contains no user declarations.
		if testMain(p) || failed[group(p)] != nil || (excluded[group(p)] && len(p.Syntax) == 0) {
			continue
		}
		sourceHashes := map[string][32]byte{}
		for _, file := range p.Syntax {
			filename := p.Fset.Position(file.Pos()).Filename
			if hash, ok := hashes[filename]; ok {
				sourceHashes[filename] = hash
			}
		}
		result = append(result, &Package{
			ID: p.ID, Name: p.Name, PkgPath: p.PkgPath,
			Fset: p.Fset, Syntax: p.Syntax, Types: p.Types, TypesInfo: p.TypesInfo,
			TypesSizes:   p.TypesSizes,
			SourceHashes: sourceHashes,
		})
	}
	var all []string
	skipped := []Skipped{}
	for path, errs := range failed {
		sort.Strings(errs)
		errs = slices.Compact(errs)
		all = append(all, errs...)
		skipped = append(skipped, Skipped{Package: path, Error: strings.Join(errs, "\n")})
	}
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].Package < skipped[j].Package })
	if len(result) == 0 {
		if len(all) > 0 {
			sort.Strings(all)
			return nil, nil, fmt.Errorf("load packages: %s", strings.Join(all, "\n"))
		}
		return nil, nil, fmt.Errorf("load packages: no packages matched %s", strings.Join(patterns, " "))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, skipped, nil
}

// group is the package path a package and its test variants share.
func group(p *packages.Package) string {
	return strings.TrimSuffix(strings.TrimSuffix(p.PkgPath, ".test"), "_test")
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
	return fmt.Errorf("this module builds with %s, but unsuite was built with %s and cannot read newer Go; rebuild unsuite with %s or later, for example GOTOOLCHAIN=%s go install github.com/Go-Unsuite/unsuite/cmd/unsuite@latest", target, built, version.Lang(target), target)
}
