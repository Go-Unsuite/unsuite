package model

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"

	"github.com/mchau/unsuite/internal/load"
)

// PackageFacts retains typed syntax for safety analysis, including declarations
// excluded from discovery (custom base suites and package-level helpers).
// Consumers must treat the syntax and type information as read-only.
type PackageFacts struct {
	Path      string
	Types     *types.Package
	TypesInfo *types.Info
	Files     []*ast.File
	Structs   []StructFacts
	Functions []FunctionFacts
	positions map[token.Pos]Position
}

// Position resolves a syntax node's position relative to Discover's directory.
func (p PackageFacts) Position(at token.Pos) Position { return p.positions[at] }

// StructFacts describes direct embedded fields and the full pointer method set.
// A promoted method's Selection.Index has more than one element, distinguishing
// indirect hook implementations from directly declared hooks.
type StructFacts struct {
	Name     string
	Position Position
	Type     *types.Named
	Embedded []*types.Var
	Methods  *types.MethodSet
}

// FunctionFacts exposes hook bodies, signatures and package-variable writes.
// Signatures identify hook parameters and receivers; declarations preserve exact
// expressions for conversion and allow SetupSuite/TearDownSuite pairing.
type FunctionFacts struct {
	Name         string
	Position     Position
	Object       *types.Func
	Declaration  *ast.FuncDecl
	SharedWrites []Reference
	MockUses     []Reference
}

// Reference identifies an object use at its exact source location.
type Reference struct {
	Object   types.Object
	Position Position
}

func describePackage(p *load.Package, pos func(token.Pos) Position) PackageFacts {
	facts := PackageFacts{Path: p.PkgPath, Types: p.Types, TypesInfo: p.TypesInfo, Files: p.Syntax, positions: map[token.Pos]Position{}}
	for _, file := range p.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			if n != nil {
				facts.positions[n.Pos()] = pos(n.Pos())
			}
			return true
		})
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					t, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					obj, ok := p.TypesInfo.Defs[t.Name].(*types.TypeName)
					if !ok || obj.IsAlias() {
						continue
					}
					named, ok := obj.Type().(*types.Named)
					if !ok {
						continue
					}
					st, ok := named.Underlying().(*types.Struct)
					if !ok {
						continue
					}
					f := StructFacts{Name: t.Name.Name, Position: pos(t.Pos()), Type: named, Methods: types.NewMethodSet(types.NewPointer(named))}
					for i := 0; i < st.NumFields(); i++ {
						if st.Field(i).Embedded() {
							f.Embedded = append(f.Embedded, st.Field(i))
						}
					}
					facts.Structs = append(facts.Structs, f)
				}
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				obj, ok := p.TypesInfo.Defs[d.Name].(*types.Func)
				if !ok {
					continue
				}
				f := FunctionFacts{Name: d.Name.Name, Position: pos(d.Pos()), Object: obj, Declaration: d}
				ast.Inspect(d.Body, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok {
						used := p.TypesInfo.Uses[id]
						if used != nil && used.Pkg() != nil && used.Pkg().Path() == "github.com/stretchr/testify/mock" {
							f.MockUses = append(f.MockUses, Reference{used, pos(id.Pos())})
						}
					}
					var targets []ast.Expr
					switch n := n.(type) {
					case *ast.AssignStmt:
						targets = n.Lhs
					case *ast.IncDecStmt:
						targets = []ast.Expr{n.X}
					case *ast.RangeStmt:
						if n.Tok == token.ASSIGN {
							targets = []ast.Expr{n.Key, n.Value}
						}
					}
					for _, target := range targets {
						for target != nil {
							switch e := ast.Unparen(target).(type) {
							case *ast.IndexExpr:
								target = e.X
							case *ast.StarExpr:
								target = e.X
							case *ast.SelectorExpr:
								if p.TypesInfo.Selections[e] != nil {
									target = e.X
									continue
								}
								if v, ok := p.TypesInfo.Uses[e.Sel].(*types.Var); ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
									f.SharedWrites = append(f.SharedWrites, Reference{v, pos(e.Pos())})
								}
								target = nil
							case *ast.Ident:
								if v, ok := p.TypesInfo.ObjectOf(e).(*types.Var); ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
									f.SharedWrites = append(f.SharedWrites, Reference{v, pos(e.Pos())})
								}
								target = nil
							default:
								target = nil
							}
						}
					}
					return true
				})
				sort.SliceStable(f.SharedWrites, func(i, j int) bool { return positionLess(f.SharedWrites[i].Position, f.SharedWrites[j].Position) })
				facts.Functions = append(facts.Functions, f)
			}
		}
	}
	sort.Slice(facts.Structs, func(i, j int) bool { return positionLess(facts.Structs[i].Position, facts.Structs[j].Position) })
	sort.Slice(facts.Functions, func(i, j int) bool { return positionLess(facts.Functions[i].Position, facts.Functions[j].Position) })
	return facts
}
