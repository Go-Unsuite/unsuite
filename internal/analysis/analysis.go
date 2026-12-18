package analysis

import (
	"context"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
	"golang.org/x/mod/modfile"
	goanalysis "golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// Report is the versioned analysis result. The embedded discovery descriptions
// retain their existing fields; eligibility is supplied only by analysis.
type Report struct {
	Schema   int             `json:"schema"`
	Findings []model.Finding `json:"findings"`
	Suites   []Suite         `json:"suites"`
	Tests    []Test          `json:"tests"`
	// Skipped lists matched packages left out because they do not load or
	// type-check. The CLI fills it in; analysis itself never sees them.
	Skipped []load.Skipped `json:"skipped,omitempty"`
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
	return AnalyzeWithOptions(discovered, Options{})
}

// Options controls conservative warnings for packages outside the analyzed set.
type Options struct {
	Trust []string
	// OwnOnly skips upstream checks for the exported unsuite analysis pass.
	OwnOnly bool
	// Dir is the directory external packages are resolved from, defaulting to the discovery directory.
	Dir     string
	Context context.Context
}

// AnalyzeWithOptions applies safety rules with exact package trust overrides.
func AnalyzeWithOptions(discovered *model.Report, options Options) *Report {
	r := &Report{Schema: 1, Findings: []model.Finding{}, Suites: []Suite{}, Tests: []Test{}}
	currentPackage := ""
	blocked := map[string]bool{}
	unconvertible := map[string]bool{}
	reportedMocks := map[string]bool{}
	reportedCalls := map[string]bool{}
	key := func(pkg, suite, test string) string { return pkg + "/" + suite + "/" + test }
	pathMemo := map[string]map[int]bool{}
	add := func(id, severity, suite, test string, pos model.Position, reason, fix string) {
		if id == "P001" || id == "P002" || id == "P007" || id == "P013" {
			site := key(currentPackage, suite, test) + "/" + id + "/" + pos.String()
			if reportedCalls[site] {
				return
			}
			reportedCalls[site] = true
		}

		if severity == "error" || severity == "blocks-parallel" || severity == "report" || id == "P007" {
			blocked[key(currentPackage, suite, test)] = true
			for parent := test; strings.Contains(parent, "/"); {
				parent = parent[:strings.LastIndex(parent, "/")]
				blocked[key(currentPackage, suite, parent)] = true
			}
		}
		if severity == "report" && suite != "" {
			unconvertible[key(currentPackage, suite, "")] = true
		}
		if id == "R005" {
			reportedMocks[key(currentPackage, suite, test)] = true
		}
		r.Findings = append(r.Findings, model.Finding{Package: currentPackage, RuleID: id, Severity: severity, Suite: suite, Test: test, Position: pos, Reason: reason, SuggestedFix: fix, RuleURL: "docs/rules/" + id + ".md"})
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
	graph := newCallGraph(discovered, options)
	graph.propagatePointerWrites()
	// Generated fixtures are built on these packages, and their assertions are
	// designed for concurrent tests; analysis still follows them for P001/P002.
	trusted := map[string]bool{model.AssertPath: true, model.RequirePath: true, model.SuitePath: true, model.MockPath: true}
	for _, path := range options.Trust {
		trusted[path] = true
	}
	unresolved := func(suite, test string, pos model.Position, callback string) {
		add("P007", "warning", suite, test, pos, "calls unresolved t.Run callback "+callback+" which may touch global state", "Use a statically resolvable callback and analyze its global state use.")
	}
	checkCalls := func(root model.FunctionFacts, suite, test string) {
		shared := func(fn model.FunctionFacts) {
			for _, write := range sharedWrites(fn.SharedWrites, fn.Subtests) {
				add("P012", "blocks-parallel", suite, test, write.Position, "Write to shared package variable "+write.Object.Name()+" can race with other tests.", "Move "+write.Object.Name()+" into per-test state and pass that state explicitly to helpers.")
			}
		}
		shared(root)

		for _, reached := range graph.reachable(root) {
			if reached.Callback != "" {
				unresolved(suite, test, reached.Position, reached.Callback)
				continue
			}
			obj := reached.Object
			if obj == nil || obj.Pkg() == nil {
				continue
			}
			shared(graph.functions[functionKey(obj)])
			for index := range graph.functions[functionKey(obj)].PointerWrites {
				v, ok := reached.PointerArgs[index].(*types.Var)
				if ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
					add("P012", "blocks-parallel", suite, test, reached.Position, "Write to shared package variable "+v.Name()+" can race with other tests.", "Move "+v.Name()+" into per-test state and pass that state explicitly to helpers.")
				}
			}
			path := obj.Pkg().Path()
			route := ""
			if len(reached.Helpers) > 0 {
				route = " via helper " + strings.Join(reached.Helpers, " -> ")
			}
			if processCall(obj) {
				id, fix := "P001", "Move the configuration into a parameter instead of changing the process environment."
				name := path + "." + obj.Name()
				if path == "testing" {
					name = "t." + obj.Name()
				}
				argument := ""
				if obj.Name() == "Chdir" {
					id, fix = "P002", "Pass an explicit directory parameter instead of changing the process working directory."
				} else if obj.Name() != "Clearenv" && len(reached.Expression.Args) > 0 {
					argument = argumentText(discovered, reached.Expression.Args[0])
				}
				add(id, "blocks-parallel", suite, test, reached.Position, "calls "+name+"("+argument+")"+route, fix)
			}
			if reached.Expression != nil {
				indexes := pathArgs(obj)
				if indexes == nil {
					for i := range graph.pathParams(obj, pathMemo) {
						indexes = append(indexes, i)
					}
					sort.Ints(indexes)
				}
				for _, i := range indexes {
					if i >= len(reached.Expression.Args) {
						continue
					}
					if rel := relativePath(discovered, reached.Expression.Args[i]); rel != "" {
						add("P013", "blocks-parallel", suite, test, reached.Position, "calls "+qualifiedName(obj)+" with relative path "+strconv.Quote(rel)+route+", which creates, changes or removes files in the working directory every test in the package shares.", "Build the path from t.TempDir() so each test writes its own files.")
						break
					}
				}
			}
			// Report the call that enters an unanalyzed package, not every call
			// inside it: deeper uncertainty is already folded into that entry's
			// reason, and a trusted entry covers what it calls.
			if !graph.analyzed[path] && !graph.isStandard(path) && !trusted[path] && reached.Through == "" {
				add("P007", "warning", suite, test, reached.Position, "calls package "+strconv.Quote(path)+" which was not analyzed and may touch global state"+reached.Unavailable+route, "Analyze the package or add its exact import path with --trust after checking its global state use.")
			}
		}
	}
	var checkSubtests func([]model.SubtestFacts, string, string)
	checkSubtests = func(subtests []model.SubtestFacts, suite, parent string) {
		for _, sub := range subtests {
			name := parent + "/" + sub.Name
			if sub.Unresolved != "" {
				unresolved(suite, name, sub.Position, sub.Unresolved)
			}
			checkCalls(model.FunctionFacts{Calls: sub.Calls, SharedWrites: sub.SharedWrites}, suite, name)
			checkSubtests(sub.Subtests, suite, name)
		}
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
			// A base suite of the same package with only per-test hooks and
			// helpers becomes a shared fixture that this suite's fixture embeds.
			problem := baseProblem(r.Suites, s.Package, s.Base)
			for _, field := range st.Embedded {
				if model.IsNamed(field.Type(), model.SuitePath, "Suite") {
					continue
				}
				if !suiteType(field.Type(), map[types.Type]bool{}) {
					continue
				}
				switch {
				case s.Base != "" && field.Name() == s.Base && problem == "":
				case s.Base != "" && field.Name() == s.Base:
					report("R001", p.Position(field.Pos()), "Embedded base suite "+s.Base+" is left unchanged: "+problem+".", "Move what "+s.Base+" shares into each suite that embeds it, or remove it from "+s.Base+", before converting.")
				default:
					report("R001", p.Position(field.Pos()), "Embedded custom base suite is left unchanged: only a base suite declared in this package, embedded by value and itself embedding suite.Suite, converts.", "Embed the base by value from this package, or replace it with a direct suite.Suite embedding and move its fields and methods onto this suite.")
				}
			}
			if s.Base != "" && problem == "" {
				if pos, why := baseHookCall(p, st.Name, s.Base); why != "" {
					report("R001", pos, "Embedded base suite "+s.Base+" is left unchanged: "+why+".", "Call "+s.Base+".SetupTest() only as the first statement of SetupTest and "+s.Base+".TearDownTest() only as the last statement of TearDownTest, as the base fixture's constructor runs them in that order.")
				}
			}
			for i := 0; i < st.Methods.Len(); i++ {
				sel := st.Methods.At(i)
				// SetupTest and TearDownTest from a convertible base run in its
				// fixture constructor.
				if s.Base != "" && problem == "" && len(sel.Index()) == 2 && (sel.Obj().Name() == "SetupTest" || sel.Obj().Name() == "TearDownTest") {
					continue
				}
				if model.IsHook(sel.Obj().Name()) && len(sel.Index()) > 1 {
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
					report("R003", fn.Position, fn.Name+" uses its suite-name or test-name parameter and is left unchanged.", "Remove the parameter uses from "+fn.Name+", for example by setting per-test values in each test, or use t.Name() after conversion.")
				}
			}
			if teardown && (!setup || !setupSafe || !s.Convertible) {
				report("R004", st.Position, "TearDownSuite has no matching convertible SetupSuite and is left unchanged.", "Add a directly declared SetupSuite with convertible setup and pair its resources with TearDownSuite cleanup.")
			}
			// Mocks stay in place. A mock field set per test (SetupTest or the
			// test itself) is owned by one fixture after conversion; one that
			// SetupSuite creates is shared by every test, so they stay sequential.
			if under, ok := st.Type.Underlying().(*types.Struct); ok {
				suiteWrites := map[string]bool{}
				for _, h := range s.Hooks {
					if h.Name == "SetupSuite" {
						for _, w := range h.Writes {
							suiteWrites[w] = true
						}
					}
				}
				shared, mocked := "", false
				for i := 0; i < under.NumFields(); i++ {
					field := under.Field(i)
					if !containsMock(field.Type(), map[types.Type]bool{}) {
						continue
					}
					mocked = true
					if suiteWrites[field.Name()] && shared == "" {
						shared = field.Name()
					}
				}
				switch {
				case shared != "":
					add("R005", "blocks-parallel", st.Name, "", st.Position, "Mock field "+shared+" is created once in SetupSuite, so every test shares its expectations and the tests stay sequential.", "Create the mock in SetupTest so each test owns its own mock and expectations.")
				case mocked:
					add("R005", "warning", st.Name, "", st.Position, "Use of testify/mock is left in place; each converted test builds its own mock in its fixture.", "No change needed; replace testify/mock with a per-test fake later if you want plain Go tests.")
				}
			}
			for _, entry := range s.EntryPoints {
				for _, ep := range discovered.Packages {
					if ep.Path != entry.Package {
						continue
					}
					for _, fn := range ep.Functions {
						if fn.Name == entry.Name && receiver(fn.Object) == "" && fn.Position == entry.Position {
							if extra := entryWork(fn.Declaration); extra != nil {
								report("R006", ep.Position(extra.Pos()), "Entry point "+entry.Name+" does more than run "+st.Name+"; that work would be lost when the entry point is removed.", "Move the work in "+entry.Name+" into SetupSuite/SetupTest (and teardown into TearDownSuite/TearDownTest), leaving only suite.Run(t, new("+st.Name+")).")
							}
						}
					}
				}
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
					add("P012", "blocks-parallel", suite, test, write.Position, "Write to shared package variable "+write.Object.Name()+" can race with other tests.", "Move "+write.Object.Name()+" into per-test state and pass that state explicitly to helpers.")
				}
				if len(fn.MockUses) > 0 {
					add("R005", "warning", suite, test, fn.MockUses[0].Position, "Use of testify/mock is left in place; mocks this test creates belong to it alone.", "No change needed; replace testify/mock with a per-test fake later if you want plain Go tests.")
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
					return true
				})
			}
			visit(root)
		}
		for _, fn := range p.Functions {
			recv := receiver(fn.Object)
			if isTestMethod(fn.Name) {
				for _, s := range r.Suites {
					if s.Package != p.Path || s.Name != recv {
						continue
					}
					check(fn, recv, fn.Name)
					checkCalls(fn, recv, fn.Name)
					checkSubtests(fn.Subtests, recv, fn.Name)
					for _, h := range p.Functions {
						// A base suite's hooks run around this test too.
						if (receiver(h.Object) == recv || (s.Base != "" && receiver(h.Object) == s.Base)) && model.IsHook(h.Name) {
							check(h, recv, fn.Name)
							checkCalls(h, recv, fn.Name)
						}
					}
				}
			}
			if recv == "" {
				for _, t := range r.Tests {
					if t.Package == p.Path && t.Position == fn.Position {
						check(fn, "", t.Name)
						checkCalls(fn, "", t.Name)
						checkSubtests(fn.Subtests, "", t.Name)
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
				if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != model.MockPath {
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
					add("R005", "warning", suite, test, p.Position(id.Pos()), "Use of testify/mock is left in place.", "No change needed; replace testify/mock with a per-test fake later if you want plain Go tests.")
				}
				return true
			})
		}

	}

	// P012 retains ownership of shared writes even when upstream also reports them.
	sharedWrites := map[model.Position]bool{}
	for _, finding := range r.Findings {
		if finding.RuleID == "P012" {
			sharedWrites[finding.Position] = true
		}
	}
	var index externalIndex
	for _, p := range discovered.Packages {
		if options.OwnOnly {
			break
		}
		currentPackage = p.Path
		err := runExternal(p, func(id, severity, url string, diagnostic goanalysis.Diagnostic) {
			pos := p.Position(diagnostic.Pos)
			if id == "flakylint/parallelglobal" && sharedWrites[pos] {
				return
			}
			subjects := externalSubjects(discovered, graph, &index, p, diagnostic.Pos, r.Suites)
			for _, subject := range subjects {
				currentPackage = subject.pkg
				if subject.suite == "" && subject.test == "" {
					// Uncalled helpers and package declarations have no eligibility subject.
					r.Findings = append(r.Findings, model.Finding{Package: currentPackage, RuleID: id, Severity: severity, Position: pos, Reason: diagnostic.Message, SuggestedFix: "Follow the upstream analyzer's recommendation.", RuleURL: url})
					continue
				}
				add(id, severity, subject.suite, subject.test, pos, diagnostic.Message, "Follow the upstream analyzer's recommendation.")
				r.Findings[len(r.Findings)-1].RuleURL = url
			}
		})
		if err != nil {
			add("analysis", "error", "", "", model.Position{}, "Run upstream analyzers: "+err.Error(), "Load complete typed package metadata and retry.")
		}
	}
	for i := range r.Suites {
		s := &r.Suites[i]
		if unconvertible[key(s.Package, s.Name, "")] {
			s.Convertible = false
		}
		for j := range s.Tests {
			s.Tests[j].CanRunInParallel = s.Convertible && !blocked[key(s.Package, s.Name, "")] && !blocked[key(s.Package, s.Name, s.Tests[j].Name)]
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
			return a.Position.Less(b.Position)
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
		if a.Reason != b.Reason {
			return a.Reason < b.Reason
		}
		return a.Package < b.Package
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

func receiver(f *types.Func) string {
	s := f.Type().(*types.Signature)
	if s.Recv() == nil {
		return ""
	}
	n := model.NamedOf(s.Recv().Type())
	if n == nil {
		return ""
	}
	return n.Obj().Name()
}
func suiteType(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if model.IsNamed(t, model.SuitePath, "Suite") {
		return true
	}
	n := model.NamedOf(t)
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
	if n := model.NamedOf(t); n != nil && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == model.MockPath {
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

// baseHookCall finds where derived, which embeds base, calls base's hooks
// other than as the base fixture's constructor does: s.Base.SetupTest() first
// in SetupTest and s.Base.TearDownTest() last in TearDownTest. A derived hook
// that replaces the base's without that call is reported too, since the
// constructor would run the base hook anyway.
func baseHookCall(p model.PackageFacts, derived, base string) (model.Position, string) {
	baseHas := map[string]bool{}
	for _, fn := range p.Functions {
		if receiver(fn.Object) == base {
			baseHas[fn.Name] = true
		}
	}
	// call returns the base hook stmt calls, or "".
	call := func(stmt ast.Stmt) string {
		es, ok := stmt.(*ast.ExprStmt)
		if !ok {
			return ""
		}
		c, ok := es.X.(*ast.CallExpr)
		if !ok {
			return ""
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		if field, ok := sel.X.(*ast.SelectorExpr); ok && field.Sel.Name == base && model.IsHook(sel.Sel.Name) {
			return sel.Sel.Name
		}
		return ""
	}
	for _, fn := range p.Functions {
		if receiver(fn.Object) != derived || fn.Declaration == nil || fn.Declaration.Body == nil {
			continue
		}
		list := fn.Declaration.Body.List
		var allowed ast.Stmt
		switch {
		case fn.Name == "SetupTest" && baseHas["SetupTest"]:
			if len(list) == 0 || call(list[0]) != "SetupTest" {
				return fn.Position, "SetupTest replaces " + base + ".SetupTest without calling it as its first statement"
			}
			allowed = list[0]
		case fn.Name == "TearDownTest" && baseHas["TearDownTest"]:
			if len(list) == 0 || call(list[len(list)-1]) != "TearDownTest" {
				return fn.Position, "TearDownTest replaces " + base + ".TearDownTest without calling it as its last statement"
			}
			allowed = list[len(list)-1]
		}
		var pos model.Position
		why := ""
		ast.Inspect(fn.Declaration.Body, func(n ast.Node) bool {
			if n == allowed || why != "" {
				return false
			}
			if sel, ok := n.(*ast.SelectorExpr); ok && model.IsHook(sel.Sel.Name) {
				if field, ok := sel.X.(*ast.SelectorExpr); ok && field.Sel.Name == base {
					pos, why = p.Position(sel.Pos()), fn.Name+" calls "+base+"."+sel.Sel.Name+", which the base fixture's constructor already runs"
				}
			}
			return why == ""
		})
		if why != "" {
			return pos, why
		}
	}
	return model.Position{}, ""
}

// sharedWrites returns writes, then those of subtests and their subtests.
func sharedWrites(writes []model.Reference, subtests []model.SubtestFacts) []model.Reference {
	writes = slices.Clip(writes) // append must not write into the model's array
	for _, sub := range subtests {
		writes = append(writes, sharedWrites(sub.SharedWrites, sub.Subtests)...)
	}
	return writes
}

// baseProblem says why base, the embedded base suite of a derived suite in
// pkg, cannot become a shared fixture, or returns "" when it can.
func baseProblem(suites []Suite, pkg, base string) string {
	if base == "" {
		return ""
	}
	for _, b := range suites {
		if b.Package != pkg || b.Name != base {
			continue
		}
		switch {
		case len(b.Tests) > 0:
			return "it declares tests, which testify runs for every suite embedding it"
		case len(b.EntryPoints) > 0:
			return "it is also run as a suite of its own"
		}
		for _, h := range b.Hooks {
			if h.Name != "SetupTest" && h.Name != "TearDownTest" {
				return "it declares " + h.Name + ", and only SetupTest and TearDownTest move into a shared fixture"
			}
		}
		return ""
	}
	return "it was not found"
}

func isTestMethod(name string) bool { return len(name) >= 4 && name[:4] == "Test" }

// argumentText is how a call argument is shown in a finding: a constant
// string (including a named or concatenated one), a string literal, an
// identifier, or "<dynamic>" when the value is computed.
func argumentText(discovered *model.Report, expr ast.Expr) string {
	for _, p := range discovered.Packages {
		if value := p.TypesInfo.Types[expr].Value; value != nil && value.Kind() == constant.String {
			return strconv.Quote(constant.StringVal(value))
		}
	}
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		return lit.Value
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return "<dynamic>"
}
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
	// The converted constructor serves every test, so it has no suite or
	// method name to pass. Everything else in the body is what SetupTest or
	// TearDownTest could do too, and the other rules check it the same way.
	sig := fn.Object.Type().(*types.Signature)
	unsafe := false
	ast.Inspect(fn.Declaration.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		for i := range sig.Params().Len() {
			unsafe = unsafe || p.TypesInfo.Uses[id] == sig.Params().At(i)
		}
		return !unsafe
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
	if model.IsHook(name) {
		return ""
	}
	for _, intended := range model.Hooks {
		if strings.EqualFold(name, intended) {
			return intended
		}
	}
	for _, intended := range model.Hooks {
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

// callGraph is built once for an analysis. Dependency declarations are syntax
// only: no external package is type-checked or executed.
type callGraph struct {
	functions   map[string]model.FunctionFacts
	analyzed    map[string]bool
	standard    map[string]bool
	excluded    []string
	unavailable map[string]bool
	names       map[string]string
	fallback    bool
	goroot      string
}
type reachedCall struct {
	model.CallFacts
	Helpers     []string
	Unavailable string
	Callback    string
	// Through names the outermost unanalyzed package on the route to this
	// call, so trusting it also covers everything it calls.
	Through string
}

// isStandard uses the go command's own rule: a dotless first path element and
// a directory under GOROOT/src. A memoized stat replaces listing std, which
// cost seconds per run.
func (g *callGraph) isStandard(path string) bool {
	if !g.fallback {
		std, ok := g.standard[path]
		if !ok {
			info, err := os.Stat(filepath.Join(g.goroot, "src", filepath.FromSlash(path)))
			std = !strings.Contains(strings.Split(path, "/")[0], ".") && err == nil && info.IsDir()
			g.standard[path] = std
		}
		return std
	}
	for _, prefix := range g.excluded {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return false
		}
	}
	return !strings.Contains(strings.Split(path, "/")[0], ".")
}

func newCallGraph(report *model.Report, options Options) *callGraph {
	g := &callGraph{functions: map[string]model.FunctionFacts{}, analyzed: map[string]bool{}, standard: map[string]bool{}, unavailable: map[string]bool{}, names: map[string]string{}}
	dir := options.Dir
	if dir == "" {
		dir = report.Dir
	}
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	// Disable network resolution and cgo, including for the std listing.
	env := append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "CGO_ENABLED=0", "GOTOOLCHAIN=local")
	goenv := exec.CommandContext(ctx, "go", "env", "GOROOT")
	goenv.Dir, goenv.Env = dir, env
	out, err := goenv.Output()
	g.goroot = strings.TrimSpace(string(out))
	g.fallback = err != nil || g.goroot == ""
	// The conservative fallback excludes module and replacement paths, including
	// dotless local module names. A malformed/unreadable go.mod falls back to the
	// analyzed package paths as well.
	for base := dir; base != ""; base = filepath.Dir(base) {
		data, readErr := os.ReadFile(filepath.Join(base, "go.mod"))
		if readErr == nil {
			if file, parseErr := modfile.Parse("go.mod", data, nil); parseErr == nil {
				if file.Module != nil {
					g.excluded = append(g.excluded, file.Module.Mod.Path)
				}
				for _, replacement := range file.Replace {
					g.excluded = append(g.excluded, replacement.Old.Path)
				}
			}
			break
		}
		if filepath.Dir(base) == base {
			break
		}
	}
	for _, p := range report.Packages {
		g.analyzed[p.Path] = true
		g.excluded = append(g.excluded, p.Path)
		for _, fn := range p.Functions {
			g.functions[functionKey(fn.Object)] = fn
		}
	}
	// Collect the external roots actually called by analyzed declarations. The
	// typed import graph supplies their transitive import paths, allowing one
	// syntax load for this run and no further loads while following calls.
	paths := map[string]bool{}
	seen := map[string]bool{}
	var imports func(*types.Package)
	imports = func(p *types.Package) {
		if p == nil || seen[p.Path()] || g.isStandard(p.Path()) {
			return
		}
		seen[p.Path()] = true
		g.names[p.Path()] = p.Name()
		if !g.analyzed[p.Path()] {
			paths[p.Path()] = true
		}
		for _, imp := range p.Imports() {
			imports(imp)
		}
	}
	visited := map[string]bool{}
	var calls func([]model.CallFacts, []model.SubtestFacts)
	calls = func(entries []model.CallFacts, subs []model.SubtestFacts) {
		for _, call := range entries {
			if call.Object != nil && call.Object.Pkg() != nil && !g.analyzed[call.Object.Pkg().Path()] {
				imports(call.Object.Pkg())
			} else if call.Object != nil && !visited[functionKey(call.Object)] {
				visited[functionKey(call.Object)] = true
				fn := g.functions[functionKey(call.Object)]
				calls(fn.Calls, fn.Subtests)
			}
		}
		for _, sub := range subs {
			calls(sub.Calls, sub.Subtests)
		}
	}
	for _, p := range report.Packages {
		for _, fn := range p.Functions {
			if isTestMethod(fn.Name) || model.IsHook(fn.Name) {
				calls(fn.Calls, fn.Subtests)
			}
		}
	}
	patterns := make([]string, 0, len(paths))
	for path := range paths {
		patterns = append(patterns, path)
		g.unavailable[path] = true
	}
	sort.Strings(patterns)
	if len(patterns) == 0 {
		return g
	}
	loaded, loadErr := packages.Load(&packages.Config{Context: ctx, Dir: dir, Env: env, Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax}, patterns...)
	if loadErr != nil {
		return g
	} // Each affected call reports the unavailable source as P007.
	for _, p := range loaded {
		if len(p.Errors) != 0 || len(p.Syntax) == 0 {
			continue
		}
		g.unavailable[p.PkgPath] = false
		g.addDependency(p, dir)
	}
	return g
}

func (g *callGraph) addDependency(p *packages.Package, dir string) {
	pkg := types.NewPackage(p.PkgPath, p.Name)
	// Syntax can resolve package functions, receiver methods with a named
	// receiver, and testing.T process calls. Everything else remains uncertain.
	for _, file := range p.Syntax {
		imports := map[string]string{}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			} // Invalid syntax is already a package load error.
			name := g.names[path]
			if name == "" {
				// ponytail: last element, skipping a /vN major-version suffix
				// (math/rand/v2 is rand); std names follow this convention.
				parts := strings.Split(path, "/")
				name = parts[len(parts)-1]
				if len(parts) > 1 && len(name) > 1 && name[0] == 'v' && strings.Trim(name[1:], "0123456789") == "" {
					name = parts[len(parts)-2]
				}
			}
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = path
		}
		position := func(at token.Pos) model.Position {
			pos := p.Fset.Position(at)
			name, err := filepath.Rel(dir, pos.Filename)
			if err != nil {
				name = pos.Filename
			}
			return model.Position{File: filepath.ToSlash(name), Line: pos.Line, Column: pos.Column}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			signature := types.NewSignatureType(nil, nil, nil, nil, nil, false)
			receivers := map[string]string{}
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				field := fn.Recv.List[0]
				typ := field.Type
				pointer := false
				if star, ok := typ.(*ast.StarExpr); ok {
					typ = star.X
					pointer = true
				}
				if id, ok := typ.(*ast.Ident); ok {
					named := types.NewNamed(types.NewTypeName(token.NoPos, pkg, id.Name, nil), types.NewStruct(nil, nil), nil)
					var recvType types.Type = named
					if pointer {
						recvType = types.NewPointer(named)
					}
					signature = types.NewSignatureType(types.NewVar(token.NoPos, pkg, "", recvType), nil, nil, nil, nil, false)
					for _, name := range field.Names {
						receivers[name.Name] = id.Name
					}
				}
			}
			obj := types.NewFunc(fn.Pos(), pkg, fn.Name.Name, signature)
			facts := model.FunctionFacts{Name: fn.Name.Name, Object: obj, Declaration: fn, Position: position(fn.Pos())}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				var target *types.Func
				fun := ast.Unparen(call.Fun)
				for {
					if indexed, ok := fun.(*ast.IndexExpr); ok {
						fun = ast.Unparen(indexed.X)
						continue
					}
					if indexed, ok := fun.(*ast.IndexListExpr); ok {
						fun = ast.Unparen(indexed.X)
						continue
					}
					break
				}
				switch e := fun.(type) {
				case *ast.Ident:
					// Builtins and conversions cannot call package code. Other identifiers
					// resolve to a local declaration if one exists; uncertainty is checked
					// after every declaration has been indexed.
					if types.Universe.Lookup(e.Name) == nil {
						target = types.NewFunc(e.Pos(), pkg, e.Name, types.NewSignatureType(nil, nil, nil, nil, nil, false))
					}
				case *ast.SelectorExpr:
					if id, ok := e.X.(*ast.Ident); ok {
						if path := imports[id.Name]; path != "" {
							target = types.NewFunc(e.Pos(), types.NewPackage(path, id.Name), e.Sel.Name, types.NewSignatureType(nil, nil, nil, nil, nil, false))
						} else if recv := receivers[id.Name]; recv != "" {
							named := types.NewNamed(types.NewTypeName(token.NoPos, pkg, recv, nil), types.NewStruct(nil, nil), nil)
							sig := types.NewSignatureType(types.NewVar(token.NoPos, pkg, "", types.NewPointer(named)), nil, nil, nil, nil, false)
							target = types.NewFunc(e.Pos(), pkg, e.Sel.Name, sig)
						} else {
							// Explicit *testing.T parameters can be resolved without types.
							if fn.Type.Params != nil {
								for _, field := range fn.Type.Params.List {
									for _, name := range field.Names {
										if name.Name != id.Name {
											continue
										}
										if star, ok := field.Type.(*ast.StarExpr); ok {
											if sel, ok := star.X.(*ast.SelectorExpr); ok {
												if alias, ok := sel.X.(*ast.Ident); ok && imports[alias.Name] == "testing" && sel.Sel.Name == "T" {
													target = types.NewFunc(e.Pos(), types.NewPackage("testing", "testing"), e.Sel.Name, types.NewSignatureType(nil, nil, nil, nil, nil, false))
												}
											}
										}
									}
								}
							}
						}
					}
				}
				// A conversion to a declared type is safe; unknown function values and
				// method receivers are kept as unresolved calls for conservative warnings.
				if id, ok := fun.(*ast.Ident); ok && target != nil {
					for _, declaration := range file.Decls {
						if gen, ok := declaration.(*ast.GenDecl); ok {
							for _, spec := range gen.Specs {
								if typ, ok := spec.(*ast.TypeSpec); ok && typ.Name.Name == id.Name {
									return true
								}
							}
						}
					}
				}
				facts.Calls = append(facts.Calls, model.CallFacts{Object: target, Expression: call, Position: position(call.Pos())})
				return true
			})
			g.functions[functionKey(obj)] = facts
		}
	}
}

func (g *callGraph) reachable(root model.FunctionFacts) []reachedCall {
	seen := map[string]bool{}
	if root.Object != nil {
		seen[functionKey(root.Object)] = true
	}
	var result []reachedCall
	var visit func([]model.CallFacts, []string, *reachedCall)
	var subcalls func([]model.SubtestFacts, []string, *reachedCall)
	through := func(origin *reachedCall) string {
		if origin == nil {
			return ""
		}
		if origin.Through != "" {
			return origin.Through
		}
		return origin.Object.Pkg().Path()
	}
	subcalls = func(subs []model.SubtestFacts, helpers []string, origin *reachedCall) {
		for _, sub := range subs {
			if sub.Unresolved != "" {
				if origin != nil {
					origin.Unavailable = "; its callback could not be resolved"
				} else {
					result = append(result, reachedCall{CallFacts: model.CallFacts{Position: sub.Position}, Callback: sub.Unresolved})
				}
			}
			visit(sub.Calls, helpers, origin)
			subcalls(sub.Subtests, helpers, origin)
		}
	}
	visit = func(calls []model.CallFacts, helpers []string, origin *reachedCall) {
		for _, call := range calls {
			reached := reachedCall{CallFacts: call, Helpers: append([]string(nil), helpers...), Through: through(origin)}
			if call.Object == nil || call.Object.Pkg() == nil {
				if origin != nil {
					origin.Unavailable = "; its calls could not be resolved from source"
				}
				continue
			}
			path := call.Object.Pkg().Path()
			if g.unavailable[path] {
				reached.Unavailable = "; its source could not be read"
			}
			fn, found := g.functions[functionKey(call.Object)]
			if !found && !g.isStandard(path) && !g.analyzed[path] && !g.unavailable[path] {
				reached.Unavailable = "; its calls could not be resolved from source"
			}
			// Keep a stable pointer while recursion records syntax uncertainty.
			entry := &reached
			nextOrigin := origin
			if !g.analyzed[path] && !g.isStandard(path) {
				nextOrigin = entry
			}
			if found && !seen[functionKey(call.Object)] {
				seen[functionKey(call.Object)] = true
				route := append(append([]string(nil), helpers...), fn.Name)
				visit(fn.Calls, route, nextOrigin)
				subcalls(fn.Subtests, route, nextOrigin)
			}
			result = append(result, *entry)
		}
	}
	visit(root.Calls, nil, nil)
	return result
}

// Receiver pointer spelling does not distinguish methods in a Go method set.
func functionKey(fn *types.Func) string {
	if fn == nil || fn.Pkg() == nil {
		return ""
	}
	key := fn.Pkg().Path() + "."
	if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
		if named := model.NamedOf(sig.Recv().Type()); named != nil {
			key += named.Obj().Name() + "."
		}
	}
	return key + fn.Name()
}

// entryWork returns the first statement of a suite entry point other than
// suite.Run(t, new(S)), suite.Run(t, &S{}) and t.Parallel(), or nil when the
// entry point only runs the suite.
func entryWork(decl *ast.FuncDecl) ast.Node {
	for _, stmt := range decl.Body.List {
		e, ok := stmt.(*ast.ExprStmt)
		if !ok {
			return stmt
		}
		call, ok := e.X.(*ast.CallExpr)
		if !ok {
			return stmt
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return stmt
		}
		switch {
		case sel.Sel.Name == "Parallel" && len(call.Args) == 0:
		case sel.Sel.Name == "Run" && len(call.Args) == 2:
			switch arg := call.Args[1].(type) {
			case *ast.CallExpr: // new(S)
				if id, ok := arg.Fun.(*ast.Ident); !ok || id.Name != "new" {
					return arg
				}
			case *ast.UnaryExpr: // &S{}
				if lit, ok := arg.X.(*ast.CompositeLit); !ok || len(lit.Elts) > 0 {
					return arg
				}
			default:
				return arg
			}
		default:
			return stmt
		}
	}
	return nil
}

// fileWriters maps os functions that create, change or remove files to their
// path arguments.
var fileWriters = map[string][]int{
	"Chmod": {0}, "Chtimes": {0}, "CopyFS": {0}, "Create": {0}, "Link": {1},
	"Mkdir": {0}, "MkdirAll": {0}, "OpenFile": {0}, "Remove": {0},
	"RemoveAll": {0}, "Rename": {0, 1}, "Symlink": {1}, "Truncate": {0},
	"WriteFile": {0},
}

// pathArgs returns the path arguments of an os function in fileWriters.
func pathArgs(obj *types.Func) []int {
	if obj.Pkg() == nil || (obj.Pkg().Path() != "os" && obj.Pkg().Path() != "io/ioutil") || obj.Type().(*types.Signature).Recv() != nil {
		return nil
	}
	return fileWriters[obj.Name()]
}

// pathParams returns the parameters of an analyzed function that end up,
// directly or through filepath.Join, concatenation or other analyzed calls, as
// the path of a file write. A cycle counts as no parameters.
func (g *callGraph) pathParams(obj *types.Func, memo map[string]map[int]bool) map[int]bool {
	key := functionKey(obj)
	if result, ok := memo[key]; ok {
		return result
	}
	memo[key] = map[int]bool{}
	fn, ok := g.functions[key]
	if !ok || fn.Declaration == nil || fn.Declaration.Type.Params == nil {
		return memo[key]
	}
	var params []string
	for _, field := range fn.Declaration.Type.Params.List {
		for _, name := range field.Names {
			params = append(params, name.Name)
		}
	}
	result := map[int]bool{}
	for _, call := range fn.Calls {
		if call.Object == nil || call.Expression == nil {
			continue
		}
		indexes := pathArgs(call.Object)
		if indexes == nil {
			for i := range g.pathParams(call.Object, memo) {
				indexes = append(indexes, i)
			}
		}
		for _, i := range indexes {
			if i >= len(call.Expression.Args) {
				continue
			}
			for p, name := range params {
				if name != "_" && leads(call.Expression.Args[i], name) {
					result[p] = true
				}
			}
		}
	}
	memo[key] = result
	return result
}

// leads reports whether the parameter name starts the path expr: expr is the
// parameter, or a filepath.Join, path.Join or + whose first part it leads. A
// name joined under another directory does not decide where the file goes.
func leads(expr ast.Expr, name string) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == name
	case *ast.ParenExpr:
		return leads(e.X, name)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && leads(e.X, name)
	case *ast.CallExpr:
		return isJoin(e) && leads(e.Args[0], name)
	}
	return false
}

func isJoin(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Join" || len(call.Args) == 0 {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && (pkg.Name == "filepath" || pkg.Name == "path")
}

// relativePath returns expr's value when it is a constant relative path, or
// the first element of a filepath.Join or path.Join of one; otherwise "".
// varPath follows a package-level variable, such as goravel's
// support.EnvFilePath = ".env", to its initializer when the declaring package
// was loaded from source.
// ponytail: trusts the initializer; a later reassignment to an absolute path
// still reports, which is rare for path variables.
func varPath(discovered *model.Report, p model.PackageFacts, expr ast.Expr) string {
	id, ok := expr.(*ast.Ident)
	if sel, isSel := expr.(*ast.SelectorExpr); isSel {
		id, ok = sel.Sel, true
	}
	if !ok {
		return ""
	}
	v, ok := p.TypesInfo.Uses[id].(*types.Var)
	if !ok || v.Pkg() == nil || v.Parent() != v.Pkg().Scope() {
		return ""
	}
	for _, q := range discovered.Packages {
		if q.Types == nil || q.Types.Path() != v.Pkg().Path() {
			continue
		}
		for _, init := range q.TypesInfo.InitOrder {
			if len(init.Lhs) == 1 && init.Lhs[0] == v {
				return relativePath(discovered, init.Rhs)
			}
		}
	}
	return ""
}

func relativePath(discovered *model.Report, expr ast.Expr) string {
	if call, ok := expr.(*ast.CallExpr); ok && isJoin(call) {
		expr = call.Args[0]
	}
	for _, p := range discovered.Packages {
		if tv, ok := p.TypesInfo.Types[expr]; ok {
			if tv.Value == nil {
				return varPath(discovered, p, expr)
			}
			if tv.Value.Kind() != constant.String {
				return ""
			}
			v := constant.StringVal(tv.Value)
			if v == "" || v == "." || filepath.IsAbs(v) || strings.HasPrefix(v, "/") {
				return ""
			}
			return v
		}
	}
	return ""
}

// qualifiedName names a standard-library function with its package, as in
// os.WriteFile, and a project function by its name alone.
func qualifiedName(obj *types.Func) string {
	if obj.Pkg() != nil && !strings.Contains(strings.Split(obj.Pkg().Path(), "/")[0], ".") {
		return obj.Pkg().Name() + "." + obj.Name()
	}
	return obj.Name()
}

// Propagate pointer effects to callers until recursive helper summaries stabilize.
func (g *callGraph) propagatePointerWrites() {
	changed := true
	for changed {
		changed = false
		for key, fn := range g.functions {
			if fn.PointerWrites == nil {
				fn.PointerWrites = map[int]bool{}
			}
			var visit func([]model.CallFacts, []model.SubtestFacts)
			visit = func(calls []model.CallFacts, subs []model.SubtestFacts) {
				for _, call := range calls {
					for index := range g.functions[functionKey(call.Object)].PointerWrites {
						if arg := call.PointerArgs[index]; arg != nil {
							if param, ok := model.PointerParameter(fn.Object, arg); ok && !fn.PointerWrites[param] {
								fn.PointerWrites[param] = true
								changed = true
							}
						}
					}
				}
				for _, sub := range subs {
					visit(sub.Calls, sub.Subtests)
				}
			}
			visit(fn.Calls, fn.Subtests)
			g.functions[key] = fn
		}
	}
}
