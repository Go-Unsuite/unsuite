package analysis

import (
	"go/ast"
	"go/types"
	"sort"
	"strings"

	"github.com/mchau/unsuite/internal/model"
)

// Report is the versioned analysis result. The embedded discovery descriptions
// retain their existing fields; eligibility is supplied only by analysis.
type Report struct {
	Schema   int             `json:"schema"`
	Findings []model.Finding `json:"findings"`
	Suites   []Suite         `json:"suites"`
	Tests    []Test          `json:"tests"`
}

type Suite struct {
	model.Suite
	Convertible bool     `json:"convertible"`
	Tests       []Method `json:"tests"`
}

type Method struct {
	model.Method
	CanRunInParallel bool `json:"can_run_in_parallel"`
}

type Test struct {
	model.Test
	CanRunInParallel bool `json:"can_run_in_parallel"`
}

// HasBlockers reports whether analysis prevents parallel execution.
func (r *Report) HasBlockers() bool {
	for _, f := range r.Findings {
		if f.Severity == "error" || f.Severity == "blocks-parallel" {
			return true
		}
	}
	return false
}

// Analyze applies safety rules without modifying the discovery model or source.
func Analyze(discovered *model.Report) *Report {
	r := &Report{Schema: 1, Findings: []model.Finding{}, Suites: []Suite{}, Tests: []Test{}}
	currentPackage := ""
	blocked := map[string]bool{}
	unconvertible := map[string]bool{}
	reportedMocks := map[string]bool{}
	key := func(pkg, suite, test string) string { return pkg + "/" + suite + "/" + test }
	add := func(id, severity, suite, test string, pos model.Position, reason, fix string) {
		if severity == "error" || severity == "blocks-parallel" || severity == "report" {
			blocked[key(currentPackage, suite, test)] = true
		}
		if severity == "report" && suite != "" {
			unconvertible[key(currentPackage, suite, "")] = true
		}
		if id == "R005" {
			reportedMocks[key(currentPackage, suite, test)] = true
		}
		r.Findings = append(r.Findings, model.Finding{RuleID: id, Severity: severity, Suite: suite, Test: test, Position: pos, Reason: reason, SuggestedFix: fix, RuleURL: "docs/rules/" + id + ".md"})
	}
	for _, s := range discovered.Suites {
		result := Suite{Suite: s, Convertible: true, Tests: []Method{}}
		for _, m := range s.Tests {
			result.Tests = append(result.Tests, Method{Method: m, CanRunInParallel: true})
		}
		r.Suites = append(r.Suites, result)
	}
	for _, t := range discovered.Tests {
		r.Tests = append(r.Tests, Test{Test: t, CanRunInParallel: true})
	}
	for _, s := range discovered.Suites {
		currentPackage = s.Package
		analyzeSuiteState(s, add)
	}
	for _, p := range discovered.Packages {
		currentPackage = p.Path
		for _, st := range p.Structs {
			if !suiteType(st.Type, map[types.Type]bool{}) {
				continue
			}
			index := -1
			for i := range r.Suites {
				if r.Suites[i].Package == p.Path && r.Suites[i].Name == st.Name {
					index = i
					break
				}
			}
			if index < 0 {
				s := Suite{Suite: model.Suite{Name: st.Name, Package: p.Path, Position: st.Position}, Convertible: true, Tests: []Method{}}
				for _, fn := range p.Functions {
					if receiver(fn.Object) == st.Name && isTestMethod(fn.Name) {
						s.Tests = append(s.Tests, Method{Method: model.Method{Name: fn.Name, Position: fn.Position}, CanRunInParallel: true})
					}
				}
				if len(s.Tests) == 0 {
					// Preserve discovery membership for indirect types with no
					// declared tests, while still reporting the construct.
					add("R001", "report", st.Name, "", st.Position, "Embedded custom base suite is left unchanged because its lifecycle and state cannot be converted safely.", "Replace the embedded custom base suite with a direct suite.Suite embedding and move its fields and methods onto this suite.")
					continue
				}
				r.Suites = append(r.Suites, s)
				index = len(r.Suites) - 1
			}
			s := &r.Suites[index]
			report := func(id string, pos model.Position, reason, fix string) {
				s.Convertible = false
				add(id, "report", st.Name, "", pos, reason, fix)
			}
			for _, field := range st.Embedded {
				if named(field.Type(), "github.com/stretchr/testify/suite", "Suite") {
					continue
				}
				if suiteType(field.Type(), map[types.Type]bool{}) {
					report("R001", p.Position(field.Pos()), "Embedded custom base suite is left unchanged because its lifecycle and state cannot be converted safely.", "Replace the embedded custom base suite with a direct suite.Suite embedding and move its fields and methods onto this suite.")
				}
			}
			for i := 0; i < st.Methods.Len(); i++ {
				sel := st.Methods.At(i)
				if hook(sel.Obj().Name()) && len(sel.Index()) > 1 {
					report("R002", st.Position, "Indirect implementation of "+sel.Obj().Name()+" through embedding is left unchanged.", "Declare "+sel.Obj().Name()+" directly on "+st.Name+" and move the embedded hook body into it.")
				}
			}
			setup, teardown := false, false
			setupSafe := true
			for _, fn := range p.Functions {
				if receiver(fn.Object) != st.Name {
					continue
				}
				if fn.Name == "SetupSuite" {
					setup = true
					if len(fn.SharedWrites) > 0 || len(fn.MockUses) > 0 {
						setupSafe = false
					}
				}
				if fn.Name == "TearDownSuite" {
					teardown = true
				}
				if (fn.Name == "BeforeTest" || fn.Name == "AfterTest") && unsafeHook(p, fn) {
					setupSafe = false
					report("R003", fn.Position, fn.Name+" uses more than the test name and suite fields and is left unchanged.", "Rewrite "+fn.Name+" to use only its test-name parameter and the suite fields; remove suite-name and external-state dependencies.")
				}
			}
			if teardown && (!setup || !setupSafe || !s.Convertible) {
				report("R004", st.Position, "TearDownSuite has no matching convertible SetupSuite and is left unchanged.", "Add a directly declared SetupSuite with convertible setup and pair its resources with TearDownSuite cleanup.")
			}
			// A mock field counts even when all its methods are promoted or unused.
			if containsMock(st.Type, map[types.Type]bool{}) {
				report("R005", st.Position, "Use of testify/mock is left in place because mock state and expectations require manual conversion.", "Keep this suite unchanged and manually replace testify/mock with a per-test fake before converting it.")
			}
		}
		// Compute local call reachability so helpers and lifecycle hooks affect the
		// tests that execute them, without flagging unrelated ordinary functions.
		functions := map[*types.Func]model.FunctionFacts{}
		for _, fn := range p.Functions {
			functions[fn.Object] = fn
		}
		check := func(root model.FunctionFacts, suite, test string) {
			seen := map[*types.Func]bool{}
			var visit func(model.FunctionFacts)
			visit = func(fn model.FunctionFacts) {
				if seen[fn.Object] {
					return
				}
				seen[fn.Object] = true
				for _, fixture := range fn.WrongTFixtures {
					add("P008", "error", suite, test, fixture.Position, "Fixture "+fixture.Object.Name()+" uses the parent test's t inside a subtest, so failures report against the wrong test.", "Build the fixture from the subtest's own t inside the subtest.")
				}
				for _, resource := range fn.ParallelResources {
					add("P010", "blocks-parallel", suite, test, resource.Position, "Parallel subtests capture parent resource "+resource.Object.Name()+"; the children must not call t.Parallel().", "Remove t.Parallel() from the children and create the resource separately for each child subtest.")
				}
				for _, write := range fn.SharedDBWrites {
					add("P011", "blocks-parallel", suite, test, write.Position, "Write to shared database handle "+write.Object.Name()+" is unsafe in parallel tests.", "Do not call t.Parallel(); use one transaction per test (go-txdb) or template databases.")
				}
				for _, write := range fn.SharedWrites {
					add("P001", "blocks-parallel", suite, test, write.Position, "Write to shared package variable "+write.Object.Name()+" can race with other tests.", "Move "+write.Object.Name()+" into per-test state and pass that state explicitly to helpers.")
				}
				if len(fn.MockUses) > 0 {
					add("R005", "report", suite, test, fn.MockUses[0].Position, "Use of testify/mock is left in place because mock expectations require manual conversion.", "Replace testify/mock with a per-test fake before converting this test.")
				}
				ast.Inspect(fn.Declaration.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					var obj *types.Func
					switch e := ast.Unparen(call.Fun).(type) {
					case *ast.Ident:
						obj, _ = p.TypesInfo.Uses[e].(*types.Func)
					case *ast.SelectorExpr:
						obj, _ = p.TypesInfo.Uses[e.Sel].(*types.Func)
					}
					if obj == nil {
						return true
					}
					if local, ok := functions[obj]; ok {
						visit(local)
					}
					if processCall(obj) {
						add("P002", "blocks-parallel", suite, test, p.Position(call.Pos()), obj.Name()+" changes process-wide state that is unsafe in parallel tests.", "Remove "+obj.Name()+" from this test and inject per-test configuration instead of changing process-wide state.")
					}
					return true
				})
			}
			visit(root)
		}
		for _, fn := range p.Functions {
			recv := receiver(fn.Object)
			for _, s := range r.Suites {
				if s.Package == p.Path && s.Name == recv {
					if isTestMethod(fn.Name) {
						check(fn, recv, fn.Name)
						for _, h := range p.Functions {
							if receiver(h.Object) == recv && hook(h.Name) {
								check(h, recv, fn.Name)
							}
						}
					}
				}
			}
			if recv == "" {
				for _, t := range r.Tests {
					if t.Package == p.Path && t.Position == fn.Position {
						check(fn, "", t.Name)
					}
				}
			}
		}
		// Mock types can also occur in declarations or helpers that no test
		// calls. Report those uses too: leaving them in place is intentional.
		for _, file := range p.Files {
			ast.Inspect(file, func(node ast.Node) bool {
				id, ok := node.(*ast.Ident)
				if !ok {
					return true
				}
				obj := p.TypesInfo.Uses[id]
				if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != "github.com/stretchr/testify/mock" {
					return true
				}
				suite, test := "", ""
				for _, fn := range p.Functions {
					if fn.Declaration.Pos() <= id.Pos() && id.Pos() < fn.Declaration.End() {
						test = fn.Name
						recv := receiver(fn.Object)
						for _, candidate := range r.Suites {
							if candidate.Package == p.Path && candidate.Name == recv {
								suite = recv
								break
							}
						}
						break
					}
				}
				if test == "" {
					for _, decl := range file.Decls {
						gen, ok := decl.(*ast.GenDecl)
						if !ok {
							continue
						}
						for _, spec := range gen.Specs {
							typ, ok := spec.(*ast.TypeSpec)
							if !ok || id.Pos() < typ.Pos() || id.Pos() >= typ.End() {
								continue
							}
							for _, candidate := range r.Suites {
								if candidate.Package == p.Path && candidate.Name == typ.Name.Name {
									suite = candidate.Name
									break
								}
							}
						}
					}
				}
				if !reportedMocks[key(p.Path, suite, test)] && !reportedMocks[key(p.Path, suite, "")] {
					add("R005", "report", suite, test, p.Position(id.Pos()), "Use of testify/mock is left in place because mock state and expectations require manual conversion.", "Replace testify/mock with a per-test fake before converting this construct.")
				}
				return true
			})
		}

	}
	for i := range r.Suites {
		s := &r.Suites[i]
		if unconvertible[key(s.Package, s.Name, "")] {
			s.Convertible = false
		}
		for j := range s.Tests {
			s.Tests[j].CanRunInParallel = s.Convertible && !blocked[key(s.Package, s.Name, s.Tests[j].Name)]
		}
	}
	for i := range r.Tests {
		t := &r.Tests[i]
		t.CanRunInParallel = !blocked[key(t.Package, "", t.Name)]
	}

	sort.Slice(r.Suites, func(i, j int) bool {
		a, b := r.Suites[i], r.Suites[j]
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.Name < b.Name
	})
	sort.Slice(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.Position != b.Position {
			return less(a.Position, b.Position)
		}
		if a.RuleID != b.RuleID {
			return a.RuleID < b.RuleID
		}
		if a.Suite != b.Suite {
			return a.Suite < b.Suite
		}
		if a.Test != b.Test {
			return a.Test < b.Test
		}
		return a.Reason < b.Reason
	})
	// A helper may be reached by several paths. Emit each diagnostic once per subject.
	unique := r.Findings[:0]
	for _, f := range r.Findings {
		if len(unique) == 0 || unique[len(unique)-1] != f {
			unique = append(unique, f)
		}
	}
	r.Findings = unique
	return r
}

func less(a, b model.Position) bool {
	if a.File != b.File {
		return a.File < b.File
	}
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Column < b.Column
}
func receiver(f *types.Func) string {
	s := f.Type().(*types.Signature)
	if s.Recv() == nil {
		return ""
	}
	n := typeName(s.Recv().Type())
	if n == nil {
		return ""
	}
	return n.Obj().Name()
}
func typeName(t types.Type) *types.Named {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, _ := t.(*types.Named)
	return n
}
func named(t types.Type, path, name string) bool {
	n := typeName(t)
	return n != nil && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}
func suiteType(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if named(t, "github.com/stretchr/testify/suite", "Suite") {
		return true
	}
	n := typeName(t)
	if n == nil {
		return false
	}
	st, ok := n.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Embedded() && suiteType(f.Type(), seen) {
			return true
		}
	}
	return false
}
func containsMock(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if n := typeName(t); n != nil && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "github.com/stretchr/testify/mock" {
		return true
	}
	switch t := t.(type) {
	case *types.Named:
		return containsMock(t.Underlying(), seen)
	case *types.Pointer:
		return containsMock(t.Elem(), seen)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if containsMock(t.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Slice:
		return containsMock(t.Elem(), seen)
	case *types.Array:
		return containsMock(t.Elem(), seen)
	case *types.Map:
		return containsMock(t.Key(), seen) || containsMock(t.Elem(), seen)
	}
	return false
}
func hook(name string) bool {
	switch name {
	case "SetupSuite", "TearDownSuite", "SetupTest", "TearDownTest", "BeforeTest", "AfterTest", "SetupSubTest", "TearDownSubTest":
		return true
	}
	return false
}
func isTestMethod(name string) bool { return len(name) >= 4 && name[:4] == "Test" }
func processCall(f *types.Func) bool {
	if f.Pkg() == nil {
		return false
	}
	switch f.Pkg().Path() {
	case "os":
		switch f.Name() {
		case "Setenv", "Unsetenv", "Clearenv", "Chdir":
			return true
		}
	case "testing":
		return f.Name() == "Setenv" || f.Name() == "Chdir"
	}
	return false
}
func unsafeHook(p model.PackageFacts, fn model.FunctionFacts) bool {
	sig := fn.Object.Type().(*types.Signature)
	unsafe := false
	ast.Inspect(fn.Declaration.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := p.TypesInfo.Uses[id]
		if obj == nil {
			return true
		}
		if sig.Params().Len() > 0 && obj == sig.Params().At(0) {
			unsafe = true
		}
		if v, ok := obj.(*types.Var); ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			unsafe = true
		}
		if _, ok := obj.(*types.Func); ok {
			unsafe = true
		}
		if _, ok := obj.(*types.PkgName); ok {
			unsafe = true
		}
		return true
	})
	return unsafe
}

// analyzeSuiteState follows suite helpers once per root, including recursive
// helpers, while retaining the method responsible for each access.
func analyzeSuiteState(s model.Suite, add func(string, string, string, string, model.Position, string, string)) {
	methods := map[string]model.Method{}
	for _, group := range [][]model.Method{s.Hooks, s.Tests, s.Helpers} {
		for _, m := range group {
			methods[m.Name] = m
			if intended := misspelledHook(m.Name); intended != "" {
				add("P009", "report", s.Name, "", m.Position, m.Name+" was silently skipped by testify; the intended hook is "+intended+".", "Rename "+m.Name+" to "+intended+" before converting the suite.")
			}
		}
	}
	walk := func(root model.Method, visit func(model.Method)) {
		seen := map[string]bool{}
		var follow func(model.Method)
		follow = func(m model.Method) {
			if seen[m.Name] {
				return
			}
			seen[m.Name] = true
			visit(m)
			for _, name := range m.Calls {
				if callee, ok := methods[name]; ok {
					follow(callee)
				}
			}
		}
		follow(root)
	}
	suiteWrites, hookWrites := map[string]bool{}, map[string]bool{}
	for _, h := range s.Hooks {
		walk(h, func(m model.Method) {
			for _, field := range m.Writes {
				hookWrites[field] = true
				if h.Name == "SetupSuite" {
					suiteWrites[field] = true
				}
			}
		})
	}
	writes := map[string]map[string]bool{}
	for _, t := range s.Tests {
		writes[t.Name] = map[string]bool{}
		walk(t, func(m model.Method) {
			for _, field := range m.Writes {
				writes[t.Name][field] = true
			}
		})
	}
	checkWrites := func(root model.Method, test string) {
		walk(root, func(m model.Method) {
			if m.Name == "SetupSuite" {
				return
			}
			for _, field := range m.Writes {
				if suiteWrites[field] {
					add("P004", "report", s.Name, test, m.Position, "Write to suite field "+field+" changes shared state initialized by SetupSuite.", "Initialize "+field+" separately for each test in SetupTest, or keep the SetupSuite value read-only.")
				}
			}
		})
	}
	for _, h := range s.Hooks {
		if h.Name != "SetupSuite" {
			checkWrites(h, "")
		}
	}
	for _, t := range s.Tests {
		checkWrites(t, t.Name)
		walk(t, func(m model.Method) {
			for _, field := range m.Reads {
				if hookWrites[field] || writes[t.Name][field] {
					continue
				}
				// Iterate tests in discovery order so the chosen writer is stable.
				for _, other := range s.Tests {
					if other.Name != t.Name && writes[other.Name][field] {
						add("P006", "blocks-parallel", s.Name, t.Name, m.Position, "Read of suite field "+field+" depends on side effects of "+other.Name+" and therefore on test execution order.", "Initialize "+field+" in a setup hook or in this test instead of relying on another test.")
						break
					}
				}
			}
		})
	}
}

func misspelledHook(name string) string {
	if hook(name) {
		return ""
	}
	hooks := []string{"SetupSuite", "TearDownSuite", "SetupTest", "TearDownTest", "BeforeTest", "AfterTest", "SetupSubTest", "TearDownSubTest"}
	for _, intended := range hooks {
		if strings.EqualFold(name, intended) {
			return intended
		}
	}
	for _, intended := range hooks {
		if oneLetterSlip(name, intended) {
			return intended
		}
	}
	return ""
}

func oneLetterSlip(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y)-len(x) > 1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(x) && j < len(y) {
		if x[i] == y[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if len(x) == len(y) {
			i++
		}
		j++
	}
	return edits+len(y)-j+len(x)-i == 1
}
