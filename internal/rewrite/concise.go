package rewrite

import (
	"go/ast"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/dstutil"
)

// Receiver values and method values keep their bound suite context. Only
// direct calls can safely replace that context with an explicit t parameter.
func conciseMethods(methods map[string]movedMethod, structure *dst.StructType, helpers map[string]bool, packages map[string]string) bool {
	if packages["assert"] == "." || packages["require"] == "." {
		return false
	}
	fields := map[string]bool{}
	for _, field := range structure.Fields.List {
		if len(field.Names) == 0 {
			sel, ok := field.Type.(*dst.SelectorExpr)
			if !ok || sel.Sel.Name != "Suite" {
				return false
			}
		}
		for _, id := range field.Names {
			if strings.Contains(" "+assertMethods+" ", " "+id.Name+" ") {
				return false
			}
			fields[id.Name] = true
		}
	}
	for _, name := range []string{"Assert", "Run", "T"} {
		if helpers[name] || fields[name] {
			return false
		}
	}
	assertions := map[string]bool{}
	for _, name := range strings.Fields(assertMethods) {
		assertions[name] = true
	}
	for _, m := range methods {
		if m.fn.Body == nil {
			return false
		}
		parents := map[dst.Node]dst.Node{}
		safe := true
		refs := receiverReferences(m)
		dstutil.Apply(m.fn, func(cur *dstutil.Cursor) bool {
			node := cur.Node()
			parents[node] = cur.Parent()
			if id, ok := node.(*dst.Ident); ok && !refs[id] && (id.Name == packages["assert"] || id.Name == packages["require"]) {
				if sel, ok := cur.Parent().(*dst.SelectorExpr); !ok || sel.Sel != id {
					if original, ok := m.file.decorator.Ast.Nodes[id].(*ast.Ident); ok && original.Obj != nil {
						safe = false
					}
				}
			}
			return true
		}, nil)
		for ref := range refs {
			if ref == m.fn.Recv.List[0].Names[0] {
				continue
			}
			sel, ok := parents[ref].(*dst.SelectorExpr)
			if !ok || sel.X != ref {
				return false
			}
			if !fields[sel.Sel.Name] {
				call, ok := parents[sel].(*dst.CallExpr)
				if !ok || call.Fun != sel {
					return false
				}
				switch name := sel.Sel.Name; {
				case helpers[name], assertions[name], name == "Run", name == "T":
				case name == "Assert", name == "Require":
					outer, ok := parents[call].(*dst.SelectorExpr)
					if !ok || !assertions[outer.Sel.Name] {
						return false
					}
					if invocation, ok := parents[outer].(*dst.CallExpr); !ok || invocation.Fun != outer {
						return false
					}
				default:
					return false
				}
			}
			for node := parents[ref]; node != nil; node = parents[node] {
				if lit, ok := node.(*dst.FuncLit); ok {
					call, ok := parents[lit].(*dst.CallExpr)
					if !ok {
						return false
					}
					sel, ok := call.Fun.(*dst.SelectorExpr)
					if !ok || subtestCall(call, sel) != lit {
						return false
					}
					if id, ok := sel.X.(*dst.Ident); !ok || !refs[id] {
						return false
					}
				}
			}
		}
		if !safe {
			return false
		}
	}
	return true
}

func prependTestingParam(fn *dst.FuncDecl, name, testing string) {
	if fn.Type.Params == nil {
		fn.Type.Params = &dst.FieldList{}
	}
	for _, field := range fn.Type.Params.List {
		if len(field.Names) == 0 {
			field.Names = []*dst.Ident{dst.NewIdent("_")}
		}
	}
	field := &dst.Field{Names: []*dst.Ident{dst.NewIdent(name)}, Type: &dst.StarExpr{X: qualified(testing, "T")}}
	fn.Type.Params.List = append([]*dst.Field{field}, fn.Type.Params.List...)
}

func conciseCall(call *dst.CallExpr, refs map[*dst.Ident]bool, n names) {
	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}
	if id, ok := sel.X.(*dst.Ident); ok && refs[id] {
		if n.helpers[sel.Sel.Name] {
			call.Args = append([]dst.Expr{dst.NewIdent(n.t)}, call.Args...)
		} else if strings.Contains(" "+assertMethods+" ", " "+sel.Sel.Name+" ") {
			call.Fun = qualified(n.assert, sel.Sel.Name)
			call.Args = append([]dst.Expr{dst.NewIdent(n.t)}, call.Args...)
		}
		return
	}
	inner, ok := sel.X.(*dst.CallExpr)
	if !ok || len(inner.Args) != 0 {
		return
	}
	accessor, ok := inner.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}
	id, ok := accessor.X.(*dst.Ident)
	if !ok || !refs[id] || (accessor.Sel.Name != "Assert" && accessor.Sel.Name != "Require") {
		return
	}
	pkg := n.assert
	if accessor.Sel.Name == "Require" {
		pkg = n.require
	}
	call.Fun = qualified(pkg, sel.Sel.Name)
	call.Args = append([]dst.Expr{dst.NewIdent(n.t)}, call.Args...)
}
