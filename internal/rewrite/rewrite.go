package rewrite

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Go-Unsuite/unsuite/internal/model"
	"github.com/Go-Unsuite/unsuite/internal/plan"
	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/dave/dst/dstutil"
)

// Result contains the complete source set after applying a plan, including
// unchanged files. A nil entry is a file the rewrite emptied down to its package
// clause, which the caller should delete. Apply never writes files.
type Result struct {
	Files       map[string][]byte
	Diagnostics []Diagnostic
}

// SuiteError reports a planned suite the rewriter cannot convert safely, such
// as a hook body using a name the fixture reserves. The caller can leave that
// suite unchanged and apply the plan again; Apply never mutates its inputs.
type SuiteError struct {
	Package  string
	Suite    string
	Position model.Position
	Err      error
}

func (e *SuiteError) Error() string { return "suite " + e.Suite + ": " + e.Err.Error() }
func (e *SuiteError) Unwrap() error { return e.Err }

// Diagnostic contains only the plan's reasons for leaving a suite unchanged.
type Diagnostic struct {
	Package  string         `json:"package"`
	Suite    string         `json:"suite"`
	Position model.Position `json:"position"`
	Reasons  []plan.Reason  `json:"reasons"`
}

type sourceFile struct {
	tree      *dst.File
	decorator *decorator.Decorator
	changed   bool
	split     bool
	imports   []*dst.ImportSpec
	// owners are the suites converted into this file, blamed when its
	// imports cannot be finished.
	owners []SuiteError
}

// Apply applies the plan entirely in memory. Unchanged files retain their exact
// bytes, and parallel eligibility is taken only from the plan.
func Apply(sources map[string][]byte, planned *plan.Report) (*Result, error) {
	if planned == nil {
		return nil, fmt.Errorf("apply rewrite plan: nil plan")
	}
	result := &Result{Files: map[string][]byte{}, Diagnostics: []Diagnostic{}}
	for name, data := range sources {
		result.Files[name] = bytes.Clone(data)
	}
	files := map[string]*sourceFile{}
	get := func(name string) (*sourceFile, error) {
		if !localGoPath(name) {
			return nil, fmt.Errorf("invalid Go file path %q", name)
		}
		if f := files[name]; f != nil {
			return f, nil
		}
		data, ok := sources[name]
		if !ok {
			return nil, fmt.Errorf("source file %q not found", name)
		}
		fs := token.NewFileSet()
		a, err := parser.ParseFile(fs, name, data, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		d := decorator.NewDecorator(fs)
		tree, err := d.DecorateFile(a)
		if err != nil {
			return nil, fmt.Errorf("decorate %s: %w", name, err)
		}
		f := &sourceFile{tree: tree, decorator: d, imports: append([]*dst.ImportSpec{}, tree.Imports...)}
		files[name] = f
		return f, nil
	}
	// A base suite converts together with every suite embedding it, after
	// them: their fixtures stop naming it, and their s.Run calls decide
	// whether its fixture needs withT.
	key := func(file, name string) string { return path.Dir(file) + ":" + name }
	converting, derived := map[string]bool{}, map[string][]plan.Suite{}
	for _, fp := range planned.Files {
		for _, s := range fp.Suites {
			converting[key(fp.Path, s.Name)] = s.Action == plan.Convert
			if s.Base != "" {
				derived[key(fp.Path, s.Base)] = append(derived[key(fp.Path, s.Base)], s)
			}
		}
	}
	withT := map[string]bool{}
	type pendingBase struct {
		fp    plan.File
		suite plan.Suite
	}
	var bases []pendingBase
	convert := func(fp plan.File, suite plan.Suite) error {
		blame := func(err error) error {
			return &SuiteError{Package: fp.Package, Suite: suite.Name, Position: suite.Position, Err: err}
		}
		if suite.Base != "" && !converting[key(fp.Path, suite.Base)] {
			return blame(fmt.Errorf("its base suite %s stays unchanged", suite.Base))
		}
		for _, d := range derived[key(fp.Path, suite.Name)] {
			if d.Action != plan.Convert {
				return blame(fmt.Errorf("%s, which embeds it, stays unchanged", d.Name))
			}
		}
		if suite.Action != plan.Convert || suite.Conversion == nil {
			return fmt.Errorf("suite %s: missing conversion", suite.Name)
		}
		c := suite.Conversion
		if !localGoPath(c.NewFile) {
			return fmt.Errorf("suite %s: invalid Go file path %q", suite.Name, c.NewFile)
		}
		for _, name := range append([]string{c.Fixture.Type, c.Fixture.Constructor}, testNames(c)...) {
			if !token.IsIdentifier(name) || name == "_" {
				return fmt.Errorf("suite %s: invalid generated identifier %q", suite.Name, name)
			}
		}
		// Parse sibling sources as well so unplanned methods cannot escape the
		// coverage check merely because their file has no planned method.
		var siblings []string
		for name := range sources {
			if path.Dir(name) == path.Dir(fp.Path) && strings.HasSuffix(name, ".go") {
				siblings = append(siblings, name)
			}
		}
		sort.Strings(siblings)
		for _, name := range siblings {
			if _, err := get(name); err != nil {
				return err
			}
		}
		origin, err := get(fp.Path)
		if err != nil {
			return err
		}
		if err := convertSuite(files, get, origin, fp.Path, suite, SuiteError{Package: fp.Package, Suite: suite.Name, Position: suite.Position}, withT, len(derived[key(fp.Path, suite.Name)]) > 0); err != nil {
			return blame(err)
		}
		return nil
	}
	for _, fp := range planned.Files {
		if !localGoPath(fp.Path) {
			return nil, fmt.Errorf("invalid Go file path %q", fp.Path)
		}
		for _, suite := range fp.Suites {
			if suite.Action == plan.Unchanged {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{fp.Package, suite.Name, suite.Position, append([]plan.Reason{}, suite.Reasons...)})
				continue
			}
			if len(derived[key(fp.Path, suite.Name)]) > 0 {
				bases = append(bases, pendingBase{fp, suite})
				continue
			}
			if err := convert(fp, suite); err != nil {
				return nil, err
			}
		}
		for _, test := range fp.Tests {
			wanted := map[[2]int]bool{}
			for _, sub := range test.Subtests {
				if sub.Parallel {
					wanted[[2]int{sub.Position.Line, sub.Position.Column}] = true
				}
			}
			if !test.Parallel && len(wanted) == 0 {
				continue
			}
			f, err := get(fp.Path)
			if err != nil {
				return nil, err
			}
			fn := findFunction(f.tree, test.Name, "")
			if fn == nil {
				return nil, fmt.Errorf("test %s not found in %s", test.Name, fp.Path)
			}
			if name := paramName(fn.Type); test.Parallel && fn.Body != nil && name != "" && !startsTestingCall(fn.Body, name, "Parallel") {
				prepend(fn.Body, parallelCall(name))
				f.changed = true
			}
			found := 0
			dst.Inspect(fn, func(n dst.Node) bool {
				call, ok := n.(*dst.CallExpr)
				if !ok || len(call.Args) != 2 {
					return true
				}
				original, ok := f.decorator.Map.Ast.Nodes[call]
				if !ok {
					return true
				}
				at := f.decorator.Fset.Position(original.Pos())
				if !wanted[[2]int{at.Line, at.Column}] {
					return true
				}
				lit, ok := call.Args[1].(*dst.FuncLit)
				if !ok {
					return true
				}
				found++
				if name := paramName(lit.Type); name != "" && !startsTestingCall(lit.Body, name, "Parallel") {
					prepend(lit.Body, parallelCall(name))
					f.changed = true
				}
				return true
			})
			if found != len(wanted) {
				return nil, fmt.Errorf("test %s: %d of %d planned subtests not found in %s", test.Name, len(wanted)-found, len(wanted), fp.Path)
			}
		}
	}
	for _, b := range bases {
		if err := convert(b.fp, b.suite); err != nil {
			return nil, err
		}
	}
	for _, name := range sortedNames(files) {
		f := files[name]
		if !f.changed {
			continue
		}
		if err := finishImports(f); err != nil {
			if len(f.owners) > 0 {
				blamed := f.owners[0]
				blamed.Err = fmt.Errorf("imports in %s: %w", name, err)
				return nil, &blamed
			}
			return nil, fmt.Errorf("imports in %s: %w", name, err)
		}
		var out bytes.Buffer
		if err := decorator.Fprint(&out, f.tree); err != nil {
			return nil, fmt.Errorf("restore %s: %w", name, err)
		}
		result.Files[name] = out.Bytes()
		if out.String() == "package "+f.tree.Name.Name+"\n" {
			result.Files[name] = nil
		}
	}
	sort.Slice(result.Diagnostics, func(i, j int) bool {
		a, b := result.Diagnostics[i], result.Diagnostics[j]
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		if a.Position != b.Position {
			return a.Position.Less(b.Position)
		}
		return a.Suite < b.Suite
	})
	return result, nil
}

func localGoPath(name string) bool {
	return !strings.Contains(name, "\\") && filepath.IsLocal(name) && path.Clean(name) == name && strings.HasSuffix(name, ".go")
}
func testNames(c *plan.Conversion) []string {
	var names []string
	for _, t := range c.Tests {
		names = append(names, t.Name)
	}
	return names
}

// inheritHooks drops a derived suite's explicit call to its base's SetupTest
// (first statement) or TearDownTest (last statement): the base fixture's
// constructor runs both, in that same order. A derived hook that replaces the
// base's without such a call would run the base hook too, so it is rejected,
// as is any other call of a base hook.
func inheritHooks(files map[string]*sourceFile, original, pkg, base string, methods map[string]movedMethod) error {
	baseHas := func(name string) bool {
		for file, f := range files {
			if path.Dir(file) == path.Dir(original) && f.tree.Name.Name == pkg && findFunction(f.tree, name, base) != nil {
				return true
			}
		}
		return false
	}
	isBaseCall := func(m movedMethod, stmt dst.Stmt, hook string) bool {
		es, ok := stmt.(*dst.ExprStmt)
		if !ok {
			return false
		}
		call, ok := es.X.(*dst.CallExpr)
		if !ok || len(call.Args) != 0 {
			return false
		}
		sel, ok := call.Fun.(*dst.SelectorExpr)
		if !ok || sel.Sel.Name != hook {
			return false
		}
		field, ok := sel.X.(*dst.SelectorExpr)
		if !ok || field.Sel.Name != base {
			return false
		}
		id, ok := field.X.(*dst.Ident)
		return ok && receiverReferences(m)[id]
	}
	for i, hook := range []string{"SetupTest", "TearDownTest"} {
		m, ok := methods[hook]
		if !ok || m.fn.Body == nil || !baseHas(hook) {
			continue
		}
		list := m.fn.Body.List
		at := 0
		if i == 1 {
			at = len(list) - 1
		}
		if len(list) == 0 || !isBaseCall(m, list[at], hook) {
			where := "first"
			if i == 1 {
				where = "last"
			}
			return fmt.Errorf("%s replaces %s.%s without calling it as its %s statement", hook, base, hook, where)
		}
		m.fn.Body.List = append(append([]dst.Stmt{}, list[:at]...), list[at+1:]...)
	}
	for _, m := range methods {
		found := ""
		dst.Inspect(m.fn, func(n dst.Node) bool {
			if sel, ok := n.(*dst.SelectorExpr); ok && model.IsHook(sel.Sel.Name) {
				if field, ok := sel.X.(*dst.SelectorExpr); ok && field.Sel.Name == base {
					found = sel.Sel.Name
				}
			}
			return found == ""
		})
		if found != "" {
			return fmt.Errorf("%s calls %s.%s, which the base fixture's constructor already runs", m.fn.Name.Name, base, found)
		}
	}
	return nil
}

func receiverType(fn *dst.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	e := fn.Recv.List[0].Type
	if p, ok := e.(*dst.StarExpr); ok {
		e = p.X
	}
	if id, ok := e.(*dst.Ident); ok {
		return id.Name
	}
	return ""
}
func findFunction(file *dst.File, name, receiver string) *dst.FuncDecl {
	for _, decl := range file.Decls {
		if fn, ok := decl.(*dst.FuncDecl); ok && fn.Name.Name == name && receiverType(fn) == receiver {
			return fn
		}
	}
	return nil
}

type movedMethod struct {
	fn   *dst.FuncDecl
	file *sourceFile
	name string
}

func convertSuite(files map[string]*sourceFile, get func(string) (*sourceFile, error), origin *sourceFile, original string, s plan.Suite, owner SuiteError, withT map[string]bool, isBase bool) error {
	c := s.Conversion
	base := c.Fixture.Base
	if base != nil && c.Fixture.Shared != "" {
		return fmt.Errorf("the plan shares a fixture that embeds base fixture %s", base.Type)
	}
	var typeDecl *dst.GenDecl
	var spec *dst.TypeSpec
	for _, decl := range origin.tree.Decls {
		if g, ok := decl.(*dst.GenDecl); ok && g.Tok == token.TYPE {
			for _, sp := range g.Specs {
				if t, ok := sp.(*dst.TypeSpec); ok && t.Name.Name == s.Name {
					typeDecl = g
					spec = t
				}
			}
		}
	}
	if spec == nil {
		return fmt.Errorf("declaration not found")
	}
	structure, ok := spec.Type.(*dst.StructType)
	if !ok {
		return fmt.Errorf("declaration is not a struct")
	}
	methods := map[string]movedMethod{}
	loadMethod := func(m model.Method) error {
		filename := m.Position.File
		if filename == "" {
			filename = original
		}
		f, err := get(filename)
		if err != nil {
			return err
		}
		fn := findFunction(f.tree, m.Name, s.Name)
		if fn == nil {
			return fmt.Errorf("method %s not found in %s", m.Name, filename)
		}
		methods[m.Name] = movedMethod{fn, f, filename}
		return nil
	}
	for _, h := range c.Hooks {
		if err := loadMethod(h.Method); err != nil {
			return err
		}
		switch h.Target {
		case plan.Cleanup, plan.FixtureConstructor, plan.SuiteOnce, plan.TestMain, plan.SubtestHook:
		default:
			return fmt.Errorf("unsupported hook target %q", h.Target)
		}
		if (h.Target == plan.SuiteOnce || h.Target == plan.TestMain) && c.Fixture.Shared == "" {
			return fmt.Errorf("hook %s targets %s without a shared fixture", h.Method.Name, h.Target)
		}
	}
	for _, h := range c.Helpers {
		if err := loadMethod(h); err != nil {
			return err
		}
	}
	for _, t := range c.Tests {
		if err := loadMethod(t.Method); err != nil {
			return err
		}
	}
	// Include every supplied source in this directory and package when checking
	// coverage; a plan may never silently discard an unplanned method.
	sourceNames := make([]string, 0, len(files))
	for n := range files {
		sourceNames = append(sourceNames, n)
	}
	sort.Strings(sourceNames)
	for _, name := range sourceNames {
		f := files[name]
		if path.Dir(name) != path.Dir(original) || f.tree.Name.Name != origin.tree.Name.Name {
			continue
		}
		for _, d := range f.tree.Decls {
			if fn, ok := d.(*dst.FuncDecl); ok && receiverType(fn) == s.Name && fn.Body != nil {
				if _, ok := methods[fn.Name.Name]; !ok {
					return fmt.Errorf("method %s is not covered by the plan", fn.Name.Name)
				}
			}
		}
	}
	allowed := map[string]bool{"T": true, "Require": true}
	for _, name := range strings.Fields(assertMethods) {
		allowed[name] = true
	}
	for _, field := range structure.Fields.List {
		if len(field.Names) == 0 {
			typ := field.Type
			if star, ok := typ.(*dst.StarExpr); ok {
				typ = star.X
			}
			var name string
			switch typ := typ.(type) {
			case *dst.Ident:
				name = typ.Name
			case *dst.SelectorExpr:
				name = typ.Sel.Name
			}
			if reserved(name) {
				return fmt.Errorf("field %s conflicts with fixture", name)
			}
			if name != "Suite" {
				allowed[name] = true
				// The fixture keeps this embedded field, so whatever it
				// promotes still resolves on f.
				allowed[promoted] = true
			}
		}
		for _, id := range field.Names {
			if reserved(id.Name) {
				return fmt.Errorf("field %s conflicts with fixture", id.Name)
			}
			allowed[id.Name] = true
		}
	}
	for _, h := range c.Helpers {
		if reserved(h.Name) {
			return fmt.Errorf("helper %s conflicts with fixture", h.Name)
		}
		allowed[h.Name] = true
	}
	// Tests may call s.SetupTest() when it becomes a fixture method, unless
	// that method name is already taken.
	for _, h := range c.Hooks {
		if h.Method.Name == "SetupTest" && h.Target == plan.FixtureConstructor && !allowed["setupTest"] {
			allowed["SetupTest"] = true
		}
	}
	// The suite's own methods are known; only helpers (and SetupTest above)
	// may be called on the fixture.
	for name := range methods {
		if _, ok := allowed[name]; !ok {
			allowed[name] = false
		}
	}
	ordered := make([]string, 0, len(methods))
	for name := range methods {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	n, err := pickNames(methods)
	if err != nil {
		return err
	}
	for _, h := range c.Hooks {
		if h.Target != plan.SubtestHook {
			continue
		}
		name := "setupSubTest"
		if h.Method.Name == "TearDownSubTest" {
			name = "tearDownSubTest"
		}
		if allowed[name] {
			return fmt.Errorf("%s would become %s, which the suite already uses", h.Method.Name, name)
		}
		n.subSetup = n.subSetup || h.Method.Name == "SetupSubTest"
		n.subTeardown = n.subTeardown || h.Method.Name == "TearDownSubTest"
	}
	if base != nil {
		if err := inheritHooks(files, original, origin.tree.Name.Name, base.Suite, methods); err != nil {
			return err
		}
	}
	for _, name := range ordered {
		m := methods[name]
		if m.fn.Body == nil {
			continue
		}
		if err := validateBody(m, allowed, n); err != nil {
			return err
		}
	}
	// A test that calls s.SetupTest() to reset state (often inside s.Run)
	// keeps it as a fixture method, which the constructor also calls.
	callsSetup := false
	for _, name := range ordered {
		m := methods[name]
		refs := receiverReferences(m)
		dst.Inspect(m.fn, func(n dst.Node) bool {
			if sel, ok := n.(*dst.SelectorExpr); ok && sel.Sel.Name == "SetupTest" {
				if id, ok := sel.X.(*dst.Ident); ok && refs[id] {
					sel.Sel.Name = "setupTest"
					callsSetup = true
				}
			}
			return true
		})
	}
	// s.Run subtests point the fixture at the subtest's t through withT.
	usesRun := false
	for _, name := range ordered {
		dst.Inspect(methods[name].fn, func(n dst.Node) bool {
			if call, ok := n.(*dst.CallExpr); ok {
				if sel, ok := call.Fun.(*dst.SelectorExpr); ok && subtestCall(call, sel) != nil {
					if id, ok := sel.X.(*dst.Ident); ok && receiverReferences(methods[name])[id] {
						usesRun = true
					}
				}
			}
			return !usesRun
		})
	}
	if base != nil {
		// The base fixture provides withT for this suite's subtests.
		withT[path.Dir(original)+":"+base.Suite] = withT[path.Dir(original)+":"+base.Suite] || usesRun
	} else {
		usesRun = usesRun || withT[path.Dir(original)+":"+s.Name]
	}
	for _, h := range c.Hooks {
		m := methods[h.Method.Name]
		if (h.Target == plan.FixtureConstructor || h.Target == plan.SuiteOnce) && hasReturn(m.fn.Body) && !(callsSetup && h.Method.Name == "SetupTest") {
			return fmt.Errorf("hook %s returns before cleanup registration", h.Method.Name)
		}
	}
	target := origin
	if c.NewFile != original {
		if files[c.NewFile] != nil {
			target = files[c.NewFile]
		} else {
			target = &sourceFile{tree: &dst.File{Name: dst.NewIdent(origin.tree.Name.Name)}, changed: true}
			files[c.NewFile] = target
		}
	}
	contributorNames := map[string]*sourceFile{original: origin}
	for _, m := range methods {
		contributorNames[m.name] = m.file
	}
	var contributorOrder []string
	for name := range contributorNames {
		contributorOrder = append(contributorOrder, name)
	}
	sort.Strings(contributorOrder)
	var contributors []*sourceFile
	for _, name := range contributorOrder {
		contributors = append(contributors, contributorNames[name])
	}
	// Methods move into target from every other contributing file, including
	// the origin when the suite moves to a new file.
	for _, f := range contributors {
		if f == target {
			continue
		}
		for _, im := range f.imports {
			if _, err := importName(im); err != nil {
				return err
			}
		}
	}
	packageNames := map[string]string{"testing": "testing", "assert": "assert", "require": "require", "sync": "sync", "os": "os"}
	knownPaths := map[string]string{"testing": "testing", model.AssertPath: "assert", model.RequirePath: "require"}
	seenAliases := map[string]string{}
	for _, f := range append([]*sourceFile{target}, contributors...) {
		for _, im := range f.tree.Imports {
			p, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				return err
			}
			if key, ok := knownPaths[p]; ok {
				name, err := importName(im)
				if err != nil {
					return err
				}
				if name == "_" {
					continue
				}
				if old, exists := seenAliases[p]; exists && old != name {
					return fmt.Errorf("imports cannot be split safely: conflicting aliases for %s", p)
				}
				seenAliases[p] = name
				packageNames[key] = name
			}
		}
	}
	n.helpers = map[string]bool{}
	for _, h := range c.Helpers {
		n.helpers[h.Name] = true
	}
	if callsSetup {
		n.helpers["setupTest"] = true
	}
	n.compact = base == nil && !isBase && c.Fixture.Shared == "" && conciseMethods(methods, structure, n.helpers, packageNames)
	n.assert, n.require = packageNames["assert"], packageNames["require"]
	omitFixture := n.compact && len(structure.Fields.List) == 1 && len(c.Helpers) == 0 && len(c.Hooks) == 0
	// Require comes second and withT last in the templates that hold them.
	const requireText, withTText = `
func (f *fixtureType) Require() *require.Assertions {
 return require.New(f.t)
}
`, `
func (f *fixtureType) withT(t *testing.T) func() {
 assertions, parent := f.Assertions, f.t
 f.Assertions, f.t = assert.New(t), t
 return func() { f.Assertions, f.t = assertions, parent }
}
`
	template := `package fixture
func constructor(t *testing.T) *fixtureType {
 t.Helper()
 f := &fixtureType{Assertions: assert.New(t), t: t}
 return f
}
` + requireText + withTText
	if base != nil {
		// The base fixture holds the assertions and t, and provides Require
		// and withT.
		template = `package fixture
func constructor(t *testing.T) *fixtureType {
 t.Helper()
 f := &fixtureType{baseType: baseConstructor(t)}
 return f
}
`
	}
	if c.Fixture.Shared != "" {
		// SetupSuite runs once under the first test's t; a require failure
		// there leaves the shared fixture nil, which fails every later test.
		template = `package fixture
func constructor(t *testing.T) *fixtureType {
 t.Helper()
 sharedVar.once.Do(func() {
  f := &fixtureType{Assertions: assert.New(t), t: t}
  sharedVar.fixture = f
 })
 if sharedVar.fixture == nil {
  t.Fatal("SetupSuite failed in an earlier test")
 }
 f := new(fixtureType)
 *f = *sharedVar.fixture
 f.Assertions, f.t = assert.New(t), t
 return f
}
` + requireText + `
var sharedVar struct {
 once    sync.Once
 fixture *fixtureType
}
func TestMain(m *testing.M) {
 code := m.Run()
 if f := sharedVar.fixture; f != nil {
 }
 os.Exit(code)
}
` + withTText
	}
	scaffold, err := decorator.Parse(template)
	if err != nil {
		return fmt.Errorf("parse fixture template: %w", err)
	}
	if n.compact {
		literal := scaffold.Decls[0].(*dst.FuncDecl).Body.List[1].(*dst.AssignStmt).Rhs[0].(*dst.UnaryExpr).X.(*dst.CompositeLit)
		literal.Elts = nil
	}
	dstutil.Apply(scaffold, func(cur *dstutil.Cursor) bool {
		if id, ok := cur.Node().(*dst.Ident); ok {
			switch id.Name {
			case "fixtureType":
				cur.Replace(dst.NewIdent(c.Fixture.Type))
			case "constructor":
				cur.Replace(dst.NewIdent(c.Fixture.Constructor))
			case "sharedVar":
				cur.Replace(dst.NewIdent(c.Fixture.Shared))
			case "baseType":
				cur.Replace(dst.NewIdent(base.Type))
			case "baseConstructor":
				cur.Replace(dst.NewIdent(base.Constructor))
			case "f", "t":
				if sel, ok := cur.Parent().(*dst.SelectorExpr); ok && sel.Sel == id {
					break
				}
				if kv, ok := cur.Parent().(*dst.KeyValueExpr); ok && kv.Key == id {
					break
				}
				if id.Name == "f" {
					id.Name = n.f
				} else {
					id.Name = n.t
				}
			}
		}
		return true
	}, nil)
	dstutil.Apply(scaffold, func(cur *dstutil.Cursor) bool {
		if sel, ok := cur.Node().(*dst.SelectorExpr); ok {
			if id, ok := sel.X.(*dst.Ident); ok {
				if name, ok := packageNames[id.Name]; ok {
					cur.Replace(qualified(name, sel.Sel.Name))
					return false
				}
			}
		}
		return true
	}, nil)
	constructor := scaffold.Decls[0].(*dst.FuncDecl)
	var requireMethod *dst.FuncDecl
	if base == nil {
		requireMethod = scaffold.Decls[1].(*dst.FuncDecl)
	}
	var body []dst.Stmt
	last := len(constructor.Body.List) - 1
	body = append(body, constructor.Body.List[:last]...)
	var testMain *dst.FuncDecl
	var sharedVarDecl *dst.GenDecl
	if c.Fixture.Shared != "" {
		sharedVarDecl = scaffold.Decls[2].(*dst.GenDecl)
		testMain = scaffold.Decls[3].(*dst.FuncDecl)
		once := constructor.Body.List[1].(*dst.ExprStmt).X.(*dst.CallExpr).Args[0].(*dst.FuncLit).Body
		teardown := testMain.Body.List[1].(*dst.IfStmt).Body
		hasTestMain := false
		for _, h := range c.Hooks {
			m := methods[h.Method.Name]
			if m.fn.Body == nil || (h.Target != plan.SuiteOnce && h.Target != plan.TestMain) {
				continue
			}
			rewriteBody(m, false, packageNames["testing"], n)
			stmts := m.fn.Body.List
			if len(stmts) > 0 {
				stmts[0].Decorations().Start = append(append(dst.Decorations{}, m.fn.Decs.Start...), stmts[0].Decorations().Start...)
			}
			if h.Target == plan.SuiteOnce {
				once.List = append(append([]dst.Stmt{once.List[0]}, stmts...), once.List[1])
			} else {
				teardown.List = stmts
				hasTestMain = true
			}
		}
		if !hasTestMain {
			testMain = nil
		}
		sharedVarDecl.Decs.Before = dst.EmptyLine
		sharedVarDecl.Decs.After = dst.EmptyLine
		if testMain != nil {
			testMain.Decs.Before = dst.EmptyLine
			testMain.Decs.After = dst.EmptyLine
		}
	}
	var setupMethod *dst.FuncDecl
	for _, h := range c.Hooks {
		if h.Target != plan.FixtureConstructor {
			continue
		}
		m := methods[h.Method.Name]
		if m.fn.Body == nil {
			continue
		}
		rewriteBody(m, false, packageNames["testing"], n)
		if callsSetup && h.Method.Name == "SetupTest" {
			setupMethod = m.fn
			call := &dst.CallExpr{Fun: selector(dst.NewIdent(n.f), "setupTest")}
			if n.compact {
				call.Args = []dst.Expr{dst.NewIdent(n.t)}
			}
			body = append(body, &dst.ExprStmt{X: call})
			continue
		}
		if len(constructor.Decs.Start) == 0 {
			constructor.Decs.Start = append(dst.Decorations{}, m.fn.Decs.Start...)
		} else if len(m.fn.Body.List) > 0 {
			m.fn.Body.List[0].Decorations().Start = append(append(dst.Decorations{}, m.fn.Decs.Start...), m.fn.Body.List[0].Decorations().Start...)
		}
		body = append(body, m.fn.Body.List...)
	}
	for _, h := range c.Hooks {
		if h.Target != plan.Cleanup {
			continue
		}
		m := methods[h.Method.Name]
		if m.fn.Body == nil {
			continue
		}
		rewriteBody(m, false, packageNames["testing"], n)
		stmt := &dst.ExprStmt{X: &dst.CallExpr{Fun: selector(dst.NewIdent(n.t), "Cleanup"), Args: []dst.Expr{&dst.FuncLit{Type: &dst.FuncType{Params: &dst.FieldList{}}, Body: m.fn.Body}}}}
		stmt.Decs.Start = append(dst.Decorations{}, m.fn.Decs.Start...)
		body = append(body, stmt)
	}
	constructor.Body.List = append(body, constructor.Body.List[last])
	constructor.Decs.Before = dst.EmptyLine
	constructor.Decs.After = dst.EmptyLine
	var fields []*dst.Field
	if requireMethod != nil && !n.compact {
		requireMethod.Decs.Before = dst.EmptyLine
		requireMethod.Decs.After = dst.EmptyLine
		fields = append(fields, &dst.Field{Type: &dst.StarExpr{X: qualified(packageNames["assert"], "Assertions")}}, &dst.Field{Names: []*dst.Ident{dst.NewIdent("t")}, Type: &dst.StarExpr{X: qualified(packageNames["testing"], "T")}})
	} else if base != nil {
		fields = append(fields, &dst.Field{Type: &dst.StarExpr{X: dst.NewIdent(base.Type)}})
	}
	for _, field := range structure.Fields.List {
		if len(field.Names) == 0 {
			if sel, ok := field.Type.(*dst.SelectorExpr); ok && sel.Sel.Name == "Suite" {
				continue
			}
			if id, ok := field.Type.(*dst.Ident); ok && base != nil && id.Name == base.Suite {
				continue
			}
		}
		fields = append(fields, field)
	}
	structure.Fields.List = fields
	spec.Name = dst.NewIdent(c.Fixture.Type)
	generatedType := typeDecl
	if len(typeDecl.Specs) > 1 {
		generatedType = &dst.GenDecl{Tok: token.TYPE, Specs: []dst.Spec{spec}}
		generatedType.Decs.Start = append(dst.Decorations{}, spec.Decs.Start...)
		spec.Decs.Start = nil
		var kept []dst.Spec
		for _, sp := range typeDecl.Specs {
			if sp != spec {
				kept = append(kept, sp)
			}
		}
		typeDecl.Specs = kept
	} else {
		removeDecl(origin.tree, typeDecl)
	}
	generatedType.Lparen = false
	generatedType.Rparen = false
	generatedType.Decs.Before = dst.EmptyLine
	docName := c.Fixture.Type
	if omitFixture && len(c.Tests) > 0 {
		docName = c.Tests[0].Name
	}
	// A doc comment that starts with the suite name (or its possessive) now
	// documents the fixture.
	for _, decs := range []*dst.Decorations{&generatedType.Decs.Start, &spec.Decs.Start} {
		for i, line := range *decs {
			if strings.HasPrefix(line, "// "+s.Name+" ") || strings.HasPrefix(line, "// "+s.Name+"'s ") {
				(*decs)[i] = "// " + docName + line[len("// "+s.Name):]
				break
			}
		}
	}
	generatedType.Decs.After = dst.EmptyLine
	for _, name := range ordered {
		m := methods[name]
		if m.fn.Body != nil {
			removeDecl(m.file.tree, m.fn)
			m.file.changed = true
		}
	}
	if !omitFixture {
		target.tree.Decls = append(target.tree.Decls, generatedType)
	}
	if sharedVarDecl != nil {
		target.tree.Decls = append(target.tree.Decls, sharedVarDecl)
	}
	if !omitFixture {
		target.tree.Decls = append(target.tree.Decls, constructor)
	}
	if requireMethod != nil && !n.compact {
		target.tree.Decls = append(target.tree.Decls, requireMethod)
	}
	if usesRun && base == nil && !n.compact {
		withT := scaffold.Decls[len(scaffold.Decls)-1].(*dst.FuncDecl)
		withT.Decs.Start = dst.Decorations{"// withT points f at a subtest's t and returns a func that restores the parent's."}
		withT.Decs.Before = dst.EmptyLine
		withT.Decs.After = dst.EmptyLine
		target.tree.Decls = append(target.tree.Decls, withT)
	}
	if usesRun {
		for _, h := range c.Hooks {
			m := methods[h.Method.Name]
			if h.Target != plan.SubtestHook || m.fn.Body == nil {
				continue
			}
			rewriteBody(m, false, packageNames["testing"], n)
			m.fn.Name = dst.NewIdent(strings.ToLower(h.Method.Name[:1]) + h.Method.Name[1:])
			m.fn.Recv = &dst.FieldList{List: []*dst.Field{{Names: []*dst.Ident{dst.NewIdent(n.f)}, Type: &dst.StarExpr{X: dst.NewIdent(c.Fixture.Type)}}}}
			if n.compact {
				prependTestingParam(m.fn, n.t, packageNames["testing"])
			}
			prependHelper(m.fn.Body, n)
			m.fn.Decs.Before = dst.EmptyLine
			m.fn.Decs.After = dst.EmptyLine
			target.tree.Decls = append(target.tree.Decls, m.fn)
		}
	}
	if setupMethod != nil {
		setupMethod.Name = dst.NewIdent("setupTest")
		setupMethod.Recv = &dst.FieldList{List: []*dst.Field{{Names: []*dst.Ident{dst.NewIdent(n.f)}, Type: &dst.StarExpr{X: dst.NewIdent(c.Fixture.Type)}}}}
		if n.compact {
			prependTestingParam(setupMethod, n.t, packageNames["testing"])
		}
		prependHelper(setupMethod.Body, n)
		setupMethod.Decs.Before = dst.EmptyLine
		setupMethod.Decs.After = dst.EmptyLine
		target.tree.Decls = append(target.tree.Decls, setupMethod)
	}
	if testMain != nil {
		target.tree.Decls = append(target.tree.Decls, testMain)
	}
	for _, h := range c.Helpers {
		m := methods[h.Name]
		if m.fn.Body == nil {
			continue
		}
		rewriteBody(m, false, packageNames["testing"], n)
		m.fn.Recv = &dst.FieldList{List: []*dst.Field{{Names: []*dst.Ident{dst.NewIdent(n.f)}, Type: &dst.StarExpr{X: dst.NewIdent(c.Fixture.Type)}}}}
		if n.compact {
			prependTestingParam(m.fn, n.t, packageNames["testing"])
		}
		prependHelper(m.fn.Body, n)
		m.fn.Decs.Before = dst.EmptyLine
		m.fn.Decs.After = dst.EmptyLine
		target.tree.Decls = append(target.tree.Decls, m.fn)
	}
	for _, test := range c.Tests {
		m := methods[test.Method.Name]
		if m.fn.Body == nil {
			continue
		}
		rewriteBody(m, true, packageNames["testing"], n)
		m.fn.Recv = nil
		m.fn.Name = dst.NewIdent(test.Name)
		m.fn.Type.Params = &dst.FieldList{List: []*dst.Field{{Names: []*dst.Ident{dst.NewIdent(n.t)}, Type: &dst.StarExpr{X: qualified(packageNames["testing"], "T")}}}}
		var prefix []dst.Stmt
		if test.Parallel {
			if startsTestingCall(m.fn.Body, n.t, "Parallel") {
				prefix = append(prefix, m.fn.Body.List[0])
				m.fn.Body.List = m.fn.Body.List[1:]
			} else {
				prefix = append(prefix, parallelCall(n.t))
			}
		}
		if !omitFixture {
			prefix = append(prefix, &dst.AssignStmt{Lhs: []dst.Expr{dst.NewIdent(n.f)}, Tok: token.DEFINE, Rhs: []dst.Expr{&dst.CallExpr{Fun: dst.NewIdent(c.Fixture.Constructor), Args: []dst.Expr{dst.NewIdent(n.t)}}}})
		}
		usesFixture := false
		dst.Inspect(m.fn.Body, func(node dst.Node) bool {
			if id, ok := node.(*dst.Ident); ok && id.Name == n.f {
				usesFixture = true
			}
			return true
		})
		if !usesFixture && !omitFixture {
			prefix = append(prefix, &dst.AssignStmt{Lhs: []dst.Expr{dst.NewIdent("_")}, Tok: token.ASSIGN, Rhs: []dst.Expr{dst.NewIdent(n.f)}})
		}
		prepend(m.fn.Body, prefix...)
		m.fn.Decs.Before = dst.EmptyLine
		m.fn.Decs.After = dst.EmptyLine
		if omitFixture && test.Name == c.Tests[0].Name {
			m.fn.Decs.Start = append(append(dst.Decorations{}, generatedType.Decs.Start...), m.fn.Decs.Start...)
		}
		target.tree.Decls = append(target.tree.Decls, m.fn)
	}
	for _, entry := range c.EntryPoints {
		filename := entry.Position.File
		if filename == "" {
			filename = original
		}
		f, err := get(filename)
		if err != nil {
			return err
		}
		fn := findFunction(f.tree, entry.Name, "")
		if fn == nil {
			return fmt.Errorf("entry point %s not found", entry.Name)
		}
		removeDecl(f.tree, fn)
		f.changed = true
	}
	for _, f := range contributors {
		if f == target {
			continue
		}
		f.split = true
		for _, im := range f.imports {
			p, err := strconv.Unquote(im.Path.Value)
			if err == nil && !strings.Contains(strings.Split(p, "/")[0], ".") {
				var name *dst.Ident
				if im.Name != nil {
					name = dst.NewIdent(im.Name.Name)
				}
				addStdImport(target, p, name)
				continue
			}
			addImport(target, dst.Clone(im).(*dst.ImportSpec))
		}
		target.split = true
	}
	addStdImport(target, "testing", nil)
	if sharedVarDecl != nil {
		addStdImport(target, "sync", nil)
		if testMain != nil {
			addStdImport(target, "os", nil)
		}
	}
	// A derived fixture gets its assertions from the base fixture.
	for _, p := range []string{model.AssertPath, model.RequirePath} {
		if base == nil {
			addImport(target, &dst.ImportSpec{Path: &dst.BasicLit{Kind: token.STRING, Value: strconv.Quote(p)}})
		}
	}
	// f.BaseSuite (from s.BaseSuite) names the embedded base fixture now.
	if base != nil {
		for _, m := range methods {
			dst.Inspect(m.fn, func(node dst.Node) bool {
				if sel, ok := node.(*dst.SelectorExpr); ok && sel.Sel.Name == base.Suite {
					if id, ok := sel.X.(*dst.Ident); ok && id.Name == n.f {
						sel.Sel = dst.NewIdent(base.Type)
					}
				}
				return true
			})
		}
	}
	// Code outside the suite's methods, such as a benchmark that builds the
	// suite, would lose the type it refers to.
	for _, name := range sortedNames(files) {
		f := files[name]
		if path.Dir(name) != path.Dir(original) || f.tree.Name.Name != origin.tree.Name.Name {
			continue
		}
		used := false
		dstutil.Apply(f.tree, func(cur *dstutil.Cursor) bool {
			if id, ok := cur.Node().(*dst.Ident); ok && id.Name == s.Name {
				if sel, ok := cur.Parent().(*dst.SelectorExpr); !ok || sel.Sel != id {
					used = true
				}
			}
			return !used
		}, nil)
		if used {
			return fmt.Errorf("%s is used outside its methods in %s; move that use into a test or helper method first", s.Name, name)
		}
	}
	origin.changed = true
	target.changed = true
	target.owners = append(target.owners, owner)
	return nil
}

// promoted marks, in a suite's allowed selectors, that a kept embedded field
// may promote more; it is not a valid identifier, so no selector matches it.
const promoted = "<promoted>"

func sortedNames(files map[string]*sourceFile) []string {
	return slices.Sorted(maps.Keys(files))
}

func reserved(name string) bool {
	return name == "t" || name == "Assertions" || name == "Require" || name == "withT"
}

// subtestCall returns the callback of a suite s.Run(name, func() {...}) call,
// given the call and its s.Run selector, or nil for any other form.
func subtestCall(node dst.Node, sel *dst.SelectorExpr) *dst.FuncLit {
	call, ok := node.(*dst.CallExpr)
	if !ok || call.Fun != sel || sel.Sel.Name != "Run" || len(call.Args) != 2 || call.Ellipsis {
		return nil
	}
	lit, ok := call.Args[1].(*dst.FuncLit)
	if !ok || (lit.Type.Params != nil && len(lit.Type.Params.List) > 0) || (lit.Type.Results != nil && len(lit.Type.Results.List) > 0) {
		return nil
	}
	return lit
}

// goUses reports whether a go statement in body refers to one of refs.
func goUses(body *dst.BlockStmt, refs map[*dst.Ident]bool) bool {
	found := false
	dst.Inspect(body, func(n dst.Node) bool {
		if g, ok := n.(*dst.GoStmt); ok {
			dst.Inspect(g, func(n dst.Node) bool {
				if id, ok := n.(*dst.Ident); ok && refs[id] {
					found = true
				}
				return !found
			})
		}
		return !found
	})
	return found
}

// isCallOf reports whether node calls fun with n arguments.
func isCallOf(node dst.Node, fun dst.Expr, n int) bool {
	call, ok := node.(*dst.CallExpr)
	return ok && call.Fun == fun && len(call.Args) == n
}
func removeDecl(f *dst.File, decl dst.Decl) {
	var kept []dst.Decl
	for _, d := range f.Decls {
		if d != decl {
			kept = append(kept, d)
		}
	}
	f.Decls = kept
}
func qualified(pkg, name string) dst.Expr {
	if pkg == "." {
		return dst.NewIdent(name)
	}
	return selector(dst.NewIdent(pkg), name)
}
func selector(x dst.Expr, name string) *dst.SelectorExpr {
	return &dst.SelectorExpr{X: x, Sel: dst.NewIdent(name)}
}
func prependHelper(body *dst.BlockStmt, n names) {
	if n.compact && startsTestingCall(body, n.t, "Helper") {
		return
	}
	prepend(body, &dst.ExprStmt{X: &dst.CallExpr{Fun: selector(testingExpr(n, false), "Helper")}})
}

// testingExpr is the *testing.T a moved method should use: the test's own
// parameter when the method is a test, otherwise the fixture's t field.
func testingExpr(n names, test bool) dst.Expr {
	if test || n.compact {
		return dst.NewIdent(n.t)
	}
	return selector(dst.NewIdent(n.f), "t")
}

// names are the generated fixture variable and *testing.T parameter for one
// suite: f and t, unless a moved method already uses that name for something
// else.
type names struct {
	f, t            string
	compact         bool
	assert, require string
	helpers         map[string]bool
	// subSetup and subTeardown are set when the suite has SetupSubTest or
	// TearDownSubTest, which every converted s.Run subtest calls.
	subSetup, subTeardown bool
}

func pickNames(methods map[string]movedMethod) (names, error) {
	used := map[string]bool{}
	for _, m := range methods {
		refs := receiverReferences(m)
		dstutil.Apply(m.fn, func(cur *dstutil.Cursor) bool {
			id, ok := cur.Node().(*dst.Ident)
			if !ok || refs[id] {
				return true
			}
			if sel, ok := cur.Parent().(*dst.SelectorExpr); ok && sel.Sel == id {
				return true
			}
			if kv, ok := cur.Parent().(*dst.KeyValueExpr); ok && kv.Key == id {
				return true
			}
			used[id.Name] = true
			return true
		}, nil)
	}
	first := func(candidates ...string) string {
		for _, c := range candidates {
			if !used[c] {
				return c
			}
		}
		return ""
	}
	n := names{f: first("f", "fx", "fixture"), t: first("t", "tt", "test")}
	if n.f == "" || n.t == "" {
		return n, fmt.Errorf("every candidate name for the fixture variable or its t is already in use")
	}
	return n, nil
}

// prepend inserts statements at the start of body and puts every statement on
// its own line, so a one-line body such as { s.Shared = 2 } does not become
// { t.Parallel(); f := newFixture(t); f.Shared = 2 }.
func prepend(body *dst.BlockStmt, stmts ...dst.Stmt) {
	body.List = append(stmts, body.List...)
	if len(body.List) == 0 {
		return
	}
	for _, stmt := range body.List {
		if decs := stmt.Decorations(); decs.Before == dst.None {
			decs.Before = dst.NewLine
		}
	}
	if last := body.List[len(body.List)-1].Decorations(); last.After == dst.None {
		last.After = dst.NewLine
	}
}

func parallelCall(t string) dst.Stmt {
	return &dst.ExprStmt{X: &dst.CallExpr{Fun: selector(dst.NewIdent(t), "Parallel")}}
}

// paramName is the name of a test function's *testing.T parameter, or "" when
// it is unnamed and so cannot be called.
func paramName(ft *dst.FuncType) string {
	if ft.Params == nil || len(ft.Params.List) == 0 || len(ft.Params.List[0].Names) == 0 {
		return ""
	}
	if name := ft.Params.List[0].Names[0].Name; name != "_" {
		return name
	}
	return ""
}
func startsTestingCall(body *dst.BlockStmt, t, method string) bool {
	if body == nil || len(body.List) == 0 {
		return false
	}
	e, ok := body.List[0].(*dst.ExprStmt)
	if !ok {
		return false
	}
	call, ok := e.X.(*dst.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok || sel.Sel.Name != method {
		return false
	}
	id, ok := sel.X.(*dst.Ident)
	return ok && id.Name == t && len(call.Args) == 0
}
func hasReturn(body *dst.BlockStmt) bool {
	found := false
	if body != nil {
		dst.Inspect(body, func(n dst.Node) bool {
			if _, ok := n.(*dst.FuncLit); ok {
				return false
			}
			if _, ok := n.(*dst.ReturnStmt); ok {
				found = true
			}
			return true
		})
	}
	return found
}

// Receiver references are obtained from go/parser's lexical object resolution,
// rather than by spelling. Selector names and literal keys are not references.
func receiverReferences(m movedMethod) map[*dst.Ident]bool {
	refs := map[*dst.Ident]bool{}
	if m.fn.Recv == nil || len(m.fn.Recv.List) == 0 || len(m.fn.Recv.List[0].Names) == 0 {
		return refs
	}
	receiver := m.fn.Recv.List[0].Names[0]
	if receiver.Name == "_" {
		return refs
	}
	a, ok := m.file.decorator.Ast.Nodes[receiver].(*ast.Ident)
	if !ok || a.Obj == nil {
		return refs
	}
	var excluded = map[*dst.Ident]bool{}
	dst.Inspect(m.fn, func(n dst.Node) bool {
		switch x := n.(type) {
		case *dst.SelectorExpr:
			excluded[x.Sel] = true
		case *dst.KeyValueExpr:
			if id, ok := x.Key.(*dst.Ident); ok {
				excluded[id] = true
			}
		}
		return true
	})
	dst.Inspect(m.fn, func(n dst.Node) bool {
		if id, ok := n.(*dst.Ident); ok && !excluded[id] {
			if original, ok := m.file.decorator.Ast.Nodes[id].(*ast.Ident); ok && original.Obj == a.Obj {
				refs[id] = true
			}
		}
		return true
	})
	return refs
}
func validateBody(m movedMethod, allowed map[string]bool, names names) error {
	refs := receiverReferences(m)
	var problem error
	dstutil.Apply(m.fn, func(cur *dstutil.Cursor) bool {
		if problem != nil {
			return false
		}
		switch n := cur.Node().(type) {
		case *dst.Ident:
			if refs[n] {
				return true
			}
			if n.Name != names.f && n.Name != names.t {
				return true
			}
			if parent, ok := cur.Parent().(*dst.SelectorExpr); ok && parent.Sel == n {
				return true
			}
			if parent, ok := cur.Parent().(*dst.KeyValueExpr); ok && parent.Key == n {
				return true
			}
			problem = fmt.Errorf("method %s uses reserved fixture name %s", m.fn.Name.Name, n.Name)
		case *dst.SelectorExpr:
			id, ok := n.X.(*dst.Ident)
			if !ok || !refs[id] {
				return true
			}
			// Any other selector on a compiling suite is promoted from an
			// embedded field, except testify's own suite methods.
			if _, known := allowed[n.Sel.Name]; allowed[promoted] && !known && n.Sel.Name != "SetT" && n.Sel.Name != "SetS" && n.Sel.Name != "Run" && n.Sel.Name != "Assert" {
				return true
			}
			if n.Sel.Name == "Run" || n.Sel.Name == "Assert" {
				lit := subtestCall(cur.Parent(), n)
				if lit == nil && !(n.Sel.Name == "Assert" && isCallOf(cur.Parent(), n, 0)) {
					problem = fmt.Errorf("method %s uses %s.%s in a form that cannot be converted", m.fn.Name.Name, id.Name, n.Sel.Name)
				}
				// withT swaps the fixture's t back when the subtest returns; a
				// goroutine still using the fixture then would race with it. The
				// goroutine may sit in a table case the callback calls, so the
				// whole method is checked.
				if lit != nil && goUses(m.fn.Body, refs) {
					problem = fmt.Errorf("method %s starts a goroutine that uses %s inside %s.Run, which would race with the subtest's end", m.fn.Name.Name, id.Name, id.Name)
				}
				return true
			}
			if !allowed[n.Sel.Name] {
				problem = fmt.Errorf("method %s uses unsupported receiver selector %s", m.fn.Name.Name, n.Sel.Name)
			}
		}
		return true
	}, nil)
	return problem
}
func rewriteBody(m movedMethod, test bool, testingName string, n names) {
	refs := receiverReferences(m)
	dstutil.Apply(m.fn.Body, func(cur *dstutil.Cursor) bool {
		if call, ok := cur.Node().(*dst.CallExpr); ok {
			if n.compact {
				conciseCall(call, refs, n)
			}
			if sel, ok := call.Fun.(*dst.SelectorExpr); ok {
				if id, ok := sel.X.(*dst.Ident); ok && refs[id] {
					// s.Run(name, func() {...}) runs the callback as a subtest with
					// the same suite pointed at the subtest's t, so the fixture is
					// kept and only its t is swapped for the subtest.
					if lit := subtestCall(call, sel); lit != nil {
						call.Fun = selector(testingExpr(n, test), "Run")
						lit.Type.Params = &dst.FieldList{List: []*dst.Field{{Names: []*dst.Ident{dst.NewIdent(n.t)}, Type: &dst.StarExpr{X: qualified(testingName, "T")}}}}
						// Same order as testify: point at the subtest's t, run
						// SetupSubTest, and defer TearDownSubTest.
						var stmts []dst.Stmt
						if !n.compact {
							stmts = append(stmts, &dst.DeferStmt{Call: &dst.CallExpr{Fun: &dst.CallExpr{Fun: selector(dst.NewIdent(n.f), "withT"), Args: []dst.Expr{dst.NewIdent(n.t)}}}})
						}
						if n.subSetup {
							call := &dst.CallExpr{Fun: selector(dst.NewIdent(n.f), "setupSubTest")}
							if n.compact {
								call.Args = []dst.Expr{dst.NewIdent(n.t)}
							}
							stmts = append(stmts, &dst.ExprStmt{X: call})
						}
						if n.subTeardown {
							call := &dst.CallExpr{Fun: selector(dst.NewIdent(n.f), "tearDownSubTest")}
							if n.compact {
								call.Args = []dst.Expr{dst.NewIdent(n.t)}
							}
							stmts = append(stmts, &dst.DeferStmt{Call: call})
						}
						prepend(lit.Body, stmts...)
						return true
					}
					if sel.Sel.Name == "Assert" && len(call.Args) == 0 {
						replacement := selector(dst.NewIdent(n.f), "Assertions")
						*replacement.Decorations() = *call.Decorations()
						cur.Replace(replacement)
						return false
					}
				}
			}
			if sel, ok := call.Fun.(*dst.SelectorExpr); ok && sel.Sel.Name == "T" {
				if id, ok := sel.X.(*dst.Ident); ok && refs[id] && len(call.Args) == 0 {
					replacement := testingExpr(n, test)
					*replacement.Decorations() = *call.Decorations()
					cur.Replace(replacement)
					return false
				}
			}
		}
		if sel, ok := cur.Node().(*dst.SelectorExpr); ok && sel.Sel.Name == "T" {
			if id, ok := sel.X.(*dst.Ident); ok && refs[id] {
				cur.Replace(&dst.FuncLit{Type: &dst.FuncType{Params: &dst.FieldList{}, Results: &dst.FieldList{List: []*dst.Field{{Type: &dst.StarExpr{X: qualified(testingName, "T")}}}}}, Body: &dst.BlockStmt{List: []dst.Stmt{&dst.ReturnStmt{Results: []dst.Expr{testingExpr(n, test)}}}}})
				return false
			}
		}
		if id, ok := cur.Node().(*dst.Ident); ok && refs[id] {
			id.Name = n.f
		}
		return true
	}, nil)
}

// This is the fixed public method set promoted by assert.Assertions. Suite's
// lifecycle and subtest methods are deliberately absent.
const assertMethods = `Condition Conditionf Contains Containsf DirExists DirExistsf ElementsMatch ElementsMatchf Empty Emptyf Equal EqualError EqualErrorf EqualExportedValues EqualExportedValuesf EqualValues EqualValuesf Equalf Error ErrorAs ErrorAsf ErrorContains ErrorContainsf ErrorIs ErrorIsf Errorf Eventually EventuallyWithT EventuallyWithTf Eventuallyf Exactly Exactlyf Fail FailNow FailNowf Failf False Falsef FileExists FileExistsf Greater GreaterOrEqual GreaterOrEqualf Greaterf HTTPBodyContains HTTPBodyContainsf HTTPBodyNotContains HTTPBodyNotContainsf HTTPError HTTPErrorf HTTPRedirect HTTPRedirectf HTTPStatusCode HTTPStatusCodef HTTPSuccess HTTPSuccessf Implements Implementsf InDelta InDeltaMapValues InDeltaMapValuesf InDeltaSlice InDeltaSlicef InDeltaf InEpsilon InEpsilonSlice InEpsilonSlicef InEpsilonf IsDecreasing IsDecreasingf IsIncreasing IsIncreasingf IsNonDecreasing IsNonDecreasingf IsNonIncreasing IsNonIncreasingf IsNotType IsNotTypef IsType IsTypef JSONEq JSONEqf Len Lenf Less LessOrEqual LessOrEqualf Lessf Negative Negativef Never Neverf Nil Nilf NoDirExists NoDirExistsf NoError NoErrorf NoFileExists NoFileExistsf NotContains NotContainsf NotElementsMatch NotElementsMatchf NotEmpty NotEmptyf NotEqual NotEqualValues NotEqualValuesf NotEqualf NotErrorAs NotErrorAsf NotErrorIs NotErrorIsf NotImplements NotImplementsf NotNil NotNilf NotPanics NotPanicsf NotRegexp NotRegexpf NotSame NotSamef NotSubset NotSubsetf NotZero NotZerof Panics PanicsWithError PanicsWithErrorf PanicsWithValue PanicsWithValuef Panicsf Positive Positivef Regexp Regexpf Same Samef Subset Subsetf True Truef WithinDuration WithinDurationf WithinRange WithinRangef YAMLEq YAMLEqf Zero Zerof`

func importName(im *dst.ImportSpec) (string, error) {
	if im.Name != nil {
		return im.Name.Name, nil
	}
	p, err := strconv.Unquote(im.Path.Value)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(p, "gopkg.in/") {
		return "", fmt.Errorf("imports cannot be split safely: %s", p)
	}
	name := path.Base(p)
	if len(name) > 1 && name[0] == 'v' {
		if _, err := strconv.Atoi(name[1:]); err == nil {
			name = path.Base(path.Dir(p))
		}
	}
	if !token.IsIdentifier(name) {
		return "", fmt.Errorf("imports cannot be split safely: %s", p)
	}
	return name, nil
}
func addImport(f *sourceFile, im *dst.ImportSpec) {
	for _, old := range f.tree.Imports {
		if old.Path.Value == im.Path.Value {
			if old.Name != nil && old.Name.Name == "_" && im.Name == nil {
				old.Name = nil
			}
			return
		}
	}
	var block *dst.GenDecl
	for _, d := range f.tree.Decls {
		if g, ok := d.(*dst.GenDecl); ok && g.Tok == token.IMPORT {
			block = g
			break
		}
	}
	if block == nil {
		block = &dst.GenDecl{Tok: token.IMPORT, Lparen: true, Rparen: true}
		block.Decs.After = dst.EmptyLine
		f.tree.Decls = append([]dst.Decl{block}, f.tree.Decls...)
	}
	block.Specs = append(block.Specs, im)
	if len(block.Specs) > 1 {
		block.Lparen = true
		block.Rparen = true
	}
	f.tree.Imports = append(f.tree.Imports, im)
}

// addStdImport adds a standard-library import after the last one already in
// the import block, so it joins the standard group rather than the testify one.
func addStdImport(f *sourceFile, importPath string, name *dst.Ident) {
	quoted := strconv.Quote(importPath)
	for _, old := range f.tree.Imports {
		if old.Path.Value == quoted {
			return
		}
	}
	im := &dst.ImportSpec{Name: name, Path: &dst.BasicLit{Kind: token.STRING, Value: quoted}}
	for _, d := range f.tree.Decls {
		g, ok := d.(*dst.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			continue
		}
		at := 0
		for i, sp := range g.Specs {
			if p, err := strconv.Unquote(sp.(*dst.ImportSpec).Path.Value); err == nil && !strings.Contains(strings.Split(p, "/")[0], ".") {
				at = i + 1
			}
		}
		im.Decs.Before = dst.NewLine
		if at > 0 {
			// Keep a group-ending blank line after the new spec, not before it.
			prev := g.Specs[at-1].(*dst.ImportSpec)
			if prev.Decs.After == dst.EmptyLine {
				prev.Decs.After, im.Decs.After = dst.NewLine, dst.EmptyLine
			}
		}
		g.Specs = append(g.Specs[:at], append([]dst.Spec{im}, g.Specs[at:]...)...)
		g.Lparen, g.Rparen = true, true
		f.tree.Imports = append(f.tree.Imports, im)
		return
	}
	addImport(f, im)
}

func finishImports(f *sourceFile) error {
	empty := true
	for _, d := range f.tree.Decls {
		if g, ok := d.(*dst.GenDecl); !ok || g.Tok != token.IMPORT {
			empty = false
		}
	}
	// Print and reparse so go/parser's scope resolution tells a package
	// qualifier from a local variable of the same name, such as queue.Push()
	// on a local queue.
	var printed bytes.Buffer
	if err := decorator.Fprint(&printed, f.tree); err != nil {
		return err
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), "", printed.Bytes(), 0)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	ast.Inspect(parsed, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil {
				used[id.Name] = true
			}
		}
		return true
	})
	keep := map[*dst.ImportSpec]bool{}
	byName := map[string]string{}
	for _, im := range f.tree.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			return err
		}
		if f.split || p == model.SuitePath || p == model.AssertPath || p == model.RequirePath {
			name, err := importName(im)
			if err != nil {
				return err
			}
			// A moved dot import cannot be used in a file with no declarations.
			if name == "." && f.split && empty {
				continue
			}
			if name != "." && name != "_" && !used[name] {
				continue
			}
		}
		if name, err := importName(im); err == nil && name != "." && name != "_" {
			if other, ok := byName[name]; ok && other != p {
				return fmt.Errorf("%s and %s are both imported as %s", other, p, name)
			}
			byName[name] = p
		}
		keep[im] = true
	}
	f.tree.Imports = nil
	var decls []dst.Decl
	for _, d := range f.tree.Decls {
		g, ok := d.(*dst.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			decls = append(decls, d)
			continue
		}
		var specs []dst.Spec
		for _, sp := range g.Specs {
			im := sp.(*dst.ImportSpec)
			if keep[im] {
				specs = append(specs, im)
				f.tree.Imports = append(f.tree.Imports, im)
			}
		}
		g.Specs = specs
		if len(specs) == 1 && len(g.Decs.Lparen) == 0 && len(specs[0].Decorations().Start) == 0 && len(specs[0].Decorations().End) == 0 {
			g.Lparen, g.Rparen = false, false
		}
		if len(specs) > 0 {
			decls = append(decls, g)
		}
	}
	f.tree.Decls = decls
	// Newly added testify imports form their own group after standard imports.
	for _, im := range f.tree.Imports {
		if im.Path.Value == strconv.Quote(model.AssertPath) {
			im.Decs.Before = dst.EmptyLine
		}
	}
	return nil
}
