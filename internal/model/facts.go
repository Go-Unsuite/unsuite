package model

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"sort"
	"strings"

	"github.com/Go-Unsuite/unsuite/internal/load"
)

// PackageFacts retains typed syntax for safety analysis, including declarations
// excluded from discovery (custom base suites and package-level helpers).
// Consumers must treat the syntax and type information as read-only.
type PackageFacts struct {
	Path         string
	Types        *types.Package
	TypesInfo    *types.Info
	Fset         *token.FileSet
	TypesSizes   types.Sizes
	Files        []*ast.File
	SourceHashes map[string][32]byte
	Structs      []StructFacts
	Functions    []FunctionFacts
	positions    map[token.Pos]Position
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
	Name          string
	Position      Position
	Object        *types.Func
	Declaration   *ast.FuncDecl
	SharedWrites  []Reference
	PointerWrites map[int]bool // -1 identifies the receiver.
	MockUses      []Reference
	Calls         []CallFacts
	Subtests      []SubtestFacts
	// Safety facts retain the offending use, not just the declaration.
	WrongTFixtures    []Reference
	ParallelResources []Reference
	SharedDBWrites    []Reference
}

// CallFacts retains the resolved callee and arguments at one call site.
// Object is nil for calls that cannot be resolved statically. Generic callees
// use their origin object so they match their declaration's FunctionFacts.
type CallFacts struct {
	Object      *types.Func
	Position    Position
	Expression  *ast.CallExpr
	PointerArgs map[int]types.Object
}

// SubtestFacts separates a t.Run callback from its parent's calls, allowing
// each subtest to be analyzed as its own root without changing discovery JSON.
type SubtestFacts struct {
	Name         string
	Position     Position
	Body         *ast.BlockStmt
	Calls        []CallFacts
	Subtests     []SubtestFacts
	Unresolved   string
	SharedWrites []Reference
	// ParallelHazard says why adding t.Parallel() to this subtest could change
	// behavior; empty means it is safe as far as the parent is concerned.
	ParallelHazard string
}

// Reference identifies an object use at its exact source location.
type Reference struct {
	Object   types.Object
	Position Position
}

func describeCalls(p *load.Package, body *ast.BlockStmt, pos func(token.Pos) Position) ([]CallFacts, []SubtestFacts) {
	return describeCallsSeen(p, body, pos, map[*ast.BlockStmt]bool{})
}

func describeCallsSeen(p *load.Package, body *ast.BlockStmt, pos func(token.Pos) Position, seen map[*ast.BlockStmt]bool) ([]CallFacts, []SubtestFacts) {
	if seen[body] {
		return nil, nil
	}
	seen[body] = true
	defer delete(seen, body)
	var calls []CallFacts
	var subs []SubtestFacts
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fun := ast.Unparen(call.Fun)
		for {
			switch indexed := fun.(type) {
			case *ast.IndexExpr:
				fun = ast.Unparen(indexed.X)
			case *ast.IndexListExpr:
				fun = ast.Unparen(indexed.X)
			default:
				goto resolved
			}
		}
	resolved:
		var obj *types.Func
		switch fun := fun.(type) {
		case *ast.Ident:
			obj, _ = p.TypesInfo.ObjectOf(fun).(*types.Func)
		case *ast.SelectorExpr:
			obj, _ = p.TypesInfo.ObjectOf(fun.Sel).(*types.Func)
		}
		if obj != nil {
			obj = obj.Origin()
		}
		args := map[int]types.Object{}
		if obj != nil {
			sig := obj.Type().(*types.Signature)
			for i, arg := range call.Args {
				if i < sig.Params().Len() {
					if _, ok := sig.Params().At(i).Type().Underlying().(*types.Pointer); ok {
						args[i] = storageObject(p.TypesInfo, arg)
					}
				}
			}
			if sel, ok := fun.(*ast.SelectorExpr); ok && sig.Recv() != nil {
				if selection := p.TypesInfo.Selections[sel]; selection != nil && selection.Kind() == types.MethodExpr {
					if len(call.Args) > 0 {
						args[-1] = storageObject(p.TypesInfo, call.Args[0])
					}
					for i := 0; i < sig.Params().Len() && i+1 < len(call.Args); i++ {
						args[i] = storageObject(p.TypesInfo, call.Args[i+1])
					}
				} else {
					args[-1] = storageObject(p.TypesInfo, sel.X)
				}
			}
		}
		calls = append(calls, CallFacts{Object: obj, Position: pos(call.Pos()), Expression: call, PointerArgs: args})
		if sel, ok := fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" && testingPointer(p.TypesInfo.TypeOf(sel.X)) && len(call.Args) == 2 {
			if child := callbackBody(p, call.Args[1], map[types.Object]bool{}); child != nil {
				sub := SubtestFacts{Name: subtestName(p, call.Args[0]), Position: pos(call.Pos()), Body: child, ParallelHazard: parallelHazard(p, body, call.Args[1])}
				sub.Calls, sub.Subtests = describeCallsSeen(p, child, pos, seen)
				subs = append(subs, sub)
				// Inspect the receiver and name without attributing the child body
				// to the parent. They can themselves contain calls.
				nested, _ := describeCallsInExpr(p, sel.X, pos)
				calls = append(calls, nested...)
				nested, _ = describeCallsInExpr(p, call.Args[0], pos)
				calls = append(calls, nested...)
				return false
			}
			subs = append(subs, SubtestFacts{Name: subtestName(p, call.Args[0]), Position: pos(call.Pos()), Unresolved: types.ExprString(call.Args[1]), ParallelHazard: "its callback could not be resolved"})
			return false
		}
		return true
	})
	return calls, subs
}

func describeCallsInExpr(p *load.Package, expr ast.Expr, pos func(token.Pos) Position) ([]CallFacts, []SubtestFacts) {
	return describeCalls(p, &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: expr}}}, pos)
}

func describePackage(p *load.Package, pos func(token.Pos) Position) PackageFacts {
	facts := PackageFacts{Path: p.PkgPath, Types: p.Types, TypesInfo: p.TypesInfo, Fset: p.Fset, TypesSizes: p.TypesSizes, Files: p.Syntax, SourceHashes: map[string][32]byte{}, positions: map[token.Pos]Position{}}
	for _, file := range p.Syntax {
		if hash, ok := p.SourceHashes[p.Fset.Position(file.Pos()).Filename]; ok {
			facts.SourceHashes[pos(file.Pos()).File] = hash
		}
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
				f := FunctionFacts{PointerWrites: map[int]bool{}, Name: d.Name.Name, Position: pos(d.Pos()), Object: obj, Declaration: d}
				f.Calls, f.Subtests = describeCalls(p, d.Body, pos)
				ast.Inspect(d.Body, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok {
						used := p.TypesInfo.Uses[id]
						if used != nil && used.Pkg() != nil && used.Pkg().Path() == MockPath {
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
						original := target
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
								if v, ok := p.TypesInfo.ObjectOf(e).(*types.Var); ok {
									if v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
										f.SharedWrites = append(f.SharedWrites, Reference{v, pos(e.Pos())})
									}
									if ast.Unparen(original) != e {
										if index, ok := PointerParameter(obj, v); ok {
											f.PointerWrites[index] = true
										}
									}
								}
								target = nil
							default:
								target = nil
							}
						}
					}
					return true
				})
				sort.SliceStable(f.SharedWrites, func(i, j int) bool { return f.SharedWrites[i].Position.Less(f.SharedWrites[j].Position) })
				facts.Functions = append(facts.Functions, f)
			}
		}
	}
	// Keep shared writes on their enclosing function for the existing parent
	// diagnostic, and also retain the references on each callback root.
	var annotate func([]SubtestFacts)
	annotate = func(subs []SubtestFacts) {
		for i := range subs {
			sub := &subs[i]
			if sub.Body != nil {
				start, end := pos(sub.Body.Pos()), pos(sub.Body.End())
				for _, fn := range facts.Functions {
					for _, write := range fn.SharedWrites {
						if write.Position.File == start.File && !write.Position.Less(start) && write.Position.Less(end) {
							sub.SharedWrites = append(sub.SharedWrites, write)
						}
					}
				}
			}
			annotate(sub.Subtests)
		}
	}
	for i := range facts.Functions {
		annotate(facts.Functions[i].Subtests)
	}
	collectSafetyFacts(&facts)
	sort.Slice(facts.Structs, func(i, j int) bool { return facts.Structs[i].Position.Less(facts.Structs[j].Position) })
	sort.Slice(facts.Functions, func(i, j int) bool { return facts.Functions[i].Position.Less(facts.Functions[j].Position) })
	return facts
}

// collectSafetyFacts uses object identity so shadowed child variables remain
// distinct from their parent variables, even when both are named t or checks.
func collectSafetyFacts(p *PackageFacts) {
	info := p.TypesInfo
	object := func(e ast.Expr) types.Object {
		switch e := ast.Unparen(e).(type) {
		case *ast.Ident:
			return info.ObjectOf(e)
		case *ast.SelectorExpr:
			return info.ObjectOf(e.Sel)
		}
		return nil
	}
	shared := map[types.Object]bool{}
	for _, name := range p.Types.Scope().Names() {
		obj := p.Types.Scope().Lookup(name)
		if _, ok := obj.(*types.Var); ok && databaseType(obj.Type()) {
			shared[obj] = true
		}
	}
	for _, fn := range p.Functions {
		if fn.Name != "SetupSuite" {
			continue
		}
		ast.Inspect(fn.Declaration.Body, func(n ast.Node) bool {
			if assignment, ok := n.(*ast.AssignStmt); ok {
				for _, lhs := range assignment.Lhs {
					if obj := object(lhs); obj != nil && databaseType(obj.Type()) {
						shared[obj] = true
					}
				}
			}
			return true
		})
	}
	for i := range p.Functions {
		fn := &p.Functions[i]
		// Aliases preserve the origin of t, fixtures, resources and DB handles.
		aliases := map[types.Object]types.Object{}
		var origin func(types.Object) types.Object
		origin = func(obj types.Object) types.Object {
			seen := map[types.Object]bool{}
			for aliases[obj] != nil && !seen[obj] {
				seen[obj] = true
				obj = aliases[obj]
			}
			return obj
		}
		fixtures := map[types.Object]types.Object{}
		resources := map[types.Object]bool{}
		// A suite assertion is bound to the receiver's current testing.T.
		var testOrigin func(ast.Expr) types.Object
		testOrigin = func(e ast.Expr) types.Object {
			if testingPointer(info.TypeOf(e)) {
				if obj := object(e); obj != nil {
					return origin(obj)
				}
				if call, ok := ast.Unparen(e).(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "T" {
						return origin(object(sel.X))
					}
				}
			}
			return nil
		}
		var walk func(ast.Node, types.Object)
		walk = func(node ast.Node, child types.Object) {
			previous := resources
			resources = maps.Clone(resources)
			defer func() { resources = previous }()
			// Deferred teardown affects every value from the same binding.
			var bindings [][]types.Object
			ast.Inspect(node, func(n ast.Node) bool {
				var cleanup ast.Node
				var lhs, rhs []ast.Expr
				switch n := n.(type) {
				case *ast.FuncLit:
					return false
				case *ast.DeferStmt:
					cleanup = n.Call
				case *ast.AssignStmt:
					lhs, rhs = n.Lhs, n.Rhs
				case *ast.ValueSpec:
					for _, name := range n.Names {
						lhs = append(lhs, name)
					}
					rhs = n.Values
				}
				var group []types.Object
				for j, expr := range lhs {
					if id, ok := ast.Unparen(expr).(*ast.Ident); ok && id.Name != "_" {
						obj := info.ObjectOf(id)
						group = append(group, obj)
						if j < len(rhs) {
							if source, ok := ast.Unparen(rhs[j]).(*ast.Ident); ok {
								if v, ok := info.ObjectOf(source).(*types.Var); ok {
									bindings = append(bindings, []types.Object{obj, v})
								}
							}
						}
					}
				}
				if len(group) > 1 {
					bindings = append(bindings, group)
				}

				if cleanup != nil {
					ast.Inspect(cleanup, func(n ast.Node) bool {
						if id, ok := n.(*ast.Ident); ok {
							if v, ok := origin(info.Uses[id]).(*types.Var); ok && !v.IsField() && v.Parent() != p.Types.Scope() {
								resources[v] = true
							}
						}
						return true
					})
					return false
				}
				return true
			})
			changed := true
			for changed {
				changed = false
				for _, group := range bindings {
					bound := false
					for _, obj := range group {
						if resources[obj] {
							bound = true
							break
						}
					}
					if bound {
						for _, obj := range group {
							if obj != nil && !resources[obj] {
								resources[obj] = true
								changed = true
							}
						}
					}
				}
			}
			ast.Inspect(node, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt:
					for j, lhs := range n.Lhs {
						if j >= len(n.Rhs) {
							break
						}
						bindSafetyValue(lhs, n.Rhs[j], object, origin, testOrigin, aliases, fixtures)
					}
				case *ast.ValueSpec:
					for j, name := range n.Names {
						if j < len(n.Values) {
							bindSafetyValue(name, n.Values[j], object, origin, testOrigin, aliases, fixtures)
						}
					}
				case *ast.CallExpr:
					sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr)
					if !ok {
						return true
					}
					if sel.Sel.Name == "Run" && testingPointer(info.TypeOf(sel.X)) && len(n.Args) == 2 {
						callback, ok := n.Args[1].(*ast.FuncLit)
						if !ok {
							return true
						}
						sig, ok := info.TypeOf(callback).(*types.Signature)
						if !ok || sig.Params().Len() != 1 {
							return true
						}
						childT := sig.Params().At(0)
						parallel := false
						ast.Inspect(callback.Body, func(inner ast.Node) bool {
							if _, nested := inner.(*ast.FuncLit); nested {
								return false
							}
							if call, ok := inner.(*ast.CallExpr); ok {
								if s, ok := call.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Parallel" && origin(object(s.X)) == childT {
									parallel = true
								}
							}
							return true
						})
						written := map[types.Object]bool{}
						ast.Inspect(callback.Body, func(n ast.Node) bool {
							var targets []ast.Expr
							switch n := n.(type) {
							case *ast.AssignStmt:
								targets = n.Lhs
							case *ast.IncDecStmt:
								targets = []ast.Expr{n.X}
							case *ast.CallExpr:
								for _, arg := range n.Args {
									if address, ok := ast.Unparen(arg).(*ast.UnaryExpr); ok && address.Op == token.AND {
										targets = append(targets, address.X)
									}
								}
							case *ast.RangeStmt:
								if n.Tok == token.ASSIGN {
									targets = []ast.Expr{n.Key, n.Value}
								}
							}
							for _, target := range targets {
								if target != nil {
									written[origin(storageObject(info, target))] = true
								}
							}
							return true
						})
						walk(callback.Body, childT)
						ast.Inspect(callback.Body, func(inner ast.Node) bool {
							if _, nested := inner.(*ast.FuncLit); nested {
								return false
							}
							id, ok := inner.(*ast.Ident)
							if !ok {
								return true
							}
							obj := origin(info.Uses[id])
							if bound := fixtures[obj]; bound != nil && bound != childT {
								fn.WrongTFixtures = append(fn.WrongTFixtures, Reference{obj, p.Position(id.Pos())})
							}
							resource := false
							for candidate := range resources {
								if origin(candidate) == obj {
									resource = true
									break
								}
							}
							if obj != nil && (resource || written[obj]) && obj.Pos() < callback.Pos() && obj.Parent() != p.Types.Scope() {
								var mark func([]SubtestFacts)
								mark = func(subs []SubtestFacts) {
									for i := range subs {
										if subs[i].Body == callback.Body && subs[i].ParallelHazard == "" {
											subs[i].ParallelHazard = "it captures parent resource " + obj.Name()
										}
										mark(subs[i].Subtests)
									}
								}
								mark(fn.Subtests)
								if parallel {
									fn.ParallelResources = append(fn.ParallelResources, Reference{obj, p.Position(id.Pos())})
								}
							}
							return true
						})
						return false
					}
					obj := origin(object(sel.X))
					if shared[obj] && databaseWrite(sel.Sel.Name) {
						fn.SharedDBWrites = append(fn.SharedDBWrites, Reference{obj, p.Position(n.Pos())})
					}
				}
				return true
			})
		}
		walk(fn.Declaration.Body, nil)
	}
}

func bindSafetyValue(lhs, rhs ast.Expr, object func(ast.Expr) types.Object, origin func(types.Object) types.Object, testOrigin func(ast.Expr) types.Object, aliases, fixtures map[types.Object]types.Object) {
	obj := object(lhs)
	if obj == nil {
		return
	}
	delete(aliases, obj)
	delete(fixtures, obj)
	if source := object(rhs); source != nil {
		aliases[obj] = origin(source)
		return
	}
	call, ok := ast.Unparen(rhs).(*ast.CallExpr)
	if !ok {
		return
	}
	for _, arg := range call.Args {
		if t := testOrigin(arg); t != nil {
			fixtures[obj] = t
			return
		}
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Assert" || sel.Sel.Name == "Require") {
		if method, ok := object(sel).(*types.Func); ok && method.Pkg() != nil && method.Pkg().Path() == SuitePath {
			fixtures[obj] = origin(object(sel.X))
		}
	}
}

func databaseType(t types.Type) bool {
	n := NamedOf(t)
	if n == nil || n.Obj().Pkg() == nil {
		return false
	}
	path, name := n.Obj().Pkg().Path(), n.Obj().Name()
	if path == "database/sql" && name == "DB" {
		return true
	}
	if name != "Pool" {
		return false
	}
	switch path {
	case "github.com/jackc/pgx/v5/pgxpool", "github.com/jackc/pgx/v4/pgxpool", "github.com/jackc/pgx/pgxpool":
		return true
	default:
		return false
	}
}

func databaseWrite(name string) bool {
	name = strings.ToLower(name)
	for _, prefix := range []string{"exec", "insert", "update", "delete", "create", "upsert", "replace", "truncate", "copyfrom", "sendbatch"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// callbackBody resolves declarations and function values with a single assignment.
// Multiple writes, including writes in another branch, make a value ambiguous.
func callbackBody(p *load.Package, expr ast.Expr, seen map[types.Object]bool) *ast.BlockStmt {
	expr = ast.Unparen(expr)
	if literal, ok := expr.(*ast.FuncLit); ok {
		return literal.Body
	}
	var obj types.Object
	switch e := expr.(type) {
	case *ast.Ident:
		obj = p.TypesInfo.ObjectOf(e)
	case *ast.SelectorExpr:
		obj = p.TypesInfo.ObjectOf(e.Sel)
	}
	if obj == nil || seen[obj] {
		return nil
	}
	seen[obj] = true
	if fn, ok := obj.(*types.Func); ok {
		for _, file := range p.Syntax {
			for _, decl := range file.Decls {
				if d, ok := decl.(*ast.FuncDecl); ok && p.TypesInfo.Defs[d.Name] == fn {
					return d.Body
				}
			}
		}
		return nil
	}
	// Field objects are shared by all instances of a struct. Resolve only
	// assignments on this receiver, never another instance of the same type.
	var receiver types.Object
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		id, ok := ast.Unparen(sel.X).(*ast.Ident)
		if !ok {
			return nil
		}
		receiver = p.TypesInfo.ObjectOf(id)
		if receiver == nil {
			return nil
		}
	}
	count := 0
	receiverWrites := 0
	var value ast.Expr
	var composite ast.Expr
	for _, file := range p.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					var target types.Object
					switch e := ast.Unparen(lhs).(type) {
					case *ast.Ident:
						target = p.TypesInfo.ObjectOf(e)
					case *ast.SelectorExpr:
						target = p.TypesInfo.ObjectOf(e.Sel)
					}
					if receiver != nil && target == receiver {
						receiverWrites++
						if i < len(n.Rhs) {
							composite = n.Rhs[i]
						}
					}
					if receiver != nil && target == obj {
						sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
						if !ok {
							continue
						}
						id, ok := ast.Unparen(sel.X).(*ast.Ident)
						if !ok || p.TypesInfo.ObjectOf(id) != receiver {
							continue
						}
					}
					if target == obj {
						count++
						if i < len(n.Rhs) {
							value = n.Rhs[i]
						}
					}
				}
			case *ast.ValueSpec:
				for i, name := range n.Names {
					if receiver != nil && p.TypesInfo.Defs[name] == receiver && i < len(n.Values) {
						receiverWrites++
						composite = n.Values[i]
					}
					if p.TypesInfo.Defs[name] == obj && i < len(n.Values) {
						count++
						value = n.Values[i]
					}
				}
			}
			return true
		})
	}
	if receiver != nil {
		if receiverWrites != 1 {
			return nil
		}
		if composite != nil {
			literal := ast.Unparen(composite)
			if address, ok := literal.(*ast.UnaryExpr); ok && address.Op == token.AND {
				literal = ast.Unparen(address.X)
			}
			if literal, ok := literal.(*ast.CompositeLit); ok {
				for _, element := range literal.Elts {
					if kv, ok := element.(*ast.KeyValueExpr); ok {
						if id, ok := kv.Key.(*ast.Ident); ok && p.TypesInfo.ObjectOf(id) == obj {
							count++
							value = kv.Value
						}
					}
				}
			}
		}
	}
	if count == 1 && value != nil {
		return callbackBody(p, value, seen)
	}
	return nil
}

// storageObject identifies the storage behind a field, element or address.
func storageObject(info *types.Info, e ast.Expr) types.Object {
	for e != nil {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return info.ObjectOf(x)
		case *ast.SelectorExpr:
			if info.Selections[x] == nil {
				return info.ObjectOf(x.Sel)
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return nil
			}
			e = x.X
		default:
			return nil
		}
	}
	return nil
}

// PointerParameter identifies pointer storage supplied by a caller.
func PointerParameter(fn *types.Func, obj types.Object) (int, bool) {
	sig := fn.Type().(*types.Signature)
	if sig.Recv() == obj {
		_, ok := obj.Type().Underlying().(*types.Pointer)
		return -1, ok
	}
	for i := 0; i < sig.Params().Len(); i++ {
		if sig.Params().At(i) == obj {
			_, ok := obj.Type().Underlying().(*types.Pointer)
			return i, ok
		}
	}
	return 0, false
}
