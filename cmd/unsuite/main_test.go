package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	buildDir  string
	buildOnce sync.Once
	buildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

// buildUnsuite builds the command once per test binary; tests only run it.
func buildUnsuite(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		if buildDir, buildErr = os.MkdirTemp("", "unsuite-test"); buildErr != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(buildDir, "unsuite"), "./cmd/unsuite")
		cmd.Dir = filepath.Join("..", "..")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("%v\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatalf("build unsuite: %v", buildErr)
	}
	return filepath.Join(buildDir, "unsuite")
}

func repository(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	for name, contents := range map[string]string{"go.mod": "module example.test/fixture\n\ngo 1.26\n", "sample.go": "package fixture\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if config != "" {
		if err := os.WriteFile(filepath.Join(dir, ".unsuite.yaml"), []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type programResult struct {
	stdout, stderr string
	code           int
}

func runUnsuite(t *testing.T, binary, dir, terminal string, args ...string) programResult {
	t.Helper()
	return runUnsuiteEnv(t, binary, dir, terminal, nil, args...)
}

// runUnsuiteEnv is runUnsuite with extra environment entries.
func runUnsuiteEnv(t *testing.T, binary, dir, terminal string, env []string, args ...string) programResult {
	t.Helper()
	// A prompt would block forever, so any bound catches it. Use the test
	// binary's deadline rather than a fixed bound: --verify runs a nested
	// go test -race, which can take minutes under a parallel -race suite.
	timeout := 10 * time.Minute
	if deadline, ok := t.Deadline(); ok {
		timeout = time.Until(deadline) - 30*time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "UNSUITE_TERMINAL=") {
			if !strings.HasPrefix(entry, "GOPROXY=") && !strings.HasPrefix(entry, "GOSUMDB=") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
	}
	cmd.Env = append(cmd.Env, "GOPROXY=off", "GOSUMDB=off")
	cmd.Env = append(cmd.Env, env...)
	if terminal != "" {
		cmd.Env = append(cmd.Env, "UNSUITE_TERMINAL="+terminal)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Keep stdin open without supplying input: a prompt waiting for input must time out.
	input, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer writer.Close()
	cmd.Stdin = input
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("unsuite %v failed to finish without input: %v", args, ctx.Err())
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run unsuite: %v", err)
		}
		code = exit.ExitCode()
	}
	return programResult{stdout.String(), stderr.String(), code}
}

func requireCode(t *testing.T, r programResult, want int) {
	t.Helper()
	if r.code != want {
		t.Fatalf("exit = %d, want %d; stdout=%q stderr=%q", r.code, want, r.stdout, r.stderr)
	}
}

// The contract does not prescribe JSON key casing, separators, or nesting.
func normalized(s string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(s))
}
func findSetting(v any, key string) (any, bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, value := range x {
			if normalized(k) == normalized(key) {
				return value, true
			}
		}
		for _, value := range x {
			if found, ok := findSetting(value, key); ok {
				return found, true
			}
		}
	}
	return nil, false
}
func settings(t *testing.T, r programResult, command string, want map[string]any) {
	t.Helper()
	requireCode(t, r, 0)
	var output any
	if err := json.Unmarshal([]byte(r.stdout), &output); err != nil {
		t.Fatalf("stdout must be valid JSON: %v; got %q", err, r.stdout)
	}
	if !strings.Contains(r.stdout, command) {
		t.Errorf("output must show command %q: %s", command, r.stdout)
	}
	for key, expected := range want {
		got, ok := findSetting(output, key)
		if !ok || !reflect.DeepEqual(got, expected) {
			t.Errorf("setting %s = %#v (present=%v), want %#v; output=%s", key, got, ok, expected, r.stdout)
		}
	}
}

func TestAC1_UsageAndHelp(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := repository(t, "")
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"missing", nil, 2}, {"unknown", []string{"frobnicate"}, 2}, {"help", []string{"--help"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runUnsuite(t, binary, dir, "0", tc.args...)
			requireCode(t, r, tc.code)
			out := strings.ToLower(r.stdout + r.stderr)
			for _, word := range []string{"usage", "analyze", "migrate"} {
				if !strings.Contains(out, word) {
					t.Errorf("usage must contain %q: %q", word, out)
				}
			}
		})
	}
}

func TestAC2_SettingsAndDefaults(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, command := range []string{"migrate"} {
		t.Run(command, func(t *testing.T) {
			dir := repository(t, "")
			args := []string{command, "--json", "--verify", "--count=3", "--trust=a", "--trust=b", "--suite=TestSelected*", "--parallelize", "--assert=stdlib"}
			want := map[string]any{"json": true, "verify": true, "count": float64(3), "trust": []any{"a", "b"}, "suite": "TestSelected*", "parallelize": true, "assert": "stdlib"}
			if command == "migrate" {
				args = append(args, "--write", "--style=fixture")
				want["write"] = true
				want["dry-run"] = false
				want["style"] = "fixture"
			}
			settings(t, runUnsuite(t, binary, dir, "0", args...), command, want)
		})
	}
	t.Run("migrate defaults", func(t *testing.T) {
		settings(t, runUnsuite(t, binary, repository(t, ""), "0", "migrate", "--json"), "migrate", map[string]any{"dry-run": true, "assert": "testify", "style": "fixture"})
	})
	t.Run("explicit dry run", func(t *testing.T) {
		settings(t, runUnsuite(t, binary, repository(t, ""), "0", "migrate", "--json", "--dry-run"), "migrate", map[string]any{"dry-run": true})
	})
}

func TestAC3_ConfigAndCommandLinePrecedence(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := repository(t, "assert: stdlib\nstyle: fixture\n")
	for _, tc := range []struct {
		name          string
		flags         []string
		assert, style string
	}{
		{"file", nil, "stdlib", "fixture"}, {"flags", []string{"--assert=testify", "--style=fixture"}, "testify", "fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"migrate", "--json"}, tc.flags...)
			settings(t, runUnsuite(t, binary, dir, "0", args...), "migrate", map[string]any{"assert": tc.assert, "style": tc.style})
		})
	}
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			result[path] = "directory"
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		result[path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestAC4_InvalidSettingsFailWithoutWriting(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, tc := range []struct {
		name       string
		args       []string
		config     string
		unreadable bool
		words      []string
	}{
		{name: "assert", args: []string{"migrate", "--assert=foo"}, words: []string{"assert", "testify", "stdlib"}},
		{name: "style", args: []string{"migrate", "--style=foo"}, words: []string{"style", "fixture", "functions"}},
		{name: "zero count", args: []string{"migrate", "--count=0"}, words: []string{"count", "1"}},
		{name: "noninteger count", args: []string{"migrate", "--count=abc"}, words: []string{"count", "1"}},
		{name: "conflict", args: []string{"migrate", "--dry-run", "--write"}, words: []string{"dry-run", "write"}},
		{name: "analyze write", args: []string{"analyze", "--write"}, words: []string{"write"}},
		{name: "analyze style", args: []string{"analyze", "--style=fixture"}, words: []string{"style"}},
		{name: "unknown flag", args: []string{"migrate", "--bogus"}, words: []string{"bogus"}},
		{name: "invalid config assert", args: []string{"migrate"}, config: "assert: foo\n", words: []string{"assert", "testify", "stdlib"}},
		{name: "invalid config style", args: []string{"migrate"}, config: "style: foo\n", words: []string{"style", "fixture", "functions"}},
		{name: "unknown config key", args: []string{"migrate"}, config: "assret: stdlib\n", words: []string{"assret"}},
		{name: "unreadable config", args: []string{"migrate"}, unreadable: true, words: []string{".unsuite.yaml"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := repository(t, tc.config)
			// A directory at the config path cannot be read as a file, even as root.
			if tc.unreadable {
				if err := os.Mkdir(filepath.Join(dir, ".unsuite.yaml"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, dir)
			r := runUnsuite(t, binary, dir, "0", tc.args...)
			if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
				t.Errorf("invalid invocation changed repository files: before=%v after=%v", before, after)
			}
			requireCode(t, r, 2)
			for _, word := range tc.words {
				if !strings.Contains(strings.ToLower(r.stderr), word) {
					t.Errorf("stderr must name %q: %q", word, r.stderr)
				}
			}
			if r.stdout != "" {
				t.Errorf("bad settings must not produce normal output: %q", r.stdout)
			}
		})
	}
}

func TestAC5_TerminalDefaultNoticeAndNoInput(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, command := range []string{"analyze", "migrate"} {
		t.Run(command, func(t *testing.T) {
			for _, tc := range []struct {
				name, terminal, config string
				flags                  []string
				notice                 bool
			}{
				{name: "terminal", terminal: "1", notice: true},
				{name: "nonterminal", terminal: "0"},
				{name: "stdout pipe detected", terminal: ""},
				{name: "terminal JSON", terminal: "1", flags: []string{"--json"}, notice: true},
				{name: "explicit flag", terminal: "1", flags: []string{"--assert=testify"}},
				{name: "explicit file", terminal: "1", config: "assert: testify\n"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := repository(t, tc.config)
					if command == "analyze" {
						dir = suiteRepository(t, "plain", tc.config)
						tc.notice = false
						tc.flags = nil
						if tc.name == "terminal JSON" {
							tc.flags = []string{"--json"}
						}
					}
					r := runUnsuite(t, binary, dir, tc.terminal, append([]string{command}, tc.flags...)...)
					requireCode(t, r, 0)
					stderr := r.stderr
					if command == "migrate" {
						stderr = strings.ReplaceAll(stderr, "unchanged: 0 changed files, 0 verified, 0 written; 0 packages rejected; 0/0 planned suite conversions accepted\n", "")
					}
					lines := strings.Split(strings.TrimSpace(stderr), "\n")
					if tc.notice {
						if len(lines) != 1 || !strings.Contains(strings.ToLower(lines[0]), "default") || !strings.Contains(strings.ToLower(lines[0]), "testify") {
							t.Errorf("want exactly one stderr default notice naming testify, got %q", r.stderr)
						}
					} else if strings.TrimSpace(stderr) != "" {
						t.Errorf("want no default notice, got stderr %q", r.stderr)
					}
					if strings.Contains(strings.ToLower(r.stdout), "default") {
						t.Errorf("default notice leaked onto stdout: %q", r.stdout)
					}
					if tc.name == "terminal JSON" && !json.Valid([]byte(r.stdout)) {
						t.Errorf("JSON stdout is invalid: %q", r.stdout)
					}
				})
			}
		})
	}
}

// Copy the project's module manifest and a sample into an isolated working
// directory. Dependencies must already be cached; tests never fetch modules.
func suiteRepository(t *testing.T, sample, config string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join("../..", name))
		if errors.Is(err, os.ErrNotExist) && name == "go.sum" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join("../../testdata/discovery", sample, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample_test.go"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if config != "" {
		if err := os.WriteFile(filepath.Join(dir, ".unsuite.yaml"), []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func analysisReport(t *testing.T, r programResult) reportReport {
	t.Helper()
	requireCode(t, r, 0)
	publicReport(t, r)
	var report reportReport
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
		t.Fatalf("expected JSON report: %v; output=%q", err, r.stdout)
	}
	if len(report.Suites) == 0 {
		t.Fatalf("expected discovered suites, got %q", r.stdout)
	}
	return report
}

func sampleLine(t *testing.T, sample, text string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../testdata/discovery", sample, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, text) {
			return i + 1
		}
	}
	t.Fatalf("fixture lacks %q", text)
	return 0
}

func TestAC1_AnalyzeSuiteShapesAndLoadErrors(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for sample, names := range map[string][]string{"plain": {"PlainSuite"}, "hooks": {"HookSuite"}, "helpers": {"HelperSuite"}, "multiple": {"AlphaSuite", "ZebraSuite"}} {
		t.Run(sample, func(t *testing.T) {
			dir := suiteRepository(t, sample, "")
			before := snapshot(t, dir)
			report := analysisReport(t, runUnsuite(t, binary, dir, "0", "analyze", "--json", "./..."))
			var got []string
			for _, s := range report.Suites {
				got = append(got, s.Name)
				if s.Position.File != "sample_test.go" || s.Position.Line != sampleLine(t, sample, "type "+s.Name+" struct") || s.Position.Column < 1 {
					t.Errorf("incorrect suite position: %+v", s.Position)
				}
				if len(s.EntryPoints) != 1 {
					t.Errorf("%s entry points = %+v", s.Name, s.EntryPoints)
					continue
				}
				e := s.EntryPoints[0]
				if e.Position.File != "sample_test.go" || e.Position.Line != sampleLine(t, sample, "func "+e.Name+"(") {
					t.Errorf("incorrect entry position: %+v", e)
				}
				if len(s.Tests) == 0 {
					t.Errorf("%s has no test methods", s.Name)
				}
				if sample == "plain" {
					fields := map[string]string{}
					for _, f := range s.Fields {
						fields[f.Name] = f.Type
					}
					if fields["Count"] != "int" || fields["Label"] != "string" {
						t.Errorf("missing typed fields: %v", fields)
					}
				}
				if sample == "hooks" {
					var hooks []string
					for _, m := range s.Hooks {
						hooks = append(hooks, m.Name)
					}
					want := []string{"AfterTest", "BeforeTest", "SetupSubTest", "SetupSuite", "SetupTest", "TearDownSubTest", "TearDownSuite", "TearDownTest"}
					if !reflect.DeepEqual(hooks, want) {
						t.Errorf("hooks = %v, want %v", hooks, want)
					}
				}
				if sample == "helpers" && len(s.Helpers) != 2 {
					t.Errorf("want two helpers, got %+v", s.Helpers)
				}
			}
			if !reflect.DeepEqual(got, names) {
				t.Errorf("suites = %v, want %v", got, names)
			}
			if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
				t.Error("analysis modified source repository")
			}
			text := runUnsuite(t, binary, dir, "0", "analyze", "./...")
			requireCode(t, text, 0)
			for _, name := range names {
				if !strings.Contains(text.stdout, name) {
					t.Errorf("text listing missing %s: %q", name, text.stdout)
				}
			}
			for _, word := range []string{"sample_test.go", "Test"} {
				if !strings.Contains(text.stdout, word) {
					t.Errorf("text listing missing %s", word)
				}
			}
		})
	}
	for _, tc := range []struct{ sample, pattern, word string }{{"broken", "./...", "missingSymbol"}, {"plain", "./absent", "absent"}} {
		t.Run(tc.sample+" error", func(t *testing.T) {
			r := runUnsuite(t, binary, suiteRepository(t, tc.sample, ""), "0", "analyze", tc.pattern)
			requireCode(t, r, 2)
			if r.stdout != "" || !strings.Contains(r.stderr, tc.word) {
				t.Errorf("want load error naming %s and no listing: %+v", tc.word, r)
			}
		})
	}
}

func TestAC3_SubtestsMultipleEntriesAndBodilessDeclarations(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := suiteRepository(t, "edge", "")
	report := analysisReport(t, runUnsuite(t, binary, dir, "0", "analyze", "--json", "./..."))
	var names []string
	for _, s := range report.Suites {
		names = append(names, s.Name)
		if len(s.EntryPoints) != 1 || s.EntryPoints[0].Name != "TestBoth" {
			t.Fatalf("incorrect entry points: %+v", s.EntryPoints)
		}
		subs := s.EntryPoints[0].Subtests
		if len(subs) != 2 || subs[0].Name != "alpha" || subs[1].Name != "zebra" || len(subs[0].Subtests) != 1 || subs[0].Subtests[0].Name != "child" {
			t.Fatalf("incorrect nested subtests: %+v", subs)
		}
		for _, sub := range append(append([]reportSubtest{}, subs...), subs[0].Subtests...) {
			if sub.Position.File != "sample_test.go" || sub.Position.Line != sampleLine(t, "edge", "t.Run(\""+sub.Name+"\"") {
				t.Errorf("incorrect subtest position: %+v", sub)
			}
		}
	}
	if !reflect.DeepEqual(names, []string{"FirstSuite", "SecondSuite"}) {
		t.Errorf("only direct suites should be listed: %v", names)
	}
	var ordinary []string
	for _, test := range report.Tests {
		ordinary = append(ordinary, test.Name)
		want := map[string]string{"TestIndirect": "indirect", "TestOrdinary": "ordinary"}[test.Name]
		if len(test.Subtests) != 1 || test.Subtests[0].Name != want {
			t.Errorf("ordinary test lost its subtests: %+v", test)
		}
	}
	if !reflect.DeepEqual(ordinary, []string{"TestIndirect", "TestOrdinary"}) {
		t.Errorf("ordinary tests = %v", ordinary)
	}
}

func TestAC4_DeterministicRelativeOutputAndPatternErrors(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := suiteRepository(t, "multiple", "")
	t.Run("no match", func(t *testing.T) {
		r := runUnsuite(t, binary, dir, "0", "analyze", "./nothing/...")
		requireCode(t, r, 2)
		if r.stdout != "" || strings.TrimSpace(r.stderr) == "" {
			t.Errorf("expected no-match error only: %+v", r)
		}
	})
	t.Run("flags after patterns", func(t *testing.T) {
		r := runUnsuite(t, binary, dir, "0", "analyze", "./...", "--json")
		requireCode(t, r, 2)
		for _, word := range []string{"flags", "before", "patterns"} {
			if !strings.Contains(strings.ToLower(r.stderr), word) {
				t.Errorf("error must say flags go before patterns: %q", r.stderr)
			}
		}
	})
	t.Run("stable and symlink safe", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "linked")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		for _, flags := range [][]string{nil, {"--json"}} {
			args := append([]string{"analyze"}, flags...)
			args = append(args, "./...")
			first := runUnsuite(t, binary, dir, "0", args...)
			requireCode(t, first, 0)
			for i := range 3 {
				r := runUnsuite(t, binary, link, "0", args...)
				requireCode(t, r, 0)
				if r.stdout != first.stdout {
					t.Errorf("run %d differs via symlink: %q vs %q", i, r.stdout, first.stdout)
				}
			}
			if len(flags) > 0 {
				report := analysisReport(t, first)
				for _, s := range report.Suites {
					if s.Position.File != "sample_test.go" {
						t.Errorf("nonrelative path: %+v", s.Position)
					}
					var fields, methods []string
					for _, f := range s.Fields {
						fields = append(fields, f.Name)
					}
					for _, m := range s.Tests {
						methods = append(methods, m.Name)
					}
					if !sort.StringsAreSorted(fields) || !sort.StringsAreSorted(methods) {
						t.Errorf("unsorted fields or methods: %v %v", fields, methods)
					}
				}
			}
		}
	})
}

func TestAC5_AnalyzeDefaultsPrintReportInsteadOfSettings(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := suiteRepository(t, "plain", "")
	for _, flags := range [][]string{nil, {"--json"}} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			args := append([]string{"analyze"}, flags...)
			r := runUnsuite(t, binary, dir, "0", args...)
			requireCode(t, r, 0)
			if !strings.Contains(r.stdout, "PlainSuite") || strings.Contains(r.stdout, "dry-run") {
				t.Errorf("expected suite listing replacing settings: %q", r.stdout)
			}
			if len(flags) > 0 {
				analysisReport(t, r)
			}
			explicit := runUnsuite(t, binary, dir, "0", append(args, "./...")...)
			requireCode(t, explicit, 0)
			if explicit.stdout != r.stdout {
				t.Errorf("default pattern must equal ./...: %q vs %q", r.stdout, explicit.stdout)
			}
		})
	}
}

func TestAC2_AnalyzeListsMethodReferences(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := suiteRepository(t, "helpers", "")
	report := analysisReport(t, runUnsuite(t, binary, dir, "0", "analyze", "--json", "./..."))
	if len(report.Suites) != 1 || len(report.Suites[0].Tests) != 1 {
		t.Fatalf("expected HelperSuite.TestFlow: %+v", report)
	}
	method := report.Suites[0].Tests[0]
	if method.Name != "TestFlow" || !reflect.DeepEqual(method.Reads, []string{"Count", "Label"}) || !reflect.DeepEqual(method.Writes, []string{"Count", "Label"}) || !reflect.DeepEqual(method.Calls, []string{"reset", "value"}) {
		t.Errorf("incorrect listed method references: %+v", method)
	}
	text := runUnsuite(t, binary, dir, "0", "analyze", "./...")
	requireCode(t, text, 0)
	if !strings.Contains(text.stdout, "TestFlow") {
		t.Errorf("text report missing test: %q", text.stdout)
	}

}

type reportPosition struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// reportReport describes discovered suites and ordinary tests.
// All slices are sorted deterministically, including field and method references.
type reportReport struct {
	Suites []reportSuite `json:"suites"`
	Tests  []reportTest  `json:"tests"`
}

// reportSuite describes a type directly embedding testify's suite.Suite.
type reportSuite struct {
	Name        string         `json:"name"`
	Package     string         `json:"package"`
	Position    reportPosition `json:"position"`
	EntryPoints []reportTest   `json:"entry_points"`
	Fields      []reportField  `json:"fields"`
	Hooks       []reportMethod `json:"hooks"`
	Tests       []reportMethod `json:"tests"`
	Helpers     []reportMethod `json:"helpers"`
}

// reportField describes a suite field and its Go type.
type reportField struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Position reportPosition `json:"position"`
}

// reportMethod records unique names of suite fields read or written and suite methods
// called by this method. A field may appear in both Reads and Writes.
type reportMethod struct {
	Name     string         `json:"name"`
	Position reportPosition `json:"position"`
	Reads    []string       `json:"reads"`
	Writes   []string       `json:"writes"`
	Calls    []string       `json:"calls"`
}

// reportTest describes a TestX(t *testing.T) declaration and its t.Run subtests.
// reportSuite entry points are excluded from reportReport.Tests and recorded on each suite
// they start; each entry point retains its own subtest values.
type reportTest struct {
	Name     string          `json:"name"`
	Package  string          `json:"package"`
	Position reportPosition  `json:"position"`
	Subtests []reportSubtest `json:"subtests"`
}

// reportSubtest describes a t.Run call, including nested subtests.
type reportSubtest struct {
	Name     string          `json:"name"`
	Position reportPosition  `json:"position"`
	Subtests []reportSubtest `json:"subtests"`
}

func (p *reportPosition) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("position must be file:line:column: %w", err)
	}
	parts := strings.Split(value, ":")
	if len(parts) != 3 {
		return fmt.Errorf("invalid position %q", value)
	}
	line, err := strconv.Atoi(parts[1])
	if err != nil {
		return err
	}
	column, err := strconv.Atoi(parts[2])
	if err != nil {
		return err
	}
	if filepath.IsAbs(parts[0]) || strings.Contains(parts[0], "\\") || line < 1 || column < 1 {
		return fmt.Errorf("invalid relative position %q", value)
	}
	p.File, p.Line, p.Column = parts[0], line, column
	return nil
}

// Decode the public report without depending on the production model types.
// Existing discovery keys remain fixed; new semantic fields allow conventional
// casing because the approved contract does not prescribe their spelling.
func reportValue(t *testing.T, object map[string]any, names ...string) any {
	t.Helper()
	for key, value := range object {
		for _, name := range names {
			if normalized(key) == normalized(name) {
				return value
			}
		}
	}
	t.Fatalf("report missing %v: %#v", names, object)
	return nil
}

func reportObjects(t *testing.T, value any) []map[string]any {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("expected JSON array, got %#v", value)
	}
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("expected object, got %#v", item)
		}
		result = append(result, object)
	}
	return result
}

func publicReport(t *testing.T, r programResult) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &object); err != nil {
		t.Fatalf("expected one JSON document: %v; stdout=%q stderr=%q", err, r.stdout, r.stderr)
	}
	if object["schema"] != float64(1) {
		t.Fatalf("schema = %#v, want 1; output=%s", object["schema"], r.stdout)
	}
	for _, key := range []string{"findings", "suites", "tests"} {
		reportObjects(t, reportValue(t, object, key))
	}
	return object
}

func reportString(t *testing.T, object map[string]any, names ...string) string {
	t.Helper()
	value := reportValue(t, object, names...)
	text, ok := value.(string)
	if !ok {
		t.Fatalf("%v must be a string, got %#v", names, value)
	}
	return text
}

func reportBool(t *testing.T, object map[string]any, names ...string) bool {
	t.Helper()
	value := reportValue(t, object, names...)
	flag, ok := value.(bool)
	if !ok {
		t.Fatalf("%v must be a boolean, got %#v", names, value)
	}
	return flag
}

func reportPositionString(t *testing.T, object map[string]any) reportPosition {
	t.Helper()
	value := reportString(t, object, "position")
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var position reportPosition
	if err := json.Unmarshal(data, &position); err != nil {
		t.Fatal(err)
	}
	return position
}

func analyzeFixture(t *testing.T, binary, sample string, jsonOutput bool) programResult {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"analyze"}
	if jsonOutput {
		args = append(args, "--json")
	}
	return runUnsuite(t, binary, root, "0", append(args, "./testdata/analyze/"+sample)...)
}

func TestAC1_AnalyzeVersionedFindingsAndParallelEligibility(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, filepath.Join(root, "testdata/analyze/mixed"))
	r := analyzeFixture(t, binary, "mixed", true)
	requireCode(t, r, 1)
	report := publicReport(t, r)
	findings := reportObjects(t, report["findings"])
	if len(findings) < 3 {
		t.Fatalf("want shared-write and two environment findings, got %v", findings)
	}
	seen := map[string]bool{}
	var previous reportPosition
	for i, finding := range findings {
		id := reportString(t, finding, "rule_id", "rule", "id")
		if !regexp.MustCompile("^[A-Z][0-9]{3}$").MatchString(id) {
			t.Errorf("invalid rule id %q", id)
		}
		severity := reportString(t, finding, "severity")
		if !map[string]bool{"error": true, "blocks-parallel": true, "warning": true, "report": true}[severity] {
			t.Errorf("invalid severity %q", severity)
		}
		suite := reportString(t, finding, "suite", "suite_name")
		test := reportString(t, finding, "test", "test_name")
		seen[suite+"."+test] = true
		if (suite == "MixedSuite" && test == "TestShared" || suite == "" && (test == "TestEnv" || test == "TestEnvAgain")) && severity != "error" && severity != "blocks-parallel" {
			t.Errorf("%s.%s must block parallel execution, got severity %q", suite, test, severity)
		}
		position := reportPositionString(t, finding)
		if i > 0 && (position.File < previous.File || position.File == previous.File && (position.Line < previous.Line || position.Line == previous.Line && position.Column < previous.Column)) {
			t.Errorf("findings not in numeric source order: %+v before %+v", previous, position)
		}
		previous = position
		for _, names := range [][]string{{"reason"}, {"suggested_fix", "fix"}} {
			if strings.TrimSpace(reportString(t, finding, names...)) == "" {
				t.Errorf("empty %v", names)
			}
		}
		link := reportString(t, finding, "rule_url", "rule_link", "documentation", "docs", "link")
		if link != "docs/rules/"+id+".md" {
			t.Errorf("rule link = %q", link)
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(link))); err != nil {
			t.Errorf("missing rule page: %v", err)
		}
	}
	for _, subject := range []string{"MixedSuite.TestShared", ".TestEnv", ".TestEnvAgain"} {
		if !seen[subject] {
			t.Errorf("missing finding for %s: %v", subject, seen)
		}
	}
	eligibility := map[string]bool{}
	for _, suite := range reportObjects(t, report["suites"]) {
		name := reportString(t, suite, "name")
		reportPositionString(t, suite)
		reportBool(t, suite, "convertible")
		for _, test := range reportObjects(t, reportValue(t, suite, "tests")) {
			reportPositionString(t, test)
			eligibility[name+"."+reportString(t, test, "name")] = reportBool(t, test, "can_run_in_parallel", "parallel")
		}
	}
	for _, test := range reportObjects(t, report["tests"]) {
		reportPositionString(t, test)
		eligibility[reportString(t, test, "name")] = reportBool(t, test, "can_run_in_parallel", "parallel")
	}
	for name, want := range map[string]bool{"MixedSuite.TestShared": false, "MixedSuite.TestSafe": true, "TestSafe": true, "TestEnv": false, "TestEnvAgain": false} {
		if got, ok := eligibility[name]; !ok || got != want {
			t.Errorf("%s parallel = %v (present %v), want %v", name, got, ok, want)
		}
	}
	if !reflect.DeepEqual(before, snapshot(t, filepath.Join(root, "testdata/analyze/mixed"))) {
		t.Error("analyze modified sources")
	}
}

func TestAC2_AnalyzeTextMatchesJSONAndIsStable(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	first := analyzeFixture(t, binary, "mixed", false)
	requireCode(t, first, 1)
	if second := analyzeFixture(t, binary, "mixed", false); first != second {
		t.Errorf("text runs differ: %+v vs %+v", first, second)
	}
	jsonRun := analyzeFixture(t, binary, "mixed", true)
	requireCode(t, jsonRun, 1)
	if second := analyzeFixture(t, binary, "mixed", true); jsonRun != second {
		t.Errorf("JSON runs differ: %+v vs %+v", jsonRun, second)
	}
	report := publicReport(t, jsonRun)
	for _, finding := range reportObjects(t, report["findings"]) {
		suite := reportString(t, finding, "suite", "suite_name")
		test := reportString(t, finding, "test", "test_name")
		subject := test
		if suite != "" && test != "" {
			subject = suite + "." + test
		} else if suite != "" {
			subject = suite
		}
		for _, value := range []string{subject, reportString(t, finding, "rule_id", "rule", "id"), reportString(t, finding, "severity"), reportString(t, finding, "position"), reportString(t, finding, "reason"), reportString(t, finding, "suggested_fix", "fix"), reportString(t, finding, "rule_url", "rule_link", "documentation", "docs", "link")} {
			if !strings.Contains(first.stdout, value) {
				t.Errorf("text missing %q: %s", value, first.stdout)
			}
		}
		if suite == "" && strings.Contains(first.stdout, "."+test) {
			t.Errorf("ordinary test has stray dot: %s", first.stdout)
		}
	}
	lower := strings.ToLower(first.stdout)
	for _, word := range []string{"static", "miss", "interfaces", "reflection", "--verify", "backstop", "convertible", "parallel"} {
		if !strings.Contains(lower, word) {
			t.Errorf("text report missing %q: %s", word, first.stdout)
		}
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	verify := runUnsuite(t, binary, root, "0", "analyze", "--verify", "./testdata/analyze/mixed")
	requireCode(t, verify, 2)
	if !strings.Contains(verify.stderr, "flag provided but not defined") {
		t.Error(verify.stderr)
	}
}

func TestAC3_AnalyzeReportOnlyConstructsRemainUnconverted(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, tc := range []struct{ sample, suite, reason string }{
		{"custombase", "CustomSuite", "embed"},
		{"indirecthook", "IndirectSuite", "SetupSuite"},
		{"hookargument", "HookSuite", "BeforeTest"},
		{"teardown", "TeardownSuite", "SetupSuite"},
		{"entrywork", "WorkSuite", "does more than run"},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			r := analyzeFixture(t, binary, tc.sample, true)
			requireCode(t, r, 0)
			report := publicReport(t, r)
			found := false
			for _, finding := range reportObjects(t, report["findings"]) {
				if reportString(t, finding, "severity") != "report" {
					continue
				}
				reason := reportString(t, finding, "reason")
				if strings.Contains(strings.ToLower(reason), strings.ToLower(tc.reason)) {
					found = true
					if strings.TrimSpace(reason) == "" {
						t.Error("report must explain why construct is unchanged")
					}
				}
			}
			if !found {
				t.Errorf("missing report reason about %s: %s", tc.reason, r.stdout)
			}
			found = false
			for _, suite := range reportObjects(t, report["suites"]) {
				if reportString(t, suite, "name") == tc.suite {
					found = true
					if reportBool(t, suite, "convertible") {
						t.Errorf("%s must be left unchanged", tc.suite)
					}
				}
			}
			if !found {
				t.Errorf("missing affected suite %s", tc.suite)
			}
			// Hooks that ignore their parameters convert like SetupTest.
			for _, suite := range reportObjects(t, report["suites"]) {
				if reportString(t, suite, "name") == "CallSuite" && !reportBool(t, suite, "convertible") {
					t.Error("CallSuite calls functions in BeforeTest and AfterTest but ignores their parameters, so it must convert")
				}
			}
			text := analyzeFixture(t, binary, tc.sample, false)
			requireCode(t, text, 0)
			if !strings.Contains(strings.ToLower(text.stdout), "report") || !strings.Contains(strings.ToLower(text.stdout), strings.ToLower(tc.reason)) {
				t.Errorf("text missing report reason: %s", text.stdout)
			}
		})
	}
}

func TestAnalyzeMocksConvertUnlessSetupSuiteSharesThem(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	type want struct {
		severity    string
		convertible bool
		parallel    bool
	}
	for sample, suites := range map[string]map[string]want{
		"mock":      {"MockSuite": {"warning", true, true}},
		"mocksuite": {"SharedMockSuite": {"blocks-parallel", true, false}, "OwnMockSuite": {"warning", true, true}},
	} {
		t.Run(sample, func(t *testing.T) {
			t.Parallel()
			r := analyzeFixture(t, binary, sample, true)
			report := publicReport(t, r)
			for name, w := range suites {
				severity := ""
				for _, f := range reportObjects(t, report["findings"]) {
					if reportString(t, f, "rule_id") == "R005" && reportString(t, f, "suite") == name && reportString(t, f, "test") == "" {
						severity = reportString(t, f, "severity")
					}
					if reportString(t, f, "rule_id") == "P007" && strings.Contains(reportString(t, f, "reason"), "testify/mock") {
						t.Errorf("testify/mock must be trusted by default: %v", f)
					}
				}
				if severity != w.severity {
					t.Errorf("%s R005 severity = %q, want %q", name, severity, w.severity)
				}
				for _, s := range reportObjects(t, report["suites"]) {
					if reportString(t, s, "name") != name {
						continue
					}
					if reportBool(t, s, "convertible") != w.convertible {
						t.Errorf("%s convertible = %v, want %v", name, !w.convertible, w.convertible)
					}
					for _, test := range reportObjects(t, s["tests"]) {
						if reportBool(t, test, "can_run_in_parallel") != w.parallel {
							t.Errorf("%s.%s parallel = %v, want %v", name, reportString(t, test, "name"), !w.parallel, w.parallel)
						}
					}
				}
			}
		})
	}
}

func TestAC4_AnalyzeExitCodesInBothFormats(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, jsonOutput := range []bool{false, true} {
		for _, tc := range []struct {
			name, pattern string
			code          int
			empty         bool
		}{
			{"blocker", "./testdata/analyze/mixed", 1, false},
			{"report", "./testdata/analyze/teardown", 0, false},
			{"clean", "./testdata/analyze/clean", 0, false},
			{"no-match", "./testdata/analyze/absent/...", 2, true},
			{"bad-pattern", "[", 2, true},
			{"broken", "./testdata/discovery/broken", 2, false},
		} {
			t.Run(fmt.Sprintf("%s/json=%v", tc.name, jsonOutput), func(t *testing.T) {
				args := []string{"analyze"}
				if jsonOutput {
					args = append(args, "--json")
				}
				args = append(args, tc.pattern)
				r := runUnsuite(t, binary, root, "0", args...)
				requireCode(t, r, tc.code)
				if tc.empty && ((jsonOutput && !json.Valid([]byte(r.stdout))) || (!jsonOutput && r.stdout != "")) {
					t.Errorf("invalid tool error output: %q", r.stdout)
				}
				if tc.code == 2 && strings.TrimSpace(r.stderr) == "" {
					t.Error("tool error must explain failure on stderr")
				}
				if tc.code != 2 && jsonOutput {
					report := publicReport(t, r)
					if tc.name == "clean" && len(reportObjects(t, report["findings"])) != 0 {
						t.Errorf("clean package has findings: %s", r.stdout)
					}
				}
			})
		}
	}
}

// suiteRuleFindings checks the public finding contract and retains only this rule.
func suiteRuleFindings(t *testing.T, report map[string]any, rule, severity, suite string) []map[string]any {
	t.Helper()
	var found []map[string]any
	for _, f := range reportObjects(t, report["findings"]) {
		if reportString(t, f, "rule_id") != rule {
			continue
		}
		found = append(found, f)
		if reportString(t, f, "severity") != severity || reportString(t, f, "suite") != suite {
			t.Errorf("%s finding must have severity %s and suite %s: %v", rule, severity, suite, f)
		}
		reportPositionString(t, f)
		for _, key := range []string{"reason", "suggested_fix"} {
			if strings.TrimSpace(reportString(t, f, key)) == "" {
				t.Errorf("%s has empty %s", rule, key)
			}
		}
		if got := reportString(t, f, "rule_url"); got != "docs/rules/"+rule+".md" {
			t.Errorf("%s rule_url = %q", rule, got)
		}
	}
	return found
}

func suiteRuleSuite(t *testing.T, report map[string]any, name string, convertible bool) map[string]any {
	t.Helper()
	for _, s := range reportObjects(t, report["suites"]) {
		if reportString(t, s, "name") == name {
			if got := reportBool(t, s, "convertible"); got != convertible {
				t.Errorf("%s convertible = %v, want %v", name, got, convertible)
			}
			return s
		}
	}
	t.Fatalf("missing suite %s in %v", name, report)
	return nil
}

func TestAC1_AnalyzeSetupSuiteDirectAndHelperWrites(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	r := analyzeFixture(t, binary, "setupwrite", true)
	requireCode(t, r, 0)
	report := publicReport(t, r)
	suiteRuleSuite(t, report, "SetupWriteSuite", false)
	findings := suiteRuleFindings(t, report, "P004", "report", "SetupWriteSuite")
	counts := map[string]int{}
	for _, f := range findings {
		counts[reportString(t, f, "test")]++
	}
	if !reflect.DeepEqual(counts, map[string]int{"TestDirect": 1, "TestHelper": 1}) {
		t.Errorf("want one direct-write and one helper-write P004, got %v", counts)
	}
}

func TestAC2_AnalyzeReadOnlySetupSuiteStateRemainsConvertible(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	// Positive control: absence of all P004 analysis must not satisfy this test.
	// Comparing the two samples proves the rule distinguishes writes from reads.
	write := analyzeFixture(t, binary, "setupwrite", true)
	requireCode(t, write, 0)
	writeReport := publicReport(t, write)
	if got := len(suiteRuleFindings(t, writeReport, "P004", "report", "SetupWriteSuite")); got != 2 {
		t.Errorf("write control must produce two P004 findings; got %d", got)
	}
	suiteRuleSuite(t, writeReport, "SetupWriteSuite", false)
	read := analyzeFixture(t, binary, "setupread", true)
	requireCode(t, read, 0)
	readReport := publicReport(t, read)
	if got := suiteRuleFindings(t, readReport, "P004", "report", "SetupReadSuite"); len(got) != 0 {
		t.Errorf("read-only setup state produced P004: %v", got)
	}
	suiteRuleSuite(t, readReport, "SetupReadSuite", true)
}

func TestAC3_AnalyzeSideEffectBlocksOnlyReadingTest(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	r := analyzeFixture(t, binary, "sideeffect", true)
	// Decode even when the exit code is wrong to expose missing rule assertions.
	if r.code != 1 {
		t.Errorf("P006 exit = %d, want 1; stderr=%s", r.code, r.stderr)
	}
	report := publicReport(t, r)
	s := suiteRuleSuite(t, report, "SideEffectSuite", true)
	findings := suiteRuleFindings(t, report, "P006", "blocks-parallel", "SideEffectSuite")
	if len(findings) != 1 {
		t.Errorf("want only TestSecond P006, got %v", findings)
	} else if got := reportString(t, findings[0], "test"); got != "TestSecond" {
		t.Errorf("P006 test = %s, want TestSecond", got)
	}
	got := map[string]bool{}
	for _, m := range reportObjects(t, s["tests"]) {
		got[reportString(t, m, "name")] = reportBool(t, m, "can_run_in_parallel")
	}
	want := map[string]bool{"TestFirst": true, "TestSecond": false, "TestIndependent": true, "TestSetupRead": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parallel eligibility = %v, want %v", got, want)
	}
}

func TestAC4_AnalyzeMisspelledHooksWereSilentlySkipped(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	r := analyzeFixture(t, binary, "hookspelling", true)
	requireCode(t, r, 0)
	report := publicReport(t, r)
	suiteRuleSuite(t, report, "HookSpellingSuite", false)
	findings := suiteRuleFindings(t, report, "P009", "report", "HookSpellingSuite")
	// Positions identify the offending declaration without requiring a helper
	// method to be represented as a test in the finding's subject.
	source, err := os.ReadFile("../../testdata/analyze/hookspelling/sample_test.go")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(source), "\n")
	want := map[string]string{"SetUpTest": "SetupTest", "TeardownTest": "TearDownTest", "Setuptest": "SetupTest", "SetupTst": "SetupTest", "SetupTestx": "SetupTest", "SetupTesx": "SetupTest"}
	counts := map[string]int{}
	for _, f := range findings {
		pos := reportPositionString(t, f)
		name := ""
		if pos.Line <= len(lines) {
			for candidate := range want {
				if strings.Contains(lines[pos.Line-1], ") "+candidate+"(") {
					name = candidate
				}
			}
		}
		if name == "" {
			t.Errorf("unexpected P009 on exact hook or unrelated method: %v", f)
			continue
		}
		counts[name]++
		reason := reportString(t, f, "reason")
		lower := strings.ToLower(reason)
		if !strings.Contains(lower, "silently skipped") || !strings.Contains(lower, "testify") || !strings.Contains(reason, want[name]) {
			t.Errorf("P009 reason must explain silently skipped testify hook %s: %q", want[name], reason)
		}
	}
	for name := range want {
		if counts[name] != 1 {
			t.Errorf("%s P009 count = %d, want 1", name, counts[name])
		}
	}
	if len(findings) != len(want) {
		t.Errorf("P009 count = %d, want %d", len(findings), len(want))
	}
}

func TestAC5_AnalyzeSuiteRulesHaveDocumentationAndStableReports(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, rule := range []string{"P004", "P006", "P009"} {
		data, err := os.ReadFile(filepath.Join("../../docs/rules", rule+".md"))
		if err != nil {
			t.Errorf("missing %s documentation: %v", rule, err)
		} else if len(bytes.TrimSpace(data)) == 0 {
			t.Errorf("%s documentation is empty", rule)
		}
	}
	// Existing sample behavior remains covered by the earlier acceptance tests.
	for _, tc := range []struct {
		sample string
		code   int
	}{
		{"clean", 0}, {"mixed", 1}, {"mock", 0}, {"teardown", 0}, {"custombase", 0}, {"indirecthook", 0}, {"hookargument", 0},
		{"setupwrite", 0}, {"setupread", 0}, {"sideeffect", 1}, {"hookspelling", 0},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			root := filepath.Join("../../testdata/analyze", tc.sample)
			before := snapshot(t, root)
			for _, jsonOutput := range []bool{true, false} {
				first := analyzeFixture(t, binary, tc.sample, jsonOutput)
				if first.code != tc.code {
					t.Errorf("exit = %d, want %d; stderr=%s", first.code, tc.code, first.stderr)
				}
				second := analyzeFixture(t, binary, tc.sample, jsonOutput)
				if first != second {
					t.Error("repeated analysis must be byte-identical")
				}
				if jsonOutput {
					publicReport(t, first)
				}
			}
			if !reflect.DeepEqual(before, snapshot(t, root)) {
				t.Error("analysis modified sample files")
			}
		})
	}
}

// newRuleReport uses the command's public interface, and checks that analysis
// stays read-only and produces deterministic JSON even for blocking findings.
func newRuleReport(t *testing.T, binary, sample string, code int) map[string]any {
	t.Helper()
	path := filepath.Join("../../testdata/analyze", sample)
	before := snapshot(t, path)
	r := analyzeFixture(t, binary, sample, true)
	if r.code != code {
		t.Errorf("%s exit = %d, want %d; stdout=%s stderr=%s", sample, r.code, code, r.stdout, r.stderr)
	}
	if again := analyzeFixture(t, binary, sample, true); again != r {
		t.Errorf("%s analysis must be deterministic: first=%+v second=%+v", sample, r, again)
	}
	if !reflect.DeepEqual(before, snapshot(t, path)) {
		t.Errorf("analysis modified %s sources", sample)
	}
	return publicReport(t, r)
}

func ruleSubjects(t *testing.T, report map[string]any, rule, severity string) map[string]map[string]any {
	t.Helper()
	found := map[string]map[string]any{}
	for _, f := range reportObjects(t, report["findings"]) {
		if reportString(t, f, "rule_id") != rule {
			continue
		}
		if got := reportString(t, f, "severity"); got != severity {
			t.Errorf("%s severity = %q, want %q", rule, got, severity)
		}
		subject := reportString(t, f, "test")
		if suite := reportString(t, f, "suite"); suite != "" {
			subject = suite + "." + subject
		}
		reportPositionString(t, f)
		if strings.TrimSpace(reportString(t, f, "reason")) == "" {
			t.Errorf("%s %s must explain the failure", rule, subject)
		}
		found[subject] = f
	}
	return found
}

func requireRuleSubjects(t *testing.T, found map[string]map[string]any, want ...string) {
	t.Helper()
	var names []string
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	sort.Strings(want)
	if !reflect.DeepEqual(names, want) {
		t.Errorf("rule subjects = %v, want %v", names, want)
	}
}

func TestAC1_AnalyzeParentFixtureReportsError(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "fixturewrongt", 1)
	found := ruleSubjects(t, report, "P008", "error")
	requireRuleSubjects(t, found, "TestParentAssert", "TestParentRequire", "FixtureSuite.TestParentSuiteAssertion")
	for subject, f := range found {
		fix := strings.ToLower(reportString(t, f, "suggested_fix"))
		if !strings.Contains(fix, "subtest") || !strings.Contains(fix, "t") || !(strings.Contains(fix, "build") || strings.Contains(fix, "creat") || strings.Contains(fix, "construct")) {
			t.Errorf("%s fix must say to build the fixture from the subtest's t: %q", subject, fix)
		}
	}
	text := analyzeFixture(t, binary, "fixturewrongt", false)
	requireCode(t, text, 1)
	if !strings.Contains(text.stdout, "P008") || !strings.Contains(text.stdout, "error") {
		t.Errorf("text must report P008 as error: %s", text.stdout)
	}
}

func TestAC2_AnalyzeChildFixtureUsesOwnT(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	// Positive control prevents a missing P008 implementation from passing.
	control := newRuleReport(t, binary, "fixturewrongt", 1)
	requireRuleSubjects(t, ruleSubjects(t, control, "P008", "error"), "TestParentAssert", "TestParentRequire", "FixtureSuite.TestParentSuiteAssertion")
	report := newRuleReport(t, binary, "fixtureownt", 0)
	if found := ruleSubjects(t, report, "P008", "error"); len(found) != 0 {
		t.Errorf("fixtures built from each child's own t must not trigger P008: %v", found)
	}
}

func TestAC3_AnalyzeParallelChildrenCaptureParentResource(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "parallelshared", 1)
	found := ruleSubjects(t, report, "P010", "blocks-parallel")
	requireRuleSubjects(t, found, "TestParentDefer")
	for _, test := range reportObjects(t, report["tests"]) {
		if reportString(t, test, "name") == "TestParentResource" && !reportBool(t, test, "can_run_in_parallel") {
			t.Error("read-only parent resource must remain eligible")
		}
	}
	for subject, f := range found {
		advice := strings.ToLower(reportString(t, f, "reason") + " " + reportString(t, f, "suggested_fix"))
		if !strings.Contains(advice, "parallel") || !(strings.Contains(advice, "must not") || strings.Contains(advice, "no t.parallel") || strings.Contains(advice, "avoid") || strings.Contains(advice, "remove")) {
			t.Errorf("%s must advise against t.Parallel in children: %q", subject, advice)
		}
		fix := strings.ToLower(reportString(t, f, "suggested_fix"))
		if !strings.Contains(fix, "resource") || !(strings.Contains(fix, "child") || strings.Contains(fix, "subtest")) || !(strings.Contains(fix, "creat") || strings.Contains(fix, "build")) {
			t.Errorf("%s must advise creating the resource per child: %q", subject, fix)
		}
	}
}

func TestAC4_AnalyzeSharedDatabaseWritesBlockParallel(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "dbwrite", 1)
	found := ruleSubjects(t, report, "P011", "blocks-parallel")
	requireRuleSubjects(t, found, "TestExec", "TestExecContext", "DatabaseSuite.TestWrite")
	for subject, f := range found {
		advice := strings.ToLower(reportString(t, f, "reason") + " " + reportString(t, f, "suggested_fix"))
		if !strings.Contains(advice, "parallel") || !(strings.Contains(advice, "must not") || strings.Contains(advice, "no t.parallel") || strings.Contains(advice, "avoid") || strings.Contains(advice, "remove") || strings.Contains(advice, "do not")) {
			t.Errorf("%s must advise against t.Parallel: %q", subject, advice)
		}
		fix := strings.ToLower(reportString(t, f, "suggested_fix"))
		if !strings.Contains(fix, "transaction") || !strings.Contains(fix, "test") || !strings.Contains(fix, "go-txdb") || !strings.Contains(fix, "template") {
			t.Errorf("%s must recommend a transaction per test (go-txdb) or template databases: %q", subject, fix)
		}
	}
	for _, test := range reportObjects(t, report["tests"]) {
		if name := reportString(t, test, "name"); name == "TestExec" || name == "TestExecContext" {
			if reportBool(t, test, "can_run_in_parallel") {
				t.Errorf("%s must not be eligible for t.Parallel", name)
			}
		}
	}
	s := suiteRuleSuite(t, report, "DatabaseSuite", true)
	for _, test := range reportObjects(t, s["tests"]) {
		if reportString(t, test, "name") == "TestWrite" && reportBool(t, test, "can_run_in_parallel") {
			t.Error("DatabaseSuite.TestWrite must not be eligible for t.Parallel")
		}
	}
}

func TestAnalyzeRelativePathWritesBlockParallel(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "relpath", 1)
	found := ruleSubjects(t, report, "P013", "blocks-parallel")
	requireRuleSubjects(t, found, "TestWritesRelative", "TestRemovesThroughHelper", "TestJoinsRelative", "TestWritesUnderRelativeDir", "TestWritesThroughPathVariable")
	for subject, f := range found {
		if !strings.Contains(reportString(t, f, "suggested_fix"), "t.TempDir()") {
			t.Errorf("%s must suggest t.TempDir(): %v", subject, f)
		}
	}
	for _, test := range reportObjects(t, report["tests"]) {
		name := reportString(t, test, "name")
		want := name == "TestWritesTempDir" || name == "TestReadsRelative" || name == "TestWritesNameUnderTempDir"
		if reportBool(t, test, "can_run_in_parallel") != want {
			t.Errorf("%s can_run_in_parallel = %v, want %v", name, !want, want)
		}
	}
	text := analyzeFixture(t, binary, "relpath", false)
	if !strings.Contains(text.stdout, `P013 blocks-parallel TestRemovesThroughHelper (testdata/analyze/relpath/sample_test.go:19:21): calls remove with relative path "app"`) {
		t.Errorf("text output must name the helper and path:\n%s", text.stdout)
	}
}

func TestAC5_AnalyzeReadOnlyDatabaseAndNewRuleDocumentation(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "dbreadonly", 0)
	if found := ruleSubjects(t, report, "P011", "blocks-parallel"); len(found) != 0 {
		t.Errorf("Query, QueryRow and Ping must not trigger P011: %v", found)
	}
	for _, tc := range []struct{ sample, rule, severity string }{
		{"fixturewrongt", "P008", "error"},
		{"parallelshared", "P010", "blocks-parallel"},
		{"dbwrite", "P011", "blocks-parallel"},
		{"relpath", "P013", "blocks-parallel"},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			report := newRuleReport(t, binary, tc.sample, 1)
			found := ruleSubjects(t, report, tc.rule, tc.severity)
			if len(found) == 0 {
				t.Errorf("expected %s findings to verify documentation links", tc.rule)
			}
			want := "docs/rules/" + tc.rule + ".md"
			for _, f := range found {
				if got := reportString(t, f, "rule_url"); got != want {
					t.Errorf("%s rule_url = %q, want %q", tc.rule, got, want)
				}
			}
			data, err := os.ReadFile(filepath.Join("../..", want))
			if err != nil {
				t.Errorf("missing %s documentation: %v", tc.rule, err)
			} else if len(bytes.TrimSpace(data)) == 0 {
				t.Errorf("%s documentation must not be empty", tc.rule)
			}
		})
	}
}

// safetyCallPosition locates the call expression, rather than its containing
// test or helper declaration. Columns are byte columns as in go/token.
func safetyCallPosition(t *testing.T, sample, function, call string) reportPosition {
	t.Helper()
	file := "testdata/analyze/" + sample + "/sample_test.go"
	data, err := os.ReadFile(filepath.Join("../..", file))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	start := strings.Index(source, function)
	if start < 0 {
		t.Fatalf("fixture %s lacks function %q", sample, function)
	}
	offset := strings.Index(source[start:], call)
	if offset < 0 {
		t.Fatalf("fixture %s function %s lacks call %s", sample, function, call)
	}
	offset += start
	line := strings.Count(source[:offset], "\n") + 1
	column := offset - strings.LastIndex(source[:offset], "\n")
	return reportPosition{File: file, Line: line, Column: column}
}

func safetyFinding(t *testing.T, report map[string]any, rule, suite, test, child string, pos reportPosition, call, variable, helper string) {
	t.Helper()
	var matches []map[string]any
	for _, f := range reportObjects(t, report["findings"]) {
		if reportString(t, f, "rule_id") != rule || reportString(t, f, "suite") != suite {
			continue
		}
		subject := reportString(t, f, "test")
		// The contract requires a separate subject for a subtest but does not
		// prescribe its separator.
		if child == "" && subject != test {
			continue
		}
		if child != "" && (subject == test || !strings.Contains(subject, test) || !strings.Contains(subject, child)) {
			continue
		}
		if reportPositionString(t, f) == pos {
			matches = append(matches, f)
		}
	}
	if len(matches) != 1 {
		t.Errorf("%s %s.%s child=%q at %+v: want one finding, got %d", rule, suite, test, child, pos, len(matches))
		return
	}
	f := matches[0]
	severity := "blocks-parallel"
	if rule == "P007" {
		severity = "warning"
	}
	if got := reportString(t, f, "severity"); got != severity {
		t.Errorf("%s severity=%q, want %s", rule, got, severity)
	}
	reason := reportString(t, f, "reason")
	for _, text := range []string{call, variable, helper} {
		if text != "" && !strings.Contains(reason, text) {
			t.Errorf("%s reason %q must name %q", rule, reason, text)
		}
	}
	if helper != "" && rule != "P007" && !strings.Contains(reason, "via helper") {
		t.Errorf("indirect %s reason must describe helper route: %q", rule, reason)
	}
	if helper == "" && strings.Contains(reason, "via helper") {
		t.Errorf("direct call has helper route: %q", reason)
	}
	fix := strings.ToLower(reportString(t, f, "suggested_fix"))
	if strings.TrimSpace(fix) == "" || rule == "P001" && !strings.Contains(fix, "parameter") {
		t.Errorf("%s fix must describe remediation (environment configuration as a parameter): %q", rule, fix)
	}
	if got := reportString(t, f, "rule_url"); got != "docs/rules/"+rule+".md" {
		t.Errorf("rule URL=%q", got)
	}
}

func safetyEligibility(t *testing.T, report map[string]any, want bool) {
	t.Helper()
	for _, test := range reportObjects(t, report["tests"]) {
		if got := reportBool(t, test, "can_run_in_parallel"); got != want {
			t.Errorf("%s parallel=%v, want %v", test["name"], got, want)
		}
	}
	for _, suite := range reportObjects(t, report["suites"]) {
		for _, test := range reportObjects(t, suite["tests"]) {
			if got := reportBool(t, test, "can_run_in_parallel"); got != want {
				t.Errorf("%s.%s parallel=%v, want %v", suite["name"], test["name"], got, want)
			}
		}
	}
}

func safetyProcessMatrix(t *testing.T, sample, rule string, operations []struct{ name, call, variable string }) {
	t.Helper()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, sample, 1)
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			for _, suite := range []string{"", "SafetySuite"} {
				declaration := "func TestDirect" + op.name + "("
				call := op.call
				if suite != "" {
					declaration = "func (s *SafetySuite) TestDirect" + op.name + "("
					call = strings.ReplaceAll(call, "t.", "s.T().")
				}
				pos := safetyCallPosition(t, sample, declaration, call)
				// Reasons use the API name, independent of the suite receiver spelling.
				safetyFinding(t, report, rule, suite, "TestDirect"+op.name, "", pos, op.call, op.variable, "")
				pos = safetyCallPosition(t, sample, "func helper"+op.name+"(", op.call)
				safetyFinding(t, report, rule, suite, "TestHelper"+op.name, "", pos, op.call, op.variable, "helper"+op.name)
			}
			suitePos := safetyCallPosition(t, sample, "func (s *SafetySuite) TestSub"+op.name+"(", op.call)
			safetyFinding(t, report, rule, "SafetySuite", "TestSub"+op.name, "direct", suitePos, op.call, op.variable, "")
			suitePos = safetyCallPosition(t, sample, "func helper"+op.name+"(", op.call)
			safetyFinding(t, report, rule, "SafetySuite", "TestSub"+op.name, "helper", suitePos, op.call, op.variable, "helper"+op.name)
			pos := safetyCallPosition(t, sample, "func TestSub"+op.name+"(", op.call)
			safetyFinding(t, report, rule, "", "TestSub"+op.name, "direct", pos, op.call, op.variable, "")
			pos = safetyCallPosition(t, sample, "func helper"+op.name+"(", op.call)
			safetyFinding(t, report, rule, "", "TestSub"+op.name, "helper", pos, op.call, op.variable, "helper"+op.name)
		})
	}
	first := operations[0]
	pos := safetyCallPosition(t, sample, "func helper"+first.name+"(", first.call)
	safetyFinding(t, report, rule, "", "TestRecursive", "", pos, first.call, first.variable, "helper"+first.name)
	safetyEligibility(t, report, false)
}

func TestAC1_EnvironmentCallsFollowHelpersAndHaveSubtestFindings(t *testing.T) {
	t.Parallel()
	safetyProcessMatrix(t, "safetyenv", "P001", []struct{ name, call, variable string }{
		{"Set", "os.Setenv", "REWARD_TTL"}, {"TSet", "t.Setenv", "T_TTL"},
		{"Unset", "os.Unsetenv", "OLD_TTL"}, {"Clear", "os.Clearenv", ""},
	})
	binary := buildUnsuite(t)
	report := publicReport(t, analyzeFixture(t, binary, "safetyenv", true))
	for _, variable := range []string{"FIRST", "SECOND"} {
		pos := safetyCallPosition(t, "safetyenv", "func twoSites(", "os.Setenv(\""+variable+"\"")
		safetyFinding(t, report, "P001", "", "TestTwoSites", "", pos, "os.Setenv", variable, "twoSites")
	}
	count := 0
	for _, f := range reportObjects(t, report["findings"]) {
		if reportString(t, f, "test") == "TestTwoSites" && reportString(t, f, "rule_id") == "P001" {
			count++
		}
		if reportString(t, f, "rule_id") == "P002" {
			t.Errorf("environment change must not emit P002: %v", f)
		}
	}
	if count != 2 {
		t.Errorf("two distinct helper call sites reached twice: got %d P001, want 2", count)
	}
}

func TestAC2_DirectoryCallsFollowHelpersAndHaveSubtestFindings(t *testing.T) {
	t.Parallel()
	safetyProcessMatrix(t, "safetydir", "P002", []struct{ name, call, variable string }{
		{"OS", "os.Chdir", ""}, {"T", "t.Chdir", ""},
	})
}

func TestAC3_ExactRepeatableTrustOnlySuppressesUnknownPackageWarnings(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pkg := "github.com/Go-Unsuite/unsuite/testdata/analyze/safetyexternal"
	analyze := func(sample string, trust ...string) map[string]any {
		t.Helper()
		args := []string{"analyze", "--json"}
		for _, path := range trust {
			args = append(args, "--trust="+path)
		}
		r := runUnsuite(t, binary, root, "0", append(args, "./testdata/analyze/"+sample)...)
		wantCode := 0
		if sample == "safetytruststate" {
			wantCode = 1
		}
		if r.code != wantCode {
			t.Errorf("exit=%d want %d; stdout=%s stderr=%s", r.code, wantCode, r.stdout, r.stderr)
		}
		return publicReport(t, r)
	}
	for _, trust := range [][]string{nil, {"github.com/Go-Unsuite/unsuite/testdata/analyze"}, {pkg + "/child"}} {
		report := analyze("safetytrust", trust...)
		safetyFinding(t, report, "P007", "", "TestDirect", "", safetyCallPosition(t, "safetytrust", "func TestDirect(", "external.Touch"), pkg, "", "")
		safetyFinding(t, report, "P007", "", "TestHelper", "", safetyCallPosition(t, "safetytrust", "func helper(", "external.Touch"), pkg, "", "helper")
		safetyFinding(t, report, "P007", "", "TestSub", "child", safetyCallPosition(t, "safetytrust", "func TestSub(", "external.Touch"), pkg, "", "")
		safetyFinding(t, report, "P007", "ExternalSuite", "TestDirect", "", safetyCallPosition(t, "safetytrust", "func (s *ExternalSuite) TestDirect(", "external.Touch"), pkg, "", "")
		safetyFinding(t, report, "P007", "ExternalSuite", "TestHelper", "", safetyCallPosition(t, "safetytrust", "func helper(", "external.Touch"), pkg, "", "helper")
		safetyEligibility(t, report, false)
	}
	trusted := analyze("safetytrust", "unrelated.invalid/pkg", pkg)
	if got := ruleSubjects(t, trusted, "P007", "warning"); len(got) != 0 {
		t.Errorf("exact trusted package still warns: %v", got)
	}
	safetyEligibility(t, trusted, true)
	for _, trust := range [][]string{nil, {pkg}} {
		report := analyze("safetytruststate", trust...)
		for _, rule := range []string{"P001", "P002"} {
			if got := ruleSubjects(t, report, rule, "blocks-parallel"); len(got) != 1 {
				t.Errorf("trust=%v must retain one %s reached in external source, got %v", trust, rule, got)
			}
		}
		safetyEligibility(t, report, false)
	}
	// When both packages are explicitly analyzed, their calls are known.
	r := runUnsuite(t, binary, root, "0", "analyze", "--json", "./testdata/analyze/safetytrust", "./testdata/analyze/safetyexternal")
	requireCode(t, r, 0)
	known := publicReport(t, r)
	if got := ruleSubjects(t, known, "P007", "warning"); len(got) != 0 {
		t.Errorf("analyzed package must not warn: %v", got)
	}
}

func TestAC4_CleanTestsStayParallelAndSharedWritesUseP012(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	clean := newRuleReport(t, binary, "safetyclean", 0)
	if got := reportObjects(t, clean["findings"]); len(got) != 0 {
		t.Errorf("clean suite, ordinary test and subtest have findings: %v", got)
	}
	safetyEligibility(t, clean, true)
	mixed := newRuleReport(t, binary, "mixed", 1)
	found := ruleSubjects(t, mixed, "P012", "blocks-parallel")
	requireRuleSubjects(t, found, "MixedSuite.TestShared")
	if f, ok := found["MixedSuite.TestShared"]; ok {
		if got := reportString(t, f, "reason"); got != "Write to shared package variable shared can race with other tests." {
			t.Errorf("shared-write reason changed: %q", got)
		}
		if got := reportString(t, f, "suggested_fix"); got != "Move shared into per-test state and pass that state explicitly to helpers." {
			t.Errorf("shared-write fix changed: %q", got)
		}
	}
	for _, f := range reportObjects(t, mixed["findings"]) {
		id := reportString(t, f, "rule_id")
		if id == "P003" || id == "P005" {
			t.Errorf("retired rule emitted: %v", f)
		}
		if reportString(t, f, "test") == "TestShared" && id == "P001" {
			t.Errorf("shared writes must use P012: %v", f)
		}
	}
}

func TestAC5_ParallelSafetyRuleDocumentationMatchesFindingURLs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ rule, topic string }{
		{"P001", "environment"}, {"P002", "director"}, {"P007", "trust"}, {"P012", "variable"},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			path := "docs/rules/" + tc.rule + ".md"
			data, err := os.ReadFile(filepath.Join("../..", path))
			if err != nil {
				t.Fatalf("finding URL %s must resolve: %v", path, err)
			}
			lower := strings.ToLower(string(data))
			if !strings.Contains(string(data), tc.rule) || !strings.Contains(lower, tc.topic) {
				t.Errorf("%s must document %s (%s): %s", path, tc.rule, tc.topic, data)
			}
		})
	}
}

func TestAC1_UpstreamFlakyChecksMergeIntoBothFormats(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	text := analyzeFixture(t, binary, "upstreamflaky", false)
	result := analyzeFixture(t, binary, "upstreamflaky", true)
	requireCode(t, text, 1)
	requireCode(t, result, 1)
	report := publicReport(t, result)
	for _, check := range []struct{ id, source string }{
		{"flakylint/sleepassert", "time.Sleep(time.Second)"},
		{"flakylint/hardport", "net.Listen("},
		{"P001", "t.Setenv("},
	} {
		found := false
		for _, f := range reportObjects(t, report["findings"]) {
			if reportString(t, f, "rule_id") != check.id {
				continue
			}
			found = true
			pos := reportPositionString(t, f)
			if pos.Line != upstreamSampleLine(t, "upstreamflaky", check.source) || pos.Column < 1 || !strings.HasSuffix(pos.File, "upstreamflaky/sample_test.go") {
				t.Errorf("%s location = %+v", check.id, pos)
			}
			if reportString(t, f, "severity") != "blocks-parallel" {
				t.Errorf("%s must block parallel execution: %v", check.id, f)
			}
			url := reportString(t, f, "rule_url")
			if strings.HasPrefix(check.id, "flakylint/") && !strings.HasPrefix(url, "https://github.com/malikov73/flakylint") {
				t.Errorf("tool documentation link = %q", url)
			}
			for _, value := range []string{check.id, "blocks-parallel", url, fmt.Sprintf("%s:%d:%d", pos.File, pos.Line, pos.Column)} {
				if !strings.Contains(text.stdout, value) {
					t.Errorf("text missing %q: %s", value, text.stdout)
				}
			}
		}
		if !found {
			t.Errorf("missing %s finding: %s", check.id, result.stdout)
		}
	}
	for _, test := range reportObjects(t, report["tests"]) {
		if reportBool(t, test, "can_run_in_parallel") {
			t.Errorf("flaky and process-state tests must remain sequential: %v", test)
		}
	}
}

func TestAC2_ExpectedActualWarningPreservesEligibility(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	run := func(jsonOutput bool) programResult {
		args := []string{"analyze"}
		if jsonOutput {
			args = append(args, "--json")
		}
		for _, pkg := range []string{"github.com/stretchr/testify/assert", "github.com/stretchr/testify/suite", "github.com/davecgh/go-spew/spew", "github.com/pmezard/go-difflib/difflib", "gopkg.in/yaml.v3"} {
			args = append(args, "--trust="+pkg)
		}
		return runUnsuite(t, binary, root, "0", append(args, "./testdata/analyze/upstreamassert")...)
	}
	text := run(false)
	result := run(true)
	requireCode(t, text, 0)
	requireCode(t, result, 0)
	report := publicReport(t, result)
	count := 0
	for _, f := range reportObjects(t, report["findings"]) {
		id := reportString(t, f, "rule_id")
		if strings.HasPrefix(id, "flakylint/") {
			t.Errorf("unexpected flaky violation: %v", f)
		}
		if id != "testifylint/expected-actual" {
			continue
		}
		count++
		if reportString(t, f, "severity") != "warning" {
			t.Errorf("want warning: %v", f)
		}
		url := reportString(t, f, "rule_url")
		if !strings.HasPrefix(url, "https://github.com/Antonboom/testifylint") {
			t.Errorf("documentation link = %q", url)
		}
		pos := reportPositionString(t, f)
		if pos.Line < 1 || pos.Column < 1 || !strings.HasSuffix(pos.File, "upstreamassert/sample_test.go") {
			t.Errorf("invalid source position: %+v", pos)
		}
		for _, value := range []string{id, "warning", url, fmt.Sprintf("%s:%d:%d", pos.File, pos.Line, pos.Column)} {
			if !strings.Contains(text.stdout, value) {
				t.Errorf("text missing %q", value)
			}
		}
	}
	if count != 2 {
		t.Errorf("expected ordinary and suite expected-actual findings, got %d: %s", count, result.stdout)
	}
	for _, test := range reportObjects(t, report["tests"]) {
		if !reportBool(t, test, "can_run_in_parallel") {
			t.Errorf("warning blocked test: %v", test)
		}
	}
	for _, suite := range reportObjects(t, report["suites"]) {
		if !reportBool(t, suite, "convertible") {
			t.Errorf("warning blocked conversion: %v", suite)
		}
		for _, method := range reportObjects(t, suite["tests"]) {
			if !reportBool(t, method, "can_run_in_parallel") {
				t.Errorf("warning blocked suite method: %v", method)
			}
		}
	}
}

func TestAC4_VettoolReportsSharedWritesAndImportedHelperLocations(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "unsuite-vet")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/unsuite-vet")
	build.Dir = root
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build vettool: %v: %s", err, out)
	}
	cmd := exec.CommandContext(ctx, "go", "vet", "-vettool="+binary, "./testdata/analyze/vetpositions")
	cmd.Dir = root
	cmd.Env = build.Env
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("want diagnostics exit 1, got %v: %s", err, out)
	}
	for _, want := range []string{
		`sample_test.go:11:2:.*P012`,
		`helper/helper.go:6:6:.*P001`,
	} {
		if !regexp.MustCompile(want).Match(out) {
			t.Errorf("want source diagnostic %q, got %s", want, out)
		}
	}
	for _, forbidden := range []string{"panic:", "P003", "P005", ":0:0:"} {
		if strings.Contains(string(out), forbidden) {
			t.Errorf("invalid vet output %q: %s", forbidden, out)
		}
	}
}

func TestAC5_SharedWritesDeduplicateAndSuiteEligibilityIsPackageLocal(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	result := runUnsuite(t, binary, root, "0", "analyze", "--json", "./testdata/analyze/sharedparallel", "./testdata/analyze/eligibilitybad", "./testdata/analyze/eligibilitygood")
	requireCode(t, result, 1)
	report := publicReport(t, result)
	counts := map[string]int{}
	upstreamCount := 0
	for _, f := range reportObjects(t, report["findings"]) {
		id := reportString(t, f, "rule_id")
		if id == "P012" {
			counts[reportString(t, f, "test")]++
		}
		if id == "flakylint/parallelglobal" {
			upstreamCount++
			pos := reportPositionString(t, f)
			if reportString(t, f, "test") != "TestParallelParen" || pos.Line != 24 || pos.Column != 2 {
				t.Errorf("upstream must report only the non-overlapping parallel target, got %v", f)
			}
			if reportString(t, f, "severity") != "blocks-parallel" {
				t.Errorf("upstream severity: %v", f)
			}
		}
		if id == "P003" || id == "P005" {
			t.Errorf("retired rule emitted: %v", f)
		}
	}
	for _, name := range []string{"TestSequential", "TestParallel", "TestParallelMap", "TestParallelParen", "TestSequentialParen"} {
		if counts[name] != 1 {
			t.Errorf("%s P012 count=%d, want 1", name, counts[name])
		}
	}
	if upstreamCount != 1 {
		t.Errorf("want one upstream parallelglobal finding at its distinct source position, got %d", upstreamCount)
	}
	seen := 0
	for _, suite := range reportObjects(t, report["suites"]) {
		if reportString(t, suite, "name") != "SameSuite" {
			continue
		}
		seen++
		good := strings.HasSuffix(reportString(t, suite, "package"), "/eligibilitygood")
		if reportBool(t, suite, "convertible") != good {
			t.Errorf("conversion must remain package local: %v", suite)
		}
		for _, method := range reportObjects(t, suite["tests"]) {
			if reportBool(t, method, "can_run_in_parallel") != good {
				t.Errorf("parallel eligibility must remain package local: %v", method)
			}
		}
	}
	if seen != 2 {
		t.Errorf("want two SameSuite packages, got %d", seen)
	}
}

func upstreamSampleLine(t *testing.T, sample, text string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../testdata/analyze", sample, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, text) {
			return i + 1
		}
	}
	t.Fatalf("fixture %s lacks %q", sample, text)
	return 0
}

func TestPointerWritesReachCallingTests(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "pointerwrites", 1)
	requireRuleSubjects(t, ruleSubjects(t, report, "P012", "blocks-parallel"), "TestDirect", "TestViaPointer", "TestPointerParameter", "TestPointerArgument", "TestForwardedPointer", "TestPointerMethodExpression", "TestPointerDereference")
	text := analyzeFixture(t, binary, "pointerwrites", false)
	requireCode(t, text, 1)
	for _, name := range []string{"TestViaPointer", "TestPointerParameter", "TestPointerArgument", "TestForwardedPointer"} {
		if !strings.Contains(text.stdout, "P012 blocks-parallel "+name) {
			t.Errorf("missing caller %s: %s", name, text.stdout)
		}
	}
}

func TestParallelizeOutputPassesAnalyze(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, fixture := range []string{"readonlycapture", "capturewrites"} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			dir := migrationRepository(t, "../../testdata/analyze/"+fixture+"/sample_test.go")
			requireCode(t, runUnsuite(t, binary, dir, "0", "analyze", "."), 0)
			requireCode(t, runUnsuite(t, binary, dir, "0", "migrate", "--parallelize", "--write", "."), 0)
			requireCode(t, runUnsuite(t, binary, dir, "0", "analyze", "."), 0)
			data, err := os.ReadFile(filepath.Join(dir, "sample_test.go"))
			if err != nil {
				t.Fatal(err)
			}
			want := 2
			if fixture == "capturewrites" {
				want = 1
			}
			if got := strings.Count(string(data), "\t\tt.Parallel()"); got != want {
				t.Errorf("parallel children = %d, want %d:\n%s", got, want, data)
			}
		})
	}
}

func TestParallelCapturedWrites(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/analyze/capturewrites/sample_test.go")
	file := filepath.Join(dir, "sample_test.go")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("func(t *testing.T) {"), []byte("func(t *testing.T) { t.Parallel();"))
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	result := runUnsuite(t, binary, dir, "0", "analyze", "--json", ".")
	requireCode(t, result, 1)
	requireRuleSubjects(t, ruleSubjects(t, publicReport(t, result), "P010", "blocks-parallel"), "TestAssign", "TestIndex", "TestAppend", "TestIncrement", "TestAddress")
}

func TestDeferredCancelResources(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	report := newRuleReport(t, binary, "deferredcancel", 1)
	requireRuleSubjects(t, ruleSubjects(t, report, "P010", "blocks-parallel"), "TestDeferredCancel", "TestDeferredCancelAliases", "TestDeferredCancelValueSpec")
	for _, f := range reportObjects(t, report["findings"]) {
		if reportString(t, f, "rule_id") == "P010" && !strings.Contains(reportString(t, f, "reason"), "resource ctx") {
			t.Errorf("expected ctx resource: %v", f)
		}
	}
	text := analyzeFixture(t, binary, "deferredcancel", false)
	requireCode(t, text, 1)
	if !strings.Contains(text.stdout, "P010 blocks-parallel TestDeferredCancel") {
		t.Errorf("missing deferred-cancel finding: %s", text.stdout)
	}
	dir := migrationRepository(t, "../../testdata/analyze/deferredcancel/sample_test.go")
	path := filepath.Join(dir, "sample_test.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("\t\tt.Parallel()\n"), nil)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	requireCode(t, runUnsuite(t, binary, dir, "0", "migrate", "--parallelize", "--write", "."), 0)
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\t\tt.Parallel()") {
		t.Errorf("deferred-cancel children must stay sequential:\n%s", data)
	}
	requireCode(t, runUnsuite(t, binary, dir, "0", "analyze", "."), 0)
}

func TestHelperCleanupDoesNotTriggerP010(t *testing.T) {
	t.Parallel()
	report := newRuleReport(t, buildUnsuite(t), "helpercleanup", 1)
	if found := ruleSubjects(t, report, "P010", "blocks-parallel"); len(found) != 0 {
		t.Errorf("helper cleanup must outlive parallel children: %v", found)
	}
}
