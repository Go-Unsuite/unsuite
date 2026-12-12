package plan

import (
	"encoding/json"
	"errors"
	"go/ast"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/model"
)

// SchemaVersion identifies the rewrite plan JSON schema.
const SchemaVersion = 1

// Report describes source changes without modifying source files.
// Files and their contents are ordered deterministically by Build.
type Report struct {
	Schema int    `json:"schema"`
	Files  []File `json:"files"`
}

// File groups plans by original source file and package. Unlisted declarations
// stay in place; converting a suite moves only that suite's declarations.
type File struct {
	Package string  `json:"package"`
	Path    string  `json:"path"`
	Suites  []Suite `json:"suites"`
	Tests   []Test  `json:"tests"`
}

// Suite describes either a conversion or an unchanged suite with reasons.
// Conversion is nil for unchanged suites, including naming collisions.
type Suite struct {
	Name     string         `json:"name"`
	Position model.Position `json:"position"`
	// Base names the embedded base suite of a derived suite. A base converts
	// only together with every suite embedding it.
	Base       string      `json:"base,omitempty"`
	Action     Action      `json:"action"`
	Reasons    []Reason    `json:"reasons"`
	Conversion *Conversion `json:"conversion,omitempty"`
}

// Action identifies the disposition of a suite.
type Action string

const (
	Convert   Action = "convert"
	Unchanged Action = "unchanged"
)

// Reason retains an analysis finding or describes a planning collision.
// Finding is nil for reasons originating in planning.
type Reason struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Finding *model.Finding `json:"finding,omitempty"`
}

// Conversion describes declarations moved into a suite's new test file.
// NewFile is relative to the same root as model.Position.File.
// EntryPoints identifies suite runners to remove from their original files.
type Conversion struct {
	NewFile         string         `json:"new_file"`
	RewriteOriginal bool           `json:"rewrite_original,omitempty"`
	Fixture         Fixture        `json:"fixture"`
	Hooks           []Hook         `json:"hooks"`
	Helpers         []model.Method `json:"helpers"`
	Tests           []SuiteTest    `json:"tests"`
	EntryPoints     []model.Test   `json:"entry_points"`
	// SuiteSetupPerTest explains why SetupSuite (and TearDownSuite) run for
	// every test instead of once; empty when they run once or are absent.
	SuiteSetupPerTest string `json:"suite_setup_per_test,omitempty"`
}

// Fixture describes per-test state and its constructor. Fields excludes the
// embedded testify suite.Suite; Helpers become methods on this fixture.
type Fixture struct {
	Type        string        `json:"type"`
	Constructor string        `json:"constructor"`
	Fields      []model.Field `json:"fields"`
	// Shared names the package variable holding the fixture SetupSuite builds
	// once; each test's fixture starts as a copy of it. Empty when SetupSuite
	// is absent or runs per test.
	Shared string `json:"shared,omitempty"`
	// Base is the shared fixture a derived suite's fixture embeds, built
	// from the base suite it embedded; nil for other suites.
	Base *BaseFixture `json:"base,omitempty"`
}

// BaseFixture names the fixture a base suite becomes. Its constructor runs
// the base's SetupTest and registers its TearDownTest, and its helpers stay
// methods on it, reachable from each derived fixture through embedding.
type BaseFixture struct {
	Suite       string `json:"suite"`
	Type        string `json:"type"`
	Constructor string `json:"constructor"`
}

// Hook maps an original lifecycle method to its destination in the new tests.
type Hook struct {
	Method model.Method `json:"method"`
	Target HookTarget   `json:"target"`
}

// HookTarget names the lifecycle destination of a hook.
type HookTarget string

const (
	FixtureConstructor HookTarget = "fixture_constructor"
	Cleanup            HookTarget = "t.Cleanup"
	// SuiteOnce runs SetupSuite once, under the first test's t, into the
	// fixture named by Fixture.Shared.
	SuiteOnce HookTarget = "suite_once"
	// TestMain runs TearDownSuite once after all tests, in a generated TestMain.
	TestMain HookTarget = "test_main"
	// Subtest keeps SetupSubTest or TearDownSubTest as a fixture method that
	// each converted s.Run subtest calls, as testify does.
	SubtestHook HookTarget = "subtest"
)

// SuiteTest describes a suite method rewritten as a top-level test.
// Parallel is true only when the test has no blockers.
type SuiteTest struct {
	Method   model.Method `json:"method"`
	Name     string       `json:"name"`
	Parallel bool         `json:"parallel"`
}

// Test describes whether to insert t.Parallel in an ordinary test, which stays
// in its original file. Parallel is false whenever there is any blocker.
type Test struct {
	Name     string         `json:"name"`
	Position model.Position `json:"position"`
	Parallel bool           `json:"parallel"`
	Subtests []Subtest      `json:"subtests"`
}

// Subtest describes whether to insert t.Parallel in a direct t.Run subtest of
// an ordinary test, identified by the t.Run call's position. Parallel requires
// a parallel parent and no hazard; Reason explains a false Parallel.
// ponytail: direct subtests only (table tests); nested t.Run stays as is.
type Subtest struct {
	Name     string         `json:"name"`
	Position model.Position `json:"position"`
	Parallel bool           `json:"parallel"`
	Reason   string         `json:"reason"`
}

// Build produces a deterministic rewrite plan from discovery and analysis.
// Inputs are read-only. The returned report can be encoded with encoding/json.
func Build(discovered *model.Report, analyzed *analysis.Report) (*Report, error) {
	if discovered == nil || analyzed == nil {
		return nil, errors.New("build rewrite plan: discovery and analysis are required")
	}
	report := &Report{Schema: SchemaVersion, Files: []File{}}
	type identity struct {
		pkg, name string
		pos       model.Position
	}
	suites := map[identity]model.Suite{}
	eligibility := map[identity]analysis.Suite{}
	for _, s := range discovered.Suites {
		suites[identity{s.Package, s.Name, s.Position}] = s
	}
	for _, s := range analyzed.Suites {
		id := identity{s.Package, s.Name, s.Position}
		eligibility[id] = s
		if _, ok := suites[id]; !ok {
			suites[id] = s.Suite
		}
	}
	type fileKey struct{ pkg, file string }
	files := map[fileKey]*File{}
	fileFor := func(pkg, filename string) *File {
		key := fileKey{pkg, filename}
		if files[key] == nil {
			files[key] = &File{Package: pkg, Path: filename, Suites: []Suite{}, Tests: []Test{}}
		}
		return files[key]
	}
	// Existing declarations and files must not be overwritten. Package facts
	// include names beyond ordinary tests (types, variables and functions).
	existing := map[string]bool{}
	for _, p := range discovered.Packages {
		for _, file := range p.Files {
			filename := p.Position(file.Pos()).File
			existing[path.Dir(filename)+":file:"+filename] = true
			if p.Types != nil {
				for _, name := range p.Types.Scope().Names() {
					existing[path.Dir(filename)+":symbol:"+name] = true
				}
			}
		}
	}
	for _, s := range suites {
		existing[path.Dir(s.Position.File)+":file:"+s.Position.File] = true
		existing[path.Dir(s.Position.File)+":symbol:"+s.Name] = true
	}
	for _, t := range discovered.Tests {
		existing[path.Dir(t.Position.File)+":file:"+t.Position.File] = true
		existing[path.Dir(t.Position.File)+":symbol:"+t.Name] = true
	}
	// SetupSuite runs once per package when its body allows it. A paired
	// TearDownSuite then moves to TestMain, which a test binary has at most
	// one of, so the first eligible suite in a directory gets it.
	type lifecycle struct {
		once, testMain bool
		reason         string
	}
	lifecycles := map[identity]lifecycle{}
	testMainOwner := map[string]identity{}
	ids := make([]identity, 0, len(suites))
	for id := range suites {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].pos.Less(ids[j].pos) })
	for _, id := range ids {
		s := suites[id]
		hooks := map[string]bool{}
		for _, h := range s.Hooks {
			hooks[h.Name] = true
		}
		if !hooks["SetupSuite"] {
			continue
		}
		l := lifecycle{reason: suiteHookHazard(discovered, s, method(discovered, s, "SetupSuite"), false, map[*ast.FuncDecl]bool{})}
		if l.reason == "" && s.Base != "" {
			// A shared copy cannot hold the base fixture, which is per test.
			l.reason = "its fixture embeds the base fixture of " + s.Base + ", which each test builds for itself"
		}
		if l.reason == "" && hooks["TearDownSuite"] {
			dir := path.Dir(s.Position.File)
			_, taken := testMainOwner[dir]
			switch l.reason = suiteHookHazard(discovered, s, method(discovered, s, "TearDownSuite"), true, map[*ast.FuncDecl]bool{}); {
			case l.reason != "":
			case existing[dir+":symbol:TestMain"]:
				l.reason = "the package already declares TestMain, where TearDownSuite would go"
			case taken:
				l.reason = "another suite in this package already moves its TearDownSuite to TestMain"
			default:
				testMainOwner[dir] = id
				l.testMain = true
			}
		}
		l.once = l.reason == ""
		lifecycles[id] = l
	}
	// Reserve all generated names before deciding which suites can convert.
	names := map[string][]identity{}
	conversions := map[identity]*Conversion{}
	for id, s := range suites {
		c := conversion(s)
		if l, ok := lifecycles[id]; ok {
			c.SuiteSetupPerTest = l.reason
			if l.once {
				c.Fixture.Shared = strings.TrimSuffix(c.Fixture.Type, "Fixture") + "Shared"
				for i := range c.Hooks {
					switch c.Hooks[i].Method.Name {
					case "SetupSuite":
						c.Hooks[i].Target = SuiteOnce
					case "TearDownSuite":
						c.Hooks[i].Target = TestMain
					}
				}
			}
		}
		conversions[id] = c
		reserved := []string{"file:" + c.NewFile, "symbol:" + c.Fixture.Type, "symbol:" + c.Fixture.Constructor}
		if c.Fixture.Shared != "" {
			reserved = append(reserved, "symbol:"+c.Fixture.Shared)
		}
		for _, t := range c.Tests {
			reserved = append(reserved, "symbol:"+t.Name)
		}
		for _, name := range reserved {
			key := path.Dir(s.Position.File) + ":" + name
			names[key] = append(names[key], id)
		}
	}
	collisions := map[identity]bool{}
	for key, owners := range names {
		if !existing[key] {
			continue
		}
		for _, id := range owners {
			// Moving to the original path is an in-place suite rewrite.
			if key != path.Dir(id.pos.File)+":file:"+id.pos.File {
				collisions[id] = true
			}
		}
	}
	for _, owners := range names {
		if len(owners) > 1 {
			for _, id := range owners {
				collisions[id] = true
			}
		}
	}
	// Files map to every package (test variants included) that compiles them.
	filePackages := map[string][]string{}
	for _, p := range discovered.Packages {
		for _, file := range p.Files {
			name := p.Position(file.Pos()).File
			filePackages[name] = append(filePackages[name], p.Path)
		}
	}
	for id, s := range suites {
		result := Suite{Name: s.Name, Position: s.Position, Base: s.Base, Action: Convert, Reasons: []Reason{}}
		a, known := eligibility[id]
		for _, f := range analyzed.Findings {
			if suiteFinding(discovered, filePackages, s, f) && f.Severity == "report" {
				finding := f
				result.Reasons = append(result.Reasons, Reason{Code: f.RuleID, Message: f.Reason, Finding: &finding})
			}
		}
		if !known || (!a.Convertible && len(result.Reasons) == 0) {
			result.Reasons = append(result.Reasons, Reason{Code: "analysis", Message: "Suite has no convertible analysis result."})
		}
		if collisions[id] {
			result.Reasons = append(result.Reasons, Reason{Code: "collision", Message: "Generated file, fixture or test name collision with another suite or existing declaration in the directory."})
		}
		sortJSON(result.Reasons)
		if len(result.Reasons) > 0 {
			result.Action = Unchanged
		} else {
			c := conversions[id]
			for i := range c.Tests {
				for _, m := range a.Tests {
					if m.Name == c.Tests[i].Method.Name && m.Position == c.Tests[i].Method.Position {
						c.Tests[i].Parallel = m.CanRunInParallel
					}
				}
				if blocked(analyzed.Findings, func(f model.Finding) bool { return suiteFinding(discovered, filePackages, s, f) }, c.Tests[i].Method.Name) {
					c.Tests[i].Parallel = false
				}
			}
			result.Conversion = c
		}
		f := fileFor(s.Package, s.Position.File)
		f.Suites = append(f.Suites, result)
	}
	for _, t := range discovered.Tests {
		parallel := false
		for _, a := range analyzed.Tests {
			if a.Package == t.Package && a.Name == t.Name && a.Position == t.Position {
				parallel = a.CanRunInParallel
			}
		}
		if blocked(analyzed.Findings, func(f model.Finding) bool { return f.Suite == "" && f.Position.File == t.Position.File }, t.Name) {
			parallel = false
		}
		subtests := []Subtest{}
		for _, p := range discovered.Packages {
			for _, fn := range p.Functions {
				if p.Path != t.Package || fn.Name != t.Name || fn.Position != t.Position {
					continue
				}
				for _, sub := range fn.Subtests {
					reason := sub.ParallelHazard
					if reason == "" && !parallel {
						reason = "the parent test is not eligible for t.Parallel()"
					}
					subtests = append(subtests, Subtest{Name: sub.Name, Position: sub.Position, Parallel: reason == "", Reason: reason})
				}
			}
		}
		f := fileFor(t.Package, t.Position.File)
		f.Tests = append(f.Tests, Test{Name: t.Name, Position: t.Position, Parallel: parallel, Subtests: subtests})
	}
	for _, f := range files {
		sortJSON(f.Suites)
		sortJSON(f.Tests)
		report.Files = append(report.Files, *f)
	}
	sort.Slice(report.Files, func(i, j int) bool {
		a, b := report.Files[i], report.Files[j]
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.Path < b.Path
	})
	pairBases(report.Files)
	return report, nil
}

// sortJSON orders copied plan slices by their complete serialized value.
func sortJSON[T any](values []T) {
	sort.Slice(values, func(i, j int) bool {
		// Plan values contain only JSON-encodable model data.
		a, _ := json.Marshal(values[i])
		b, _ := json.Marshal(values[j])
		return string(a) < string(b)
	})
}

// suiteStem drops a final Suite, then a final Test, keeping the name when
// nothing would be left: ApplicationTestSuite becomes Application.
func suiteStem(name string) string {
	stem := name
	for _, suffix := range []string{"Suite", "Test"} {
		if trimmed := strings.TrimSuffix(stem, suffix); trimmed != "" {
			stem = trimmed
		}
	}
	return stem
}

// lowerInitial lowercases a leading word or acronym: HTTPClient becomes
// httpClient and Rewards becomes rewards.
func lowerInitial(name string) string {
	r := []rune(name)
	for i := range r {
		if !unicode.IsUpper(r[i]) || (i > 0 && i+1 < len(r) && unicode.IsLower(r[i+1])) {
			break
		}
		r[i] = unicode.ToLower(r[i])
	}
	return string(r)
}

// pairBases leaves a base suite and every suite embedding it unchanged when
// any of them is: their fixtures share the base fixture's type.
func pairBases(files []File) {
	type key struct{ pkg, name string }
	all := map[key]*Suite{}
	for i := range files {
		for j := range files[i].Suites {
			all[key{files[i].Package, files[i].Suites[j].Name}] = &files[i].Suites[j]
		}
	}
	keep := func(s *Suite, message string) bool {
		if s.Action == Unchanged {
			return false
		}
		s.Action, s.Conversion = Unchanged, nil
		s.Reasons = append(s.Reasons, Reason{Code: "base", Message: message})
		return true
	}
	for changed := true; changed; {
		changed = false
		for i := range files {
			for j := range files[i].Suites {
				s := &files[i].Suites[j]
				base := all[key{files[i].Package, s.Base}]
				if s.Base == "" || base == nil {
					continue
				}
				switch {
				case s.Action == Unchanged:
					if keep(base, s.Name+", which embeds it, stays unchanged.") {
						changed = true
					}
				case base.Action == Unchanged:
					if keep(s, "Its base suite "+s.Base+" stays unchanged.") {
						changed = true
					}
				}
			}
		}
	}
}

// snake turns ProviderRepository into provider_repository and HTTPClient
// into http_client, the usual Go file naming.
func snake(name string) string {
	r := []rune(name)
	var b strings.Builder
	for i, c := range r {
		if i > 0 && unicode.IsUpper(c) && (!unicode.IsUpper(r[i-1]) || (i+1 < len(r) && unicode.IsLower(r[i+1]))) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(c))
	}
	return b.String()
}

func conversion(s model.Suite) *Conversion {
	stem := suiteStem(s.Name)
	fixture := lowerInitial(stem) + "Fixture"
	c := &Conversion{
		NewFile: path.Join(path.Dir(s.Position.File), snake(stem)+"_test.go"),
		Fixture: Fixture{Type: fixture, Constructor: "new" + capitalized(stem) + "Fixture", Fields: []model.Field{}},
		Hooks:   []Hook{}, Helpers: append([]model.Method{}, s.Helpers...), Tests: []SuiteTest{}, EntryPoints: append([]model.Test{}, s.EntryPoints...),
	}
	c.RewriteOriginal = c.NewFile == s.Position.File
	if s.Base != "" {
		b := conversion(model.Suite{Name: s.Base})
		c.Fixture.Base = &BaseFixture{Suite: s.Base, Type: b.Fixture.Type, Constructor: b.Fixture.Constructor}
	}
	for _, field := range s.Fields {
		// Discovery includes the embedded testify base, or the embedded base
		// suite; the fixture replaces it.
		if (field.Name == "Suite" && field.Type == "suite.Suite") || (s.Base != "" && field.Name == s.Base) {
			continue
		}
		c.Fixture.Fields = append(c.Fixture.Fields, field)
	}
	for _, h := range s.Hooks {
		target := FixtureConstructor
		switch {
		case h.Name == "SetupSubTest" || h.Name == "TearDownSubTest":
			target = SubtestHook
		case strings.HasPrefix(h.Name, "TearDown") || h.Name == "AfterTest":
			target = Cleanup
		}
		c.Hooks = append(c.Hooks, Hook{Method: h, Target: target})
	}
	for _, m := range s.Tests {
		c.Tests = append(c.Tests, SuiteTest{Method: m, Name: "Test" + capitalized(stem) + "_" + capitalized(strings.TrimPrefix(m.Name, "Test"))})
	}
	sortJSON(c.Fixture.Fields)
	// Cleanup entries are registration order: t.Cleanup executes in reverse.
	sort.Slice(c.Hooks, func(i, j int) bool {
		return slices.Index(model.Hooks, c.Hooks[i].Method.Name) < slices.Index(model.Hooks, c.Hooks[j].Method.Name)
	})
	sortJSON(c.Helpers)
	sortJSON(c.Tests)
	sortJSON(c.EntryPoints)
	return c
}

func capitalized(name string) string {
	letters := []rune(name)
	if len(letters) > 0 {
		letters[0] = unicode.ToUpper(letters[0])
	}
	return string(letters)
}

// Findings carry no package field. Resolve their file through typed package
// facts, then match the suite identity within that package. Without facts,
// require an exact file belonging to the suite, never just its directory.
func suiteFinding(discovered *model.Report, filePackages map[string][]string, s model.Suite, f model.Finding) bool {
	if f.Suite != s.Name {
		return false
	}
	for _, pkg := range filePackages[f.Position.File] {
		if pkg != s.Package {
			return false
		}
	}
	packageMatch := len(filePackages[f.Position.File]) > 0
	if f.Position.File == s.Position.File {
		return true
	}
	for _, field := range s.Fields {
		if field.Position.File == f.Position.File {
			return true
		}
	}
	for _, methods := range [][]model.Method{s.Hooks, s.Tests, s.Helpers} {
		for _, m := range methods {
			if m.Position.File == f.Position.File {
				return true
			}
		}
	}
	// A finding can point into a package helper rather than a suite method.
	// Only use package ownership when the suite identity is unambiguous.
	if packageMatch {
		for _, other := range discovered.Suites {
			if other.Package == s.Package && other.Name == s.Name && other.Position != s.Position {
				return false
			}
		}
		return true
	}
	return false
}

func blocked(findings []model.Finding, matches func(model.Finding) bool, test string) bool {
	for _, f := range findings {
		if (f.Test == test || f.Test == "") && (f.Severity == "report" || f.Severity == "error" || f.Severity == "blocks-parallel") && matches(f) {
			return true
		}
	}
	return false
}
