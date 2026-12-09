// Package stdlib rewrites testify assertions in migrated test files into plain
// standard library checks: if got != want { t.Errorf(...) }, with t.Fatalf
// for require. It runs after the rewrite stage on the rewritten sources, with
// full type information, and translates only assertions with an exact
// equivalent; every other assertion stays as it is and is reported.
package stdlib

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/dave/dst/dstutil"
	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"

	"github.com/mchau/unsuite/internal/model"
)

const (
	assertPath  = "github.com/stretchr/testify/assert"
	requirePath = "github.com/stretchr/testify/require"
	suitePath   = "github.com/stretchr/testify/suite"
)

// Finding is an assertion left in testify form, with the reason.
type Finding struct {
	Position  model.Position `json:"position"`
	Assertion string         `json:"assertion"`
	Reason    string         `json:"reason"`
}

// Apply rewrites the assertions in the changed _test.go files. files holds
// every source of the affected packages, keyed by slash path relative to dir,
// with nil for a deleted file; changed names the files to rewrite. Apply
// returns a new map and never mutates files.
func Apply(ctx context.Context, dir string, files map[string][]byte, changed []string) (map[string][]byte, []Finding, error) {
	out := make(map[string][]byte, len(files))
	for name, data := range files {
		out[name] = data
	}
	targets := map[string]bool{}
	dirs := map[string]bool{}
	for _, name := range changed {
		if strings.HasSuffix(name, "_test.go") && files[name] != nil {
			targets[name] = true
			dirs[path.Dir(name)] = true
		}
	}
	if len(targets) == 0 {
		return out, []Finding{}, nil
	}
	overlay := map[string][]byte{}
	for name, data := range files {
		abs := filepath.Join(dir, filepath.FromSlash(name))
		if data == nil {
			// go/packages cannot delete a file; a bare package clause stands in.
			clause, err := parser.ParseFile(token.NewFileSet(), abs, nil, parser.PackageClauseOnly)
			if err != nil {
				return nil, nil, fmt.Errorf("stdlib: %w", err)
			}
			data = []byte("package " + clause.Name.Name + "\n")
		}
		overlay[abs] = data
	}
	var patterns []string
	for d := range dirs {
		patterns = append(patterns, "./"+d)
	}
	sort.Strings(patterns)
	loaded, err := packages.Load(&packages.Config{
		Context: ctx, Dir: dir, Tests: true, Overlay: overlay,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo,
	}, patterns...)
	if err != nil {
		return nil, nil, fmt.Errorf("stdlib: load packages: %w", err)
	}
	roots := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		roots = append(roots, real)
	}
	relative := func(abs string) string {
		for _, root := range roots {
			if r, err := filepath.Rel(root, abs); err == nil && !strings.HasPrefix(r, "..") {
				return filepath.ToSlash(r)
			}
		}
		return ""
	}
	findings := []Finding{}
	done := map[string]bool{}
	for _, p := range loaded {
		var mine []*file
		for i, af := range p.Syntax {
			if i >= len(p.CompiledGoFiles) {
				break
			}
			name := relative(p.CompiledGoFiles[i])
			if !targets[name] || done[name] {
				continue
			}
			done[name] = true
			mine = append(mine, &file{name: name, ast: af, src: files[name]})
		}
		if len(mine) == 0 {
			continue
		}
		if broken := loadErrors(p); broken != "" {
			for _, f := range mine {
				findings = append(findings, Finding{Position: model.Position{File: f.name, Line: 1, Column: 1}, Reason: "the package does not type-check after migration, so its assertions stay testify: " + broken})
			}
			continue
		}
		found, err := rewritePackage(p, mine)
		if err != nil {
			return nil, nil, fmt.Errorf("stdlib: %w", err)
		}
		findings = append(findings, found...)
		for _, f := range mine {
			out[f.name] = f.result
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		a, b := findings[i].Position, findings[j].Position
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return out, findings, nil
}

func loadErrors(p *packages.Package) string {
	for _, err := range p.Errors {
		// gc output for export data, as in internal/load.
		if err.Kind == packages.ListError && strings.HasPrefix(err.Msg, "# ") {
			continue
		}
		return err.Error()
	}
	return ""
}

type file struct {
	name   string
	ast    *ast.File
	src    []byte
	dec    *decorator.Decorator
	tree   *dst.File
	edits  map[*ast.ExprStmt]string
	ifs    map[*ast.IfStmt]ifEdit
	drop   map[*ast.AssignStmt]bool // a := assert.New(t) nothing uses any more
	add    map[string]string        // standard library imports the edits need, by path, with their names
	unwrap map[*ast.AssignStmt]bool // f := newFixture(t) whose f nothing uses any more
	result []byte
}

// ifEdit replaces an if statement whose condition is an assertion:
// if assert.NoError(t, err) { body } runs body when the check passes, and
// if !assert.NoError(t, err) { body } when it fails.
type ifEdit struct {
	check   check
	negated bool
}

// local is a variable holding assert.New(t) or require.New(t).
type local struct {
	t    *ast.Ident
	stmt *ast.AssignStmt
	file *file
}

type rewriter struct {
	p    *packages.Package
	info *types.Info
	// rewritten holds the callee side of every rewritten call (f.Equal,
	// f.Require().NoError, is.Equal): the receiver identifiers and selectors
	// that disappear with it. Arguments stay in the new code and are not here.
	rewritten map[ast.Node]bool
	findings  []Finding
	locals    map[types.Object]*local
	// fixtureVars are fixtures declared as f := newFixture(t) whose
	// assertions now report to that t directly.
	fixtureVars map[types.Object]*local
}

func rewritePackage(p *packages.Package, files []*file) ([]Finding, error) {
	r := &rewriter{p: p, info: p.TypesInfo, locals: map[types.Object]*local{}, fixtureVars: map[types.Object]*local{}, rewritten: map[ast.Node]bool{}}
	for _, f := range files {
		f.dec = decorator.NewDecorator(p.Fset)
		tree, err := f.dec.DecorateFile(f.ast)
		if err != nil {
			return nil, err
		}
		f.tree, f.edits, f.add = tree, map[*ast.ExprStmt]string{}, map[string]string{}
		f.ifs, f.drop, f.unwrap = map[*ast.IfStmt]ifEdit{}, map[*ast.AssignStmt]bool{}, map[*ast.AssignStmt]bool{}
		r.findLocals(f)
	}
	for _, f := range files {
		r.collect(f)
	}
	// A local whose every use was rewritten loses its declaration, and a
	// fixture variable only assertions used keeps just its constructor call,
	// which still runs the setup.
	used := map[types.Object]bool{}
	for id, obj := range r.info.Uses {
		if !r.rewritten[id] {
			used[obj] = true
		}
	}
	for obj, l := range r.locals {
		if !used[obj] {
			l.file.drop[l.stmt] = true
		}
	}
	for obj, l := range r.fixtureVars {
		if !used[obj] {
			l.file.unwrap[l.stmt] = true
		}
	}
	cleanup := r.fixtures(files)
	for _, f := range files {
		if err := r.apply(f, cleanup); err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return r.findings, nil
}

// findLocals records variables declared as v := assert.New(t).
func (r *rewriter) findLocals(f *file) {
	ast.Inspect(f.ast, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			return true
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		lhs, isIdent := as.Lhs[0].(*ast.Ident)
		if !ok || !isIdent || len(call.Args) != 1 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		t, isT := call.Args[0].(*ast.Ident)
		if !ok || !isT || sel.Sel.Name != "New" {
			return true
		}
		if fn, ok := r.info.Uses[sel.Sel].(*types.Func); ok && fn.Pkg() != nil && (fn.Pkg().Path() == assertPath || fn.Pkg().Path() == requirePath) {
			if obj := r.info.Defs[lhs]; obj != nil {
				r.locals[obj] = &local{t: t, stmt: as, file: f}
			}
		}
		return true
	})
}

// collect decides the replacement of every assertion statement in f.
func (r *rewriter) collect(f *file) {
	conditions := map[*ast.CallExpr]*ast.IfStmt{}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		if is, ok := n.(*ast.IfStmt); ok {
			cond := is.Cond
			if u, ok := cond.(*ast.UnaryExpr); ok && u.Op == token.NOT {
				cond = u.X
			}
			if call, ok := cond.(*ast.CallExpr); ok {
				conditions[call] = is
			}
		}
		return true
	})
	statements := map[*ast.CallExpr]*ast.ExprStmt{}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		var list []ast.Stmt
		switch n := n.(type) {
		case *ast.BlockStmt:
			list = n.List
		case *ast.CaseClause:
			list = n.Body
		case *ast.CommClause:
			list = n.Body
		}
		for _, s := range list {
			if es, ok := s.(*ast.ExprStmt); ok {
				if call, ok := es.X.(*ast.CallExpr); ok {
					statements[call] = es
				}
			}
		}
		return true
	})
	// Inner calls go first, so an assertion nested in another's arguments is
	// rewritten into the text the outer rewrite copies.
	var calls []*ast.CallExpr
	ast.Inspect(f.ast, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			calls = append(calls, call)
		}
		return true
	})
	for i := len(calls) - 1; i >= 0; i-- {
		call := calls[i]
		a := r.classify(f, call)
		if a == nil {
			continue
		}
		reason := a.reason
		is := conditions[call]
		if reason == "" && statements[call] == nil && is == nil {
			reason = "its result is used other than as an if condition, so it has no if-statement form"
		}
		var c check
		if reason == "" {
			c, reason = r.translate(f, a)
		}
		for inner := range f.ifs {
			// The rewrite copies arguments as source text, which can carry
			// rewritten statements but not a rewritten if statement.
			if reason == "" && call.Pos() < inner.Pos() && inner.End() <= call.End() {
				reason = "its arguments hold an assertion used as an if condition; rewrite one of them by hand"
			}
		}
		if reason == "" && (a.require || a.name == "FailNow") && inGoroutine(f.ast, call) {
			reason = "it runs in a goroutine, where t.Fatalf is a go vet error (FailNow must run on the test goroutine)"
		}
		if reason == "" && is != nil {
			switch {
			case c.cond == "":
				reason = "it has no condition to use in the if statement"
			case c.init != "" && is.Init != nil:
				reason = "the if statement already has an init statement, and the check needs its own"
			}
		}
		if reason != "" {
			r.findings = append(r.findings, Finding{Position: r.position(f, call.Pos()), Assertion: a.qualified(), Reason: reason})
			continue
		}
		if is != nil {
			_, negated := is.Cond.(*ast.UnaryExpr)
			f.ifs[is] = ifEdit{check: c, negated: negated}
			r.markCallee(call, a)
			continue
		}
		es := statements[call]
		f.edits[es] = c.statement()
		r.markCallee(call, a)
	}
}

// inGoroutine reports a call inside a func literal started with go.
func inGoroutine(file *ast.File, call *ast.CallExpr) bool {
	path, _ := astutil.PathEnclosingInterval(file, call.Pos(), call.End())
	for i, n := range path {
		lit, ok := n.(*ast.FuncLit)
		if !ok {
			continue
		}
		if i+2 < len(path) {
			if c, ok := path[i+1].(*ast.CallExpr); ok && c.Fun == lit {
				if _, ok := path[i+2].(*ast.GoStmt); ok {
					return true
				}
			}
		}
	}
	return false
}

func (r *rewriter) position(f *file, pos token.Pos) model.Position {
	p := r.p.Fset.Position(pos)
	return model.Position{File: f.name, Line: p.Line, Column: p.Column}
}

func (r *rewriter) markCallee(call *ast.CallExpr, a *assertion) {
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		// A check that reports through f.t still uses f.
		if id, ok := e.(*ast.Ident); ok && a.t == id.Name+".t" {
			return
		}
		r.rewritten[e] = true
		switch e := e.(type) {
		case *ast.SelectorExpr:
			r.rewritten[e.Sel] = true
			walk(e.X)
		case *ast.CallExpr: // f.Require()
			if len(e.Args) == 0 {
				walk(e.Fun)
			}
		}
	}
	walk(call.Fun)
}

// assertion is one testify assertion call.
type assertion struct {
	name      string // without the f suffix of formatted variants
	require   bool
	formatted bool
	t         string // the testing.T expression
	required  []ast.Expr
	messages  []ast.Expr
	call      *ast.CallExpr
	reason    string
}

func (a *assertion) qualified() string {
	pkg := "assert"
	if a.require {
		pkg = "require"
	}
	name := a.name
	if a.formatted {
		name += "f"
	}
	return pkg + "." + name
}

// classify returns the assertion call is, or nil when call is not one.
func (r *rewriter) classify(f *file, call *ast.CallExpr) *assertion {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	fn, ok := r.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || (fn.Pkg().Path() != assertPath && fn.Pkg().Path() != requirePath) {
		return nil
	}
	sig := fn.Type().(*types.Signature)
	// Assertions return a bool (assert) or nothing (require); New does not.
	if res := sig.Results(); res.Len() > 1 || (res.Len() == 1 && !types.Identical(res.At(0).Type(), types.Typ[types.Bool])) {
		return nil
	}
	a := &assertion{name: fn.Name(), require: fn.Pkg().Path() == requirePath, call: call}
	params, args := sig.Params().Len(), call.Args
	if sig.Recv() == nil {
		if params == 0 || !isTestingT(sig.Params().At(0).Type()) {
			return nil // assert.New, assert.ObjectsAreEqual and other helpers
		}
		if len(args) == 0 {
			return nil
		}
		a.t = text(f, args[0])
		params, args = params-1, args[1:]
		if t := r.info.TypeOf(call.Args[0]); t == nil || !hasMethods(t, "Errorf", "Fatalf", "Error", "Fatal") {
			a.reason = "its t is not a *testing.T or testing.TB, so it has no Errorf and Fatalf"
		}
	} else {
		base := sel.X
		if inner, ok := base.(*ast.CallExpr); ok {
			if s, ok := inner.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Require" && len(inner.Args) == 0 {
				base = s.X
			}
		} else if field, ok := base.(*ast.SelectorExpr); ok && field.Sel.Name == "Assertions" && isNamedPointer(r.info.TypeOf(field), fn.Pkg().Path(), "Assertions") {
			base = field.X // f.Assertions.Equal
		} else if s := r.info.Selections[sel]; s == nil || len(s.Index()) < 2 {
			base = nil
		}
		var l *local
		if id, ok := sel.X.(*ast.Ident); ok && base == nil {
			l = r.locals[r.info.Uses[id]]
		}
		switch {
		case l != nil:
			// The local reports to the t it was built from, when that t is
			// still the one in scope here.
			pos := call.Pos()
			if _, obj := r.p.Types.Scope().Innermost(pos).LookupParent(l.t.Name, pos); obj != nil && obj == r.info.Uses[l.t] {
				a.t = l.t.Name
			} else {
				a.reason = "the " + l.t.Name + " its assertions were built from is not in scope here"
			}
		case base != nil && embedsSuite(r.info.TypeOf(base)):
			return nil // a suite left unchanged keeps its testify calls
		case base == nil || !hasTField(r.info.TypeOf(base), r.p.Types):
			a.reason = "its receiver is not a generated fixture holding t, so the t to report to is unknown"
		default:
			a.t = r.fixtureT(f, base, call)
		}
	}
	if sig.Variadic() {
		params--
	}
	if strings.HasSuffix(a.name, "f") && sig.Variadic() && params > 0 && isString(sig.Params().At(sig.Params().Len()-2).Type()) {
		a.name, a.formatted = strings.TrimSuffix(a.name, "f"), true
		params--
	}
	if call.Ellipsis.IsValid() && a.reason == "" {
		a.reason = "it spreads its message arguments with ..., which has no format-string form"
	}
	if len(args) < params {
		return nil
	}
	a.required, a.messages = args[:params], args[params:]
	return a
}

// fixtureT is the testing.T a fixture assertion reports to. That is the
// fixture's t field, which equals the enclosing test's or subtest's t when the
// fixture was built from it or pointed at it with withT; the local t then
// reads better.
func (r *rewriter) fixtureT(f *file, base ast.Expr, call *ast.CallExpr) string {
	fallback := text(f, base) + ".t"
	id, ok := base.(*ast.Ident)
	if !ok {
		return fallback
	}
	path, _ := astutil.PathEnclosingInterval(f.ast, call.Pos(), call.End())
	for _, n := range path {
		var ft *ast.FuncType
		var body *ast.BlockStmt
		switch n := n.(type) {
		case *ast.FuncLit:
			ft, body = n.Type, n.Body
		case *ast.FuncDecl:
			ft, body = n.Type, n.Body
		default:
			continue
		}
		param := r.testingParam(ft)
		if param == nil || body == nil || len(body.List) == 0 {
			return fallback
		}
		target := r.info.Uses[id]
		if _, ok := n.(*ast.FuncLit); ok {
			// defer f.withT(t)()
			if d, ok := body.List[0].(*ast.DeferStmt); ok {
				if inner, ok := d.Call.Fun.(*ast.CallExpr); ok && len(inner.Args) == 1 {
					if s, ok := inner.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "withT" && r.refers(s.X, target) && r.refers(inner.Args[0], r.info.Defs[param]) {
						return param.Name
					}
				}
			}
			return fallback
		}
		// f := newFixture(t)
		for _, s := range body.List {
			as, ok := s.(*ast.AssignStmt)
			if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				continue
			}
			lhs, ok := as.Lhs[0].(*ast.Ident)
			c, isCall := as.Rhs[0].(*ast.CallExpr)
			if ok && isCall && r.info.Defs[lhs] == target && len(c.Args) == 1 && r.refers(c.Args[0], r.info.Defs[param]) {
				r.fixtureVars[target] = &local{stmt: as, file: f}
				return param.Name
			}
		}
		return fallback
	}
	return fallback
}

func (r *rewriter) refers(e ast.Expr, obj types.Object) bool {
	id, ok := e.(*ast.Ident)
	return ok && obj != nil && r.info.Uses[id] == obj
}

func (r *rewriter) testingParam(ft *ast.FuncType) *ast.Ident {
	if ft.Params == nil {
		return nil
	}
	for _, field := range ft.Params.List {
		for _, name := range field.Names {
			if obj := r.info.Defs[name]; obj != nil && isNamedPointer(obj.Type(), "testing", "T") {
				return name
			}
		}
	}
	return nil
}

// fixtureCleanup lists the generated fixture code that loses its last use.
type fixtureCleanup struct {
	fields   map[*ast.Field]bool        // embedded *assert.Assertions
	elements map[*ast.KeyValueExpr]bool // Assertions: assert.New(t)
	withT    map[*ast.FuncDecl]bool
	drop     map[*ast.FuncDecl]bool // Require methods nothing calls
}

// fixtures finds generated fixtures whose embedded assertions or Require
// method nothing uses once the assertions are rewritten.
func (r *rewriter) fixtures(files []*file) fixtureCleanup {
	c := fixtureCleanup{fields: map[*ast.Field]bool{}, elements: map[*ast.KeyValueExpr]bool{}, withT: map[*ast.FuncDecl]bool{}, drop: map[*ast.FuncDecl]bool{}}
	type fixture struct {
		field  *ast.Field
		index  int
		withT  *ast.FuncDecl
		req    *ast.FuncDecl
		lits   []*ast.KeyValueExpr
		usedAs bool
	}
	found := map[*types.TypeName]*fixture{}
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			spec, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := spec.Type.(*ast.StructType)
			obj, _ := r.info.Defs[spec.Name].(*types.TypeName)
			if !ok || obj == nil || !hasTField(obj.Type(), r.p.Types) {
				return true
			}
			index := 0
			for _, field := range st.Fields.List {
				if len(field.Names) == 0 && isNamedPointer(r.info.TypeOf(field.Type), assertPath, "Assertions") {
					found[obj] = &fixture{field: field, index: index}
				}
				index += max(len(field.Names), 1)
			}
			return true
		})
	}
	if len(found) == 0 {
		return c
	}
	owner := func(t types.Type) *fixture {
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			return found[n.Obj()]
		}
		return nil
	}
	for _, f := range files {
		for _, d := range f.ast.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || len(fd.Recv.List) != 1 {
				continue
			}
			if fx := owner(r.info.TypeOf(fd.Recv.List[0].Type)); fx != nil {
				switch fd.Name.Name {
				case "withT":
					fx.withT = fd
				case "Require":
					fx.req = fd
				}
			}
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if fx := owner(r.info.TypeOf(lit)); fx != nil {
				for _, e := range lit.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Assertions" {
							fx.lits = append(fx.lits, kv)
						}
					}
				}
			}
			return true
		})
	}
	within := func(fd *ast.FuncDecl, pos token.Pos) bool {
		return fd != nil && fd.Pos() <= pos && pos < fd.End()
	}
	for sel, s := range r.info.Selections {
		if r.rewritten[sel] {
			continue
		}
		// Follow the embedding path, so f.Equal on a derived fixture counts
		// as a use of its base fixture's assertions.
		t := s.Recv()
		for _, index := range s.Index() {
			fx := owner(t)
			if fx != nil && index == fx.index && !within(fx.withT, sel.Pos()) {
				fx.usedAs = true
			}
			st := structOf(t)
			if st == nil || index >= st.NumFields() {
				break
			}
			t = st.Field(index).Type()
		}
	}
	// Uses of the Require method outside rewritten statements.
	required := map[*fixture]bool{}
	for id, obj := range r.info.Uses {
		fn, ok := obj.(*types.Func)
		if !ok || fn.Name() != "Require" || r.rewritten[id] {
			continue
		}
		if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
			if fx := owner(sig.Recv().Type()); fx != nil {
				required[fx] = true
			}
		}
	}
	for _, fx := range found {
		if fx.req != nil && !required[fx] {
			c.drop[fx.req] = true
		}
		if fx.usedAs {
			continue
		}
		c.fields[fx.field] = true
		for _, kv := range fx.lits {
			c.elements[kv] = true
		}
		if fx.withT != nil {
			c.withT[fx.withT] = true
		}
	}
	return c
}

func (r *rewriter) apply(f *file, c fixtureCleanup) error {
	var failure error
	dstutil.Apply(f.tree, func(cur *dstutil.Cursor) bool {
		switch n := cur.Node().(type) {
		case *dst.ExprStmt:
			es, _ := f.dec.Ast.Nodes[n].(*ast.ExprStmt)
			if text, ok := f.edits[es]; ok {
				stmt, err := parseStmt(text)
				if err != nil {
					failure = fmt.Errorf("generated %q does not parse: %w", text, err)
					return false
				}
				// A trailing comment would land after the closing brace, so it
				// moves above the statement.
				decs := *n.Decorations()
				decs.Start = append(append(dst.Decorations{}, decs.Start...), decs.End...)
				decs.End = nil
				*stmt.Decorations() = decs
				cur.Replace(stmt)
			}
		case *dst.IfStmt:
			is, _ := f.dec.Ast.Nodes[n].(*ast.IfStmt)
			e, ok := f.ifs[is]
			if !ok {
				return true
			}
			parsed, err := parseStmt(e.check.statement())
			if err != nil {
				failure = fmt.Errorf("generated %q does not parse: %w", e.check.statement(), err)
				return false
			}
			tmpl := parsed.(*dst.IfStmt)
			report := tmpl.Body.List[0]
			if tmpl.Init != nil {
				n.Init = tmpl.Init
			}
			n.Cond = tmpl.Cond
			if e.negated {
				n.Body.List = append([]dst.Stmt{report}, n.Body.List...)
				return true
			}
			// The body ran when the assertion passed; the else branch, if any,
			// when it failed.
			failed := []dst.Stmt{report}
			switch el := n.Else.(type) {
			case *dst.BlockStmt:
				failed = append(failed, el.List...)
			case *dst.IfStmt:
				failed = append(failed, el)
			}
			n.Body, n.Else = &dst.BlockStmt{List: failed}, n.Body
		case *dst.AssignStmt:
			as, _ := f.dec.Ast.Nodes[n].(*ast.AssignStmt)
			if f.drop[as] {
				cur.Delete()
				return false
			}
			if f.unwrap[as] {
				stmt := &dst.ExprStmt{X: n.Rhs[0]}
				stmt.Decs.NodeDecs = n.Decs.NodeDecs
				cur.Replace(stmt)
				return false
			}
		case *dst.Field:
			if af, ok := f.dec.Ast.Nodes[n].(*ast.Field); ok && c.fields[af] {
				cur.Delete()
			}
		case *dst.KeyValueExpr:
			if kv, ok := f.dec.Ast.Nodes[n].(*ast.KeyValueExpr); ok && c.elements[kv] {
				cur.Delete()
			}
		case *dst.FuncDecl:
			fd, _ := f.dec.Ast.Nodes[n].(*ast.FuncDecl)
			if c.drop[fd] {
				cur.Delete()
				return false
			}
			if c.withT[fd] && len(fd.Recv.List[0].Names) == 1 {
				param := r.testingParam(fd.Type)
				if param == nil {
					return true
				}
				recv := fd.Recv.List[0].Names[0].Name
				body, err := parseBody("parent := " + recv + ".t\n" + recv + ".t = " + param.Name + "\nreturn func() { " + recv + ".t = parent }")
				if err != nil {
					failure = err
					return false
				}
				n.Body = body
				return false
			}
		}
		return true
	}, nil)
	if failure != nil {
		return failure
	}
	var printed bytes.Buffer
	if err := decorator.Fprint(&printed, f.tree); err != nil {
		return err
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, f.name, printed.Bytes(), parser.ParseComments)
	if err != nil {
		return err
	}
	for importPath, name := range f.add {
		if name == importPath[strings.LastIndex(importPath, "/")+1:] {
			name = ""
		}
		astutil.AddNamedImport(fset, parsed, name, importPath)
	}
	for _, im := range append([]*ast.ImportSpec{}, parsed.Imports...) {
		p, _ := strconv.Unquote(im.Path.Value)
		if (p == assertPath || p == requirePath) && !astutil.UsesImport(parsed, p) {
			name := ""
			if im.Name != nil {
				name = im.Name.Name
			}
			astutil.DeleteNamedImport(fset, parsed, name, p)
		}
	}
	var out bytes.Buffer
	if err := format.Node(&out, fset, parsed); err != nil {
		return err
	}
	f.result = out.Bytes()
	return nil
}

func parseStmt(text string) (dst.Stmt, error) {
	body, err := parseBody(text)
	if err != nil {
		return nil, err
	}
	if len(body.List) != 1 {
		return nil, fmt.Errorf("want one statement, got %d", len(body.List))
	}
	return body.List[0], nil
}

func parseBody(text string) (*dst.BlockStmt, error) {
	f, err := decorator.Parse("package p\n\nfunc _() {\n" + text + "\n}\n")
	if err != nil {
		return nil, err
	}
	body := f.Decls[0].(*dst.FuncDecl).Body
	return body, nil
}

// text is n's source with the rewritten statements inside it already
// substituted. Positions come from the package's file set, whose file for n
// has the same offsets as f.src.
func text(f *file, n ast.Node) string {
	var inner []*ast.ExprStmt
	for es := range f.edits {
		if n.Pos() <= es.Pos() && es.End() <= n.End() && ast.Node(es) != n {
			inner = append(inner, es)
		}
	}
	sort.Slice(inner, func(i, j int) bool { return inner[i].Pos() < inner[j].Pos() })
	var out strings.Builder
	at := n.Pos()
	for _, es := range inner {
		if es.Pos() < at {
			continue // inside an edit already substituted
		}
		out.Write(f.src[offset(f, at):offset(f, es.Pos())])
		out.WriteString(f.edits[es])
		at = es.End()
	}
	out.Write(f.src[offset(f, at):offset(f, n.End())])
	return out.String()
}

func offset(f *file, pos token.Pos) int {
	return int(pos) - int(f.ast.FileStart)
}

func isTestingT(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Name() == "TestingT"
}

func isNamedPointer(t types.Type, pkg, name string) bool {
	p, ok := t.(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := p.Elem().(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == pkg && n.Obj().Name() == name
}

func hasMethods(t types.Type, names ...string) bool {
	for _, name := range names {
		if obj, _, _ := types.LookupFieldOrMethod(t, true, nil, name); obj == nil {
			return false
		}
	}
	return true
}

func structOf(t types.Type) *types.Struct {
	if t == nil {
		return nil
	}
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	s, _ := t.Underlying().(*types.Struct)
	return s
}

// hasTField reports a generated fixture: a struct with a t *testing.T field,
// its own or promoted from an embedded base fixture.
func hasTField(t types.Type, pkg *types.Package) bool {
	if structOf(t) == nil {
		return false
	}
	obj, _, _ := types.LookupFieldOrMethod(t, true, pkg, "t")
	f, ok := obj.(*types.Var)
	return ok && f.IsField() && isNamedPointer(f.Type(), "testing", "T")
}

func embedsSuite(t types.Type) bool {
	s := structOf(t)
	if s == nil {
		return false
	}
	for i := range s.NumFields() {
		if f := s.Field(i); f.Embedded() {
			if n, ok := f.Type().(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == suitePath {
				return true
			}
		}
	}
	return false
}

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}
