package model

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/Go-Unsuite/unsuite/internal/load"
)

// Position identifies a declaration or call. File is relative to the working
// directory supplied to Discover; Line and Column are one-based.
type Position struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// String returns the source location used by analysis diagnostics.
func (p Position) String() string {
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
}

// MarshalJSON encodes all source locations consistently as file:line:column.
func (p Position) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

// Report describes discovered suites and ordinary tests.
// All slices are sorted deterministically, including field and method references.
type Report struct {
	Schema   int       `json:"schema"`
	Findings []Finding `json:"findings"`
	// Packages exposes typed source facts without changing discovery membership.
	Packages []PackageFacts `json:"-"`
	Dir      string         `json:"-"`
	Suites   []Suite        `json:"suites"`
	Tests    []Test         `json:"tests"`
}

// Finding is a diagnostic in schema 1 of the analyze report. Changes to its
// serialized shape require a schema version bump.
type Finding struct {
	Package      string   `json:"-"`
	RuleID       string   `json:"rule_id"`
	Severity     string   `json:"severity"`
	Suite        string   `json:"suite"`
	Test         string   `json:"test"`
	Position     Position `json:"position"`
	Reason       string   `json:"reason"`
	SuggestedFix string   `json:"suggested_fix"`
	RuleURL      string   `json:"rule_url"`
}

// Suite describes a type directly embedding testify's suite.Suite, or a
// derived suite embedding one such base suite declared in its package.
type Suite struct {
	Name     string   `json:"name"`
	Package  string   `json:"package"`
	Position Position `json:"position"`
	// Base names the embedded base suite of a derived suite; empty for a
	// suite that embeds suite.Suite directly.
	Base        string   `json:"base,omitempty"`
	EntryPoints []Test   `json:"entry_points"`
	Fields      []Field  `json:"fields"`
	Hooks       []Method `json:"hooks"`
	Tests       []Method `json:"tests"`
	Helpers     []Method `json:"helpers"`
}

// Field describes a suite field and its Go type.
type Field struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Position Position `json:"position"`
}

// Method records unique names of suite fields read or written and suite methods
// called by this method. A field may appear in both Reads and Writes.
type Method struct {
	Name     string   `json:"name"`
	Position Position `json:"position"`
	Reads    []string `json:"reads"`
	Writes   []string `json:"writes"`
	Calls    []string `json:"calls"`
}

// Test describes a TestX(t *testing.T) declaration and its t.Run subtests.
// Suite entry points are excluded from Report.Tests and recorded on each suite
// they start; each entry point retains its own subtest values.
type Test struct {
	Name     string    `json:"name"`
	Package  string    `json:"package"`
	Position Position  `json:"position"`
	Subtests []Subtest `json:"subtests"`
}

// Subtest describes a t.Run call, including nested subtests.
type Subtest struct {
	Name     string    `json:"name"`
	Position Position  `json:"position"`
	Subtests []Subtest `json:"subtests"`
}

// Discover builds a report from loaded packages without changing source files.
// Paths are relative to dir even when dir is reached through a symlink.
// Declarations without bodies are skipped.
func Discover(packages []*load.Package, dir string) (*Report, error) {
	base, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("discover suites: %w", err)
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return nil, fmt.Errorf("discover suites: resolve directory: %w", err)
	}
	report := &Report{Dir: base, Schema: 1, Findings: []Finding{}, Suites: []Suite{}, Tests: []Test{}}
	seenTests := map[string]bool{}
	allSuites := map[string]*Suite{}
	type pendingTest struct {
		test    Test
		started map[string]bool
	}
	var pending []pendingTest
	// The test variant includes the ordinary package's declarations plus tests.
	// Prefer it so a suite declared outside a test file keeps its entry points.
	byPath := map[string]*load.Package{}
	for _, p := range packages {
		previous := byPath[p.PkgPath]
		if previous == nil || len(p.Syntax) > len(previous.Syntax) || (len(p.Syntax) == len(previous.Syntax) && p.ID < previous.ID) {
			byPath[p.PkgPath] = p
		}
	}
	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		p := byPath[path]
		positions := map[string]string{}
		for _, file := range p.Syntax {
			filename := p.Fset.Position(file.Pos()).Filename
			canonical, err := filepath.EvalSymlinks(filename)
			if err != nil {
				return nil, fmt.Errorf("discover suites: resolve %s: %w", filename, err)
			}
			relative, err := filepath.Rel(base, canonical)
			if err != nil {
				return nil, fmt.Errorf("discover suites: relative path: %w", err)
			}
			positions[filename] = filepath.ToSlash(relative)
		}
		pos := func(at token.Pos) Position {
			v := p.Fset.Position(at)
			return Position{File: positions[v.Filename], Line: v.Line, Column: v.Column}
		}
		report.Packages = append(report.Packages, describePackage(p, pos))
		suites := map[*types.Named]*Suite{}
		var functions []*ast.FuncDecl
		for _, file := range p.Syntax {
			for _, decl := range file.Decls {
				if f, ok := decl.(*ast.FuncDecl); ok {
					if f.Body != nil {
						functions = append(functions, f)
					}
					continue
				}
				g, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range g.Specs {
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
					base := ""
					if !DirectSuite(named) {
						// A derived suite embeds, by value, exactly one base suite
						// of its own package.
						bases := 0
						for i := 0; i < st.NumFields(); i++ {
							f := st.Field(i)
							if b, ok := f.Type().(*types.Named); ok && f.Embedded() && DirectSuite(b) {
								bases++
								if b.Obj().Pkg() == obj.Pkg() {
									base = b.Obj().Name()
								}
							}
						}
						if bases != 1 || base == "" {
							continue
						}
					}
					suite := &Suite{Name: t.Name.Name, Package: p.PkgPath, Position: pos(t.Pos()), Base: base}
					for i := 0; i < st.NumFields(); i++ {
						f := st.Field(i)
						suite.Fields = append(suite.Fields, Field{Name: f.Name(), Type: types.TypeString(f.Type(), func(p *types.Package) string { return p.Name() }), Position: pos(f.Pos())})
					}
					suites[named] = suite
					allSuites[suiteTypeKey(named)] = suite
				}
			}
		}
		for _, f := range functions {
			obj, ok := p.TypesInfo.Defs[f.Name].(*types.Func)
			if !ok {
				continue
			}
			sig := obj.Type().(*types.Signature)
			if sig.Recv() != nil {
				suite := suites[NamedOf(sig.Recv().Type())]
				if suite == nil {
					continue
				}
				m := describeMethod(p, f, sig.Recv(), pos)
				switch {
				case IsHook(f.Name.Name):
					suite.Hooks = append(suite.Hooks, m)
				default:
					if strings.HasPrefix(m.Name, "Test") {
						suite.Tests = append(suite.Tests, m)
					} else {
						suite.Helpers = append(suite.Helpers, m)
					}
				}
				continue
			}
			if !testName(f.Name.Name) || sig.Params().Len() != 1 || sig.Results().Len() != 0 || !testingPointer(sig.Params().At(0).Type()) {
				continue
			}
			test := Test{Name: f.Name.Name, Package: p.PkgPath, Position: pos(f.Pos()), Subtests: subtests(p, f.Body, pos)}
			started := map[string]bool{}
			ast.Inspect(f.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 2 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				fn, ok := p.TypesInfo.Uses[sel.Sel].(*types.Func)
				if ok && fn.Pkg() != nil && fn.Pkg().Path() == SuitePath && fn.Name() == "Run" {
					if named := NamedOf(p.TypesInfo.TypeOf(call.Args[1])); named != nil {
						started[suiteTypeKey(named)] = true
					}
				}
				return true
			})
			pending = append(pending, pendingTest{test: test, started: started})
		}
	}
	// Resolve entry points after discovering all packages, using type identity
	// that is stable across the ordinary and test package variants.
	for _, item := range pending {
		test := item.test
		key := fmt.Sprintf("%s:%s:%d", test.Package, test.Position.File, test.Position.Line)
		if seenTests[key] {
			continue
		}
		seenTests[key] = true
		started := false
		for name := range item.started {
			if suite := allSuites[name]; suite != nil {
				suite.EntryPoints = append(suite.EntryPoints, cloneTest(test))
				started = true
			}
		}
		if !started {
			report.Tests = append(report.Tests, test)
		}
	}
	for _, suite := range allSuites {
		sort.Slice(suite.Fields, func(i, j int) bool { return suite.Fields[i].Name < suite.Fields[j].Name })
		for _, methods := range [][]Method{suite.Hooks, suite.Tests, suite.Helpers} {
			sort.Slice(methods, func(i, j int) bool { return methods[i].Name < methods[j].Name })
		}
		sortTests(suite.EntryPoints)
		report.Suites = append(report.Suites, *suite)
	}
	sort.Slice(report.Suites, func(i, j int) bool {
		a, b := report.Suites[i], report.Suites[j]
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Position.Less(b.Position)
	})
	sortTests(report.Tests)
	return report, nil
}

// DirectSuite reports a struct type that embeds suite.Suite itself.
func DirectSuite(n *types.Named) bool {
	st, ok := n.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		if f := st.Field(i); f.Embedded() && IsNamed(f.Type(), SuitePath, "Suite") {
			return true
		}
	}
	return false
}

func suiteTypeKey(n *types.Named) string {
	return n.Obj().Pkg().Path() + "." + n.Obj().Name()
}

// NamedOf returns the named type t or *t, through aliases, or nil.
func NamedOf(t types.Type) *types.Named {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, _ := t.(*types.Named)
	return n
}

// IsNamed reports whether t or *t is the named type path.name.
func IsNamed(t types.Type, path, name string) bool {
	n := NamedOf(t)
	return n != nil && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}

func testingPointer(t types.Type) bool {
	p, ok := t.(*types.Pointer)
	return ok && IsNamed(p.Elem(), "testing", "T")
}

func testName(name string) bool {
	if !strings.HasPrefix(name, "Test") {
		return false
	}
	for _, r := range strings.TrimPrefix(name, "Test") {
		return !unicode.IsLower(r)
	}
	return true
}

// Less orders positions by file, line, then column.
func (p Position) Less(q Position) bool {
	if p.File != q.File {
		return p.File < q.File
	}
	if p.Line != q.Line {
		return p.Line < q.Line
	}
	return p.Column < q.Column
}

// Import paths of the testify packages the stages recognize.
const (
	AssertPath  = "github.com/stretchr/testify/assert"
	RequirePath = "github.com/stretchr/testify/require"
	SuitePath   = "github.com/stretchr/testify/suite"
	MockPath    = "github.com/stretchr/testify/mock"
)

// Hooks lists testify's lifecycle methods in fixture registration order:
// setup before teardown, so t.Cleanup runs teardowns in reverse.
var Hooks = []string{"SetupSuite", "SetupTest", "BeforeTest", "TearDownSuite", "TearDownTest", "AfterTest", "SetupSubTest", "TearDownSubTest"}

// IsHook reports a testify lifecycle method name.
func IsHook(name string) bool { return slices.Contains(Hooks, name) }

func sortTests(tests []Test) {
	sort.Slice(tests, func(i, j int) bool {
		a, b := tests[i], tests[j]
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Position.Less(b.Position)
	})
}

func cloneTest(t Test) Test {
	t.Subtests = cloneSubtests(t.Subtests)
	return t
}

func cloneSubtests(subs []Subtest) []Subtest {
	if subs == nil {
		return nil
	}
	result := make([]Subtest, len(subs))
	for i, s := range subs {
		result[i] = s
		result[i].Subtests = cloneSubtests(s.Subtests)
	}
	return result
}

func subtests(p *load.Package, body *ast.BlockStmt, pos func(token.Pos) Position) []Subtest {
	var result []Subtest
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Run" || !testingPointer(p.TypesInfo.TypeOf(sel.X)) {
			return true
		}
		sub := Subtest{Name: subtestName(p, call.Args[0]), Position: pos(call.Pos())}
		if callback, ok := call.Args[1].(*ast.FuncLit); ok {
			sub.Subtests = subtests(p, callback.Body, pos)
		}
		result = append(result, sub)
		return false
	})
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Position.Less(result[j].Position)
	})
	return result
}

func subtestName(p *load.Package, name ast.Expr) string {
	if value := p.TypesInfo.Types[name].Value; value != nil && value.Kind() == constant.String {
		return constant.StringVal(value)
	}
	return types.ExprString(name)
}

func describeMethod(p *load.Package, f *ast.FuncDecl, receiver *types.Var, pos func(token.Pos) Position) Method {
	reads, writes, calls := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// A selector on the assignment's left side writes its field; compound
	// assignments and increments also read the previous value.
	writeSelectors := map[*ast.SelectorExpr]bool{}
	readWrites := map[*ast.SelectorExpr]bool{}
	addresses := map[types.Object]ast.Expr{}
	var markWrite func(ast.Expr, bool)
	markWrite = func(e ast.Expr, read bool) {
		switch e := e.(type) {
		case *ast.ParenExpr:
			markWrite(e.X, read)
		case *ast.SelectorExpr:
			writeSelectors[e] = true
			readWrites[e] = readWrites[e] || read
		case *ast.IndexExpr:
			markWrite(e.X, true)
		case *ast.StarExpr:
			if id, ok := ast.Unparen(e.X).(*ast.Ident); ok {
				if target := addresses[p.TypesInfo.ObjectOf(id)]; target != nil {
					markWrite(target, read)
				}
			} else if address, ok := ast.Unparen(e.X).(*ast.UnaryExpr); ok && address.Op == token.AND {
				markWrite(address.X, read)
			} else {
				markWrite(e.X, true)
			}
		}
	}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && i < len(n.Rhs) {
					obj := p.TypesInfo.ObjectOf(id)
					delete(addresses, obj)
					if address, ok := ast.Unparen(n.Rhs[i]).(*ast.UnaryExpr); ok && address.Op == token.AND {
						addresses[obj] = address.X
					}
				}
			}
			for _, e := range n.Lhs {
				markWrite(e, n.Tok != token.ASSIGN && n.Tok != token.DEFINE)
			}
		case *ast.IncDecStmt:
			markWrite(n.X, true)
		case *ast.RangeStmt:
			if n.Key != nil {
				markWrite(n.Key, false)
			}
			if n.Value != nil {
				markWrite(n.Value, false)
			}
		}
		return true
	})
	isReceiver := func(e ast.Expr) bool {
		for {
			paren, ok := e.(*ast.ParenExpr)
			if !ok {
				break
			}
			e = paren.X
		}
		id, ok := e.(*ast.Ident)
		return ok && p.TypesInfo.Uses[id] == receiver
	}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !isReceiver(sel.X) {
			return true
		}
		selection := p.TypesInfo.Selections[sel]
		if selection == nil {
			return true
		}
		if field, ok := selection.Obj().(*types.Var); ok && field.IsField() {
			// Promoted fields belong to the embedded type rather than this suite.
			if len(selection.Index()) != 1 {
				return true
			}
			name := field.Name()
			if writeSelectors[sel] {
				writes[name] = true
				if readWrites[sel] {
					reads[name] = true
				}
			} else {
				reads[name] = true
			}
		}
		return true
	})
	ast.Inspect(f.Body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !isReceiver(sel.X) {
			return true
		}
		selection := p.TypesInfo.Selections[sel]
		if selection == nil {
			return true
		}
		fn, ok := selection.Obj().(*types.Func)
		if !ok {
			return true
		}
		sig := fn.Type().(*types.Signature)
		if sig.Recv() != nil && NamedOf(sig.Recv().Type()) == NamedOf(receiver.Type()) {
			calls[fn.Name()] = true
		}
		return true
	})
	return Method{Name: f.Name.Name, Position: pos(f.Pos()), Reads: sortedNames(reads), Writes: sortedNames(writes), Calls: sortedNames(calls)}
}

func sortedNames(set map[string]bool) []string {
	if len(set) == 0 {
		return nil // keeps "null" in JSON for no names
	}
	return slices.Sorted(maps.Keys(set))
}
