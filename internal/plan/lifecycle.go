package plan

import (
	"go/ast"
	"go/types"

	"github.com/Go-Unsuite/unsuite/internal/model"
)

// tCallsSafeInSetup are testing.T methods SetupSuite may call through s.T()
// when it runs once under the first test's t: they log or fail, and nothing
// they create outlives that test.
var tCallsSafeInSetup = map[string]bool{
	"Error": true, "Errorf": true, "Fail": true, "FailNow": true, "Failed": true,
	"Fatal": true, "Fatalf": true, "Helper": true, "Log": true, "Logf": true,
	"Name": true, "Skip": true, "SkipNow": true, "Skipf": true, "Skipped": true,
}

// method returns the declaration of a suite method by name.
func method(discovered *model.Report, s model.Suite, name string) *ast.FuncDecl {
	for _, p := range discovered.Packages {
		if p.Path != s.Package {
			continue
		}
		for _, fn := range p.Functions {
			if fn.Declaration == nil || fn.Object == nil || fn.Name != name {
				continue
			}
			sig, ok := fn.Object.Type().(*types.Signature)
			if !ok || sig.Recv() == nil {
				continue
			}
			t := sig.Recv().Type()
			if ptr, ok := t.(*types.Pointer); ok {
				t = ptr.Elem()
			}
			if named, ok := t.(*types.Named); ok && named.Obj().Name() == s.Name {
				return fn.Declaration
			}
		}
	}
	return nil
}

// suiteHookHazard reports why a SetupSuite (teardown false) or TearDownSuite
// (teardown true) body cannot run once for the whole package, or "".
// SetupSuite runs under the first test's t, so it may use assertions but not
// s.T() for anything that outlives that test. TearDownSuite runs in TestMain
// after every test has finished, so it may only use suite fields.
func suiteHookHazard(discovered *model.Report, s model.Suite, decl *ast.FuncDecl, teardown bool, seen map[*ast.FuncDecl]bool) string {
	if decl == nil || decl.Body == nil || seen[decl] {
		return ""
	}
	seen[decl] = true
	if decl.Recv == nil || len(decl.Recv.List) == 0 || len(decl.Recv.List[0].Names) == 0 {
		return ""
	}
	recv := decl.Recv.List[0].Names[0].Name
	fields := map[string]bool{}
	for _, f := range s.Fields {
		fields[f.Name] = true
	}
	helpers := map[string]bool{}
	for _, h := range s.Helpers {
		helpers[h.Name] = true
	}
	isRecv := func(e ast.Expr) bool {
		id, ok := ast.Unparen(e).(*ast.Ident)
		return ok && id.Name == recv
	}
	isT := func(e ast.Expr) bool {
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return false
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		return ok && isRecv(sel.X) && sel.Sel.Name == "T"
	}
	// Uses of the receiver and of s.T() that are accounted for.
	allowed := map[ast.Node]bool{}
	hazard := ""
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if hazard != "" {
			return false
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if isT(sel.X) && !teardown && tCallsSafeInSetup[sel.Sel.Name] {
			allowed[ast.Unparen(sel.X)] = true
		}
		if !isRecv(sel.X) {
			return true
		}
		allowed[ast.Unparen(sel.X)] = true
		switch name := sel.Sel.Name; {
		case fields[name]:
		case helpers[name]:
			if teardown {
				hazard = "TearDownSuite calls suite helper " + name + ", which can only run inside a test"
			} else {
				hazard = suiteHookHazard(discovered, s, method(discovered, s, name), false, seen)
			}
		case teardown:
			hazard = "TearDownSuite uses " + recv + "." + name + ", but it runs after all tests, where no test can report"
		case name == "T":
			// Checked as a call below: only logging and failing are allowed.
		}
		return true
	})
	if hazard != "" {
		return hazard
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if hazard != "" {
			return false
		}
		switch n := n.(type) {
		case *ast.CallExpr:
			if isT(n) && !allowed[n] {
				hazard = "SetupSuite uses " + recv + ".T() for something that would end with the first test"
			}
		case *ast.Ident:
			if n.Name == recv && !allowed[n] {
				hazard = "the hook passes the suite value " + recv + " on, so its use cannot be checked"
			}
		}
		return true
	})
	return hazard
}
