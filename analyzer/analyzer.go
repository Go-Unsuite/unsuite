// Package analyzer exposes unsuite's active safety rules as a Go analysis pass.
package analyzer

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	safety "github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
	"golang.org/x/tools/go/analysis"
)

// Analyzer reports every active own rule. P003 and P005 are retired.
var Analyzer = &analysis.Analyzer{
	Name: "unsuite",
	Doc:  "report unsafe parallel test state and suite patterns",
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("unsuite analyzer directory: %w", err)
	}
	discovered, err := model.Discover([]*load.Package{{
		ID: pass.Pkg.Path(), PkgPath: pass.Pkg.Path(), Name: pass.Pkg.Name(),
		Fset: pass.Fset, Syntax: pass.Files, Types: pass.Pkg,
		TypesInfo: pass.TypesInfo, TypesSizes: pass.TypesSizes,
	}}, dir)
	if err != nil {
		return nil, err
	}
	report := safety.AnalyzeWithOptions(discovered, safety.Options{Dir: dir, OwnOnly: true})
	active := map[string]bool{"P001": true, "P002": true, "P004": true, "P006": true, "P007": true, "P008": true, "P009": true, "P010": true, "P011": true, "P012": true, "P013": true}
	seen := map[string]bool{}
	for _, finding := range report.Findings {
		if !active[finding.RuleID] {
			continue
		}
		message := finding.RuleID + ": " + finding.Reason
		at := token.NoPos
		for _, file := range pass.Files {
			name := pass.Fset.Position(file.Pos()).Filename
			relative, relErr := filepath.Rel(dir, name)
			if relErr == nil && filepath.ToSlash(relative) == finding.Position.File {
				tf := pass.Fset.File(file.Pos())
				if finding.Position.Line > 0 && finding.Position.Line <= tf.LineCount() {
					at = tf.LineStart(finding.Position.Line) + token.Pos(finding.Position.Column-1)
				}
				break
			}
		}
		if at == token.NoPos {
			// Dependency syntax uses a separate FileSet. Never reuse its token.Pos
			// in this pass; anchor to the attributed caller and retain the origin.
			message = finding.Position.String() + ": " + message
			for _, fn := range discovered.Packages[0].Functions {
				if fn.Name == strings.Split(finding.Test, "/")[0] {
					at = fn.Declaration.Pos()
					break
				}
			}
		}
		if at == token.NoPos {
			continue
		}
		key := fmt.Sprintf("%d/%s", at, message)
		if !seen[key] {
			pass.Report(analysis.Diagnostic{Pos: at, Message: message})
			seen[key] = true
		}
	}
	return nil, nil
}
