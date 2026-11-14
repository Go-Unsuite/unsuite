package analysis

import (
	"fmt"
	"go/token"
	"os"

	testifylint "github.com/Antonboom/testifylint/analyzer"
	"github.com/malikov73/flakylint/analyzers/eventuallyeffect"
	"github.com/malikov73/flakylint/analyzers/exitfatal"
	"github.com/malikov73/flakylint/analyzers/hardport"
	"github.com/malikov73/flakylint/analyzers/httptestclose"
	"github.com/malikov73/flakylint/analyzers/maporder"
	"github.com/malikov73/flakylint/analyzers/parallelglobal"
	"github.com/malikov73/flakylint/analyzers/sleepassert"
	"github.com/mchau/unsuite/internal/model"
	goanalysis "golang.org/x/tools/go/analysis"
)

// runExternal uses the original typed syntax and loader metadata. Prerequisite
// results belong to one package and are never shared between analysis runs.
func runExternal(p model.PackageFacts, report func(string, string, string, goanalysis.Diagnostic)) error {
	if p.Fset == nil || p.Types == nil || p.TypesInfo == nil || p.TypesSizes == nil {
		// Hand-built discovery reports may contain no typed syntax to analyze.
		if len(p.Files) == 0 {
			return nil
		}
		return fmt.Errorf("package %s has incomplete loader metadata", p.Path)
	}
	results := map[*goanalysis.Analyzer]interface{}{}
	var run func(*goanalysis.Analyzer, func(goanalysis.Diagnostic)) (interface{}, error)
	run = func(a *goanalysis.Analyzer, emit func(goanalysis.Diagnostic)) (interface{}, error) {
		if result, ok := results[a]; ok {
			return result, nil
		}
		required := map[*goanalysis.Analyzer]interface{}{}
		for _, dependency := range a.Requires {
			result, err := run(dependency, emit)
			if err != nil {
				return nil, err
			}
			required[dependency] = result
		}
		pass := &goanalysis.Pass{Analyzer: a, Fset: p.Fset, Files: p.Files, Pkg: p.Types, TypesInfo: p.TypesInfo, TypesSizes: p.TypesSizes, ResultOf: required, Report: emit, ReadFile: os.ReadFile}
		result, err := a.Run(pass)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.Name, err)
		}
		results[a] = result
		return result, nil
	}
	for _, a := range []*goanalysis.Analyzer{eventuallyeffect.Analyzer, exitfatal.Analyzer, hardport.Analyzer, httptestclose.Analyzer, maporder.Analyzer, parallelglobal.Analyzer, sleepassert.Analyzer} {
		if _, err := run(a, func(d goanalysis.Diagnostic) {
			report("flakylint/"+a.Name, "blocks-parallel", "https://github.com/malikov73/flakylint", d)
		}); err != nil {
			return err
		}
	}
	a := testifylint.New()
	_, err := run(a, func(d goanalysis.Diagnostic) {
		report("testifylint/"+d.Category, "warning", "https://github.com/Antonboom/testifylint", d)
	})
	return err
}

func externalSubject(p model.PackageFacts, at token.Pos, suites []Suite) (string, string) {
	for _, fn := range p.Functions {
		if fn.Declaration == nil || at < fn.Declaration.Pos() || at >= fn.Declaration.End() {
			continue
		}
		recv := receiver(fn.Object)
		for _, s := range suites {
			if s.Package == p.Path && s.Name == recv {
				if hook(fn.Name) {
					return recv, ""
				}
				if isTestMethod(fn.Name) {
					return recv, externalSubtest(fn.Subtests, at, fn.Name)
				}
				return "", ""
			}
		}
		if recv == "" && isTestMethod(fn.Name) {
			return "", externalSubtest(fn.Subtests, at, fn.Name)
		}
	}
	return "", ""
}

// Subtest diagnostics belong to the innermost literal enclosing the source.
func externalSubtest(subtests []model.SubtestFacts, at token.Pos, parent string) string {
	for _, sub := range subtests {
		if sub.Body != nil && sub.Body.Pos() <= at && at < sub.Body.End() {
			return externalSubtest(sub.Subtests, at, parent+"/"+sub.Name)
		}
	}
	return parent
}

type externalOwner struct{ pkg, suite, test string }

// Helpers inherit the subjects that reach them, including callers in other packages.
func externalSubjects(discovered *model.Report, graph *callGraph, p model.PackageFacts, at token.Pos, suites []Suite) []externalOwner {
	suite, test := externalSubject(p, at, suites)
	if suite != "" || test != "" {
		return []externalOwner{{p.Path, suite, test}}
	}
	var target string
	for _, fn := range p.Functions {
		if fn.Declaration.Pos() <= at && at < fn.Declaration.End() {
			target = functionKey(fn.Object)
			break
		}
	}
	var owners []externalOwner
	if target != "" {
		for _, caller := range discovered.Packages {
			for _, fn := range caller.Functions {
				s, t := externalSubject(caller, fn.Declaration.Pos(), suites)
				if s == "" && t == "" {
					continue
				}
				for _, reached := range graph.reachable(fn) {
					if functionKey(reached.Object) == target {
						owners = append(owners, externalOwner{caller.Path, s, t})
						break
					}
				}
			}
		}
	}
	if len(owners) == 0 {
		return []externalOwner{{pkg: p.Path}}
	}
	return owners
}
