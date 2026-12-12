package model

import (
	"go/ast"
	"go/token"
	"go/types"
	"go/version"

	"github.com/Go-Unsuite/unsuite/internal/load"
)

// parallelHazard reports why a t.Run callback must not gain t.Parallel(), or
// "" if nothing in it or its parent depends on it running sequentially.
// ponytail: syntactic checks on the callback and parent only; state shared
// through pointers handed to helpers is invisible here, which --verify backs up.
func parallelHazard(p *load.Package, parent *ast.BlockStmt, callback ast.Expr) string {
	lit, ok := ast.Unparen(callback).(*ast.FuncLit)
	if !ok {
		return "its callback is not a function literal"
	}
	if params := lit.Type.Params.List; len(params) == 0 || len(params[0].Names) == 0 || params[0].Names[0].Name == "_" {
		return "its *testing.T parameter is unnamed"
	}
	for _, f := range p.Syntax {
		if f.FileStart <= lit.Pos() && lit.Pos() < f.FileEnd {
			if v := p.TypesInfo.FileVersions[f]; v == "" || version.Compare(v, "go1.22") < 0 {
				return "files before Go 1.22 share loop variables between iterations"
			}
		}
	}
	deferred := false
	ast.Inspect(parent, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			deferred = true
		}
		return true
	})
	if deferred {
		return "the parent defers teardown, which runs before parallel subtests resume"
	}
	// captured reports a local variable of the enclosing test used inside the
	// callback. Package variables are P012's concern.
	captured := func(e ast.Expr) *types.Var {
		for {
			switch x := ast.Unparen(e).(type) {
			case *ast.SelectorExpr:
				e = x.X
				continue
			case *ast.IndexExpr:
				e = x.X
				continue
			case *ast.StarExpr:
				e = x.X
				continue
			case *ast.Ident:
				v, ok := p.TypesInfo.Uses[x].(*types.Var)
				if !ok || v.Parent() == nil || v.Parent() == p.Types.Scope() || v.IsField() {
					return nil
				}
				if v.Pos() >= lit.Pos() && v.Pos() < lit.End() {
					return nil
				}
				return v
			}
			return nil
		}
	}
	hazard := ""
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if hazard != "" {
			return false
		}
		var written []ast.Expr
		switch n := n.(type) {
		case *ast.Ident:
			if v := captured(n); v != nil {
				if ptr, ok := v.Type().(*types.Pointer); ok && types.TypeString(ptr.Elem(), nil) == "testing.T" {
					hazard = "it uses the parent's t (" + v.Name() + ")"
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				written = n.Lhs
			}
		case *ast.IncDecStmt:
			written = []ast.Expr{n.X}
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				written = []ast.Expr{n.Key, n.Value}
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				written = []ast.Expr{n.X}
			}
			if n.Op == token.ARROW && captured(n.X) != nil {
				hazard = "it receives from a channel shared with the parent"
			}
		case *ast.SendStmt:
			if captured(n.Chan) != nil {
				hazard = "it sends on a channel shared with the parent"
			}
		case *ast.CallExpr:
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && (id.Name == "delete" || id.Name == "clear") && len(n.Args) > 0 {
				if _, builtin := p.TypesInfo.Uses[id].(*types.Builtin); builtin {
					written = []ast.Expr{n.Args[0]}
				}
			}
			if sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr); ok {
				if v := captured(sel.X); v != nil {
					t := v.Type()
					if ptr, ok := t.(*types.Pointer); ok {
						t = ptr.Elem()
					}
					if named, ok := t.(*types.Named); ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "sync" {
						hazard = "it coordinates with the parent through " + v.Name()
					}
				}
			}
		}
		for _, e := range written {
			if e == nil {
				continue
			}
			if v := captured(e); v != nil {
				hazard = "it writes " + v.Name() + ", which the parent and other subtests share"
			}
		}
		return hazard == ""
	})
	return hazard
}
