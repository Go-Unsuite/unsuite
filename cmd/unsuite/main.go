// Command unsuite parses settings for suite analysis and migration.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Go-Unsuite/unsuite/internal/analysis"
	"github.com/Go-Unsuite/unsuite/internal/load"
	"github.com/Go-Unsuite/unsuite/internal/model"
)

type options struct {
	Summary     bool          `json:"summary"`
	Limit       int           `json:"limit"`
	Offset      int           `json:"offset"`
	Rule        string        `json:"rule"`
	Jobs        int           `json:"jobs"`
	Shuffle     string        `json:"shuffle"`
	Timeout     time.Duration `json:"timeout"`
	Progress    bool          `json:"progress"`
	Timings     bool          `json:"timings"`
	metrics     timings
	Command     string   `json:"command"`
	DryRun      bool     `json:"dry-run"`
	Write       bool     `json:"write"`
	JSON        bool     `json:"json"`
	Verify      bool     `json:"verify"`
	Count       int      `json:"count"`
	Trust       []string `json:"trust"`
	Suite       string   `json:"suite"`
	Parallelize bool     `json:"parallelize"`
	Assert      string   `json:"assert"`
	Style       string   `json:"style"`
}

const usage = "Usage: unsuite <analyze|migrate> [settings] [packages]\n"
const help = usage + `
Analyze testify suites and migrate them to plain, parallel-safe Go tests.
Package patterns default to ./...; flags go before patterns.

Examples:
  unsuite analyze --summary ./...
  unsuite analyze --json --summary ./...
  unsuite migrate ./...
  unsuite migrate --write --verify --progress ./...

Use unsuite <command> --help for flags, or unsuite --version for build details.
`

var errBlockers = errors.New("analysis has blockers")

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(os.Stdout, help)
		return 0
	}
	if len(args) == 1 && args[0] == "--version" {
		version := "devel"
		revision := "unknown"
		if info, ok := debug.ReadBuildInfo(); ok {
			if info.Main.Version != "" {
				version = info.Main.Version
			}
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					revision = setting.Value
				}
				if setting.Key == "vcs.modified" && setting.Value == "true" {
					revision += "+dirty"
				}
			}
		}
		fmt.Fprintf(os.Stdout, "unsuite %s (%s; %s)\n", version, runtime.Version(), revision)
		return 0
	}
	if len(args) == 0 || (args[0] != "analyze" && args[0] != "migrate") {
		reportError(args, fmt.Errorf("expected analyze or migrate"))
		fmt.Fprint(os.Stderr, help)
		return 2
	}
	if err := execute(args); err != nil {
		if errors.Is(err, errBlockers) {
			return 1
		}
		reportError(args, err)
		return 2
	}
	return 0
}

func execute(args []string) error {
	o := options{Command: args[0], Count: 1, Jobs: 1, Shuffle: "on", Assert: "testify", Style: "fixture", Trust: []string{}}
	f := flag.NewFlagSet(o.Command, flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	f.Usage = func() { fmt.Fprint(os.Stderr, usage); f.PrintDefaults() }
	f.BoolVar(&o.JSON, "json", false, "print JSON")
	f.BoolVar(&o.Summary, "summary", false, "group findings and print concise outcomes (omit diffs and discovery details)")
	f.IntVar(&o.Limit, "limit", 50, "maximum diagnostic groups in a summary page (0 means all); requires --summary")
	f.IntVar(&o.Offset, "offset", 0, "skip diagnostic groups in a summary; requires --summary")
	f.StringVar(&o.Rule, "rule", "", "exact rule ID to show in summary findings; requires --summary")
	f.BoolVar(&o.Progress, "progress", false, "print phase and verification progress on stderr")
	f.BoolVar(&o.Timings, "timings", false, "print stage_seconds JSON on stderr")
	f.DurationVar(&o.Timeout, "timeout", 0, "overall time limit, for example 5m (0 means no limit)")
	f.Func("trust", "trusted package (repeatable)", func(value string) error { o.Trust = append(o.Trust, value); return nil })
	if o.Command == "migrate" {
		f.BoolVar(&o.Verify, "verify", false, "migrate only: verify results")
		f.Func("count", "whole number 1 or more", func(value string) error {
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return fmt.Errorf("count must be a whole number 1 or more")
			}
			o.Count = n
			return nil
		})
		f.StringVar(&o.Suite, "suite", "", "suite pattern")
		f.BoolVar(&o.Parallelize, "parallelize", false, "add t.Parallel() to safe ordinary tests and their subtests")
		f.StringVar(&o.Assert, "assert", o.Assert, "testify or stdlib")

		f.BoolVar(&o.DryRun, "dry-run", true, "preview migration")
		f.BoolVar(&o.Write, "write", false, "request migration writes")
		f.StringVar(&o.Style, "style", o.Style, "fixture (only supported style)")
		f.IntVar(&o.Jobs, "jobs", 1, "maximum packages verified concurrently; requires --verify")
		f.StringVar(&o.Shuffle, "shuffle", "on", "shuffle seed or on; requires --verify")
	}
	if err := f.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	for _, pattern := range f.Args() {
		if strings.HasPrefix(pattern, "-") {
			return fmt.Errorf("flags go before patterns: %q", pattern)
		}
	}
	given := map[string]bool{}
	f.Visit(func(value *flag.Flag) { given[value.Name] = true })
	if o.Limit < 0 || o.Offset < 0 {
		return fmt.Errorf("--limit and --offset must not be negative")
	}
	if !o.Summary {
		for _, name := range []string{"limit", "offset", "rule"} {
			if given[name] {
				return fmt.Errorf("--%s requires --summary", name)
			}
		}
	}
	if o.Timeout < 0 {
		return fmt.Errorf("--timeout must not be negative")
	}
	if o.Jobs < 1 {
		return fmt.Errorf("--jobs must be at least 1")
	}
	if o.Shuffle != "on" {
		if _, err := strconv.ParseInt(o.Shuffle, 10, 64); err != nil {
			return fmt.Errorf("--shuffle must be on or an integer seed")
		}
	}
	if !o.Verify {
		for _, name := range []string{"count", "jobs", "shuffle"} {
			if given[name] {
				return fmt.Errorf("--%s requires --verify", name)
			}
		}
	}
	if given["write"] && given["dry-run"] {
		return fmt.Errorf("--dry-run and --write cannot be used together")
	}
	if o.Write {
		o.DryRun = false
	}
	config, err := readConfig()
	if err != nil {
		return err
	}
	for key, value := range config {
		if !given[key] {
			if key == "assert" {
				o.Assert = value
			} else {
				o.Style = value
			}
		}
	}
	if err := validate("assert", o.Assert); err != nil {
		return err
	}
	if err := validate("style", o.Style); err != nil {
		return err
	}
	if o.Command == "migrate" && o.Style != "fixture" {
		return fmt.Errorf("--style=%s is not implemented; use fixture", o.Style)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if o.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.Timeout)
		defer cancel()
	}
	if o.Timings {
		o.metrics = timings{}
		defer func() { _ = json.NewEncoder(os.Stderr).Encode(map[string]any{"stage_seconds": o.metrics}) }()
	}
	if o.Command == "migrate" && !given["assert"] && config["assert"] == "" && terminal() {
		fmt.Fprintln(os.Stderr, "Using default assert=testify")
	}
	if o.Command == "analyze" {
		_, _, result, skipped, err := analyzeDir(ctx, "analyze", f.Args(), o.Trust, o)
		if err != nil {
			return err
		}
		result.Skipped = skipped
		if o.Summary {
			err = printAnalysisSummary(o, result)
		} else if o.JSON {
			err = json.NewEncoder(os.Stdout).Encode(result)
		} else {
			err = printReport(result)
			noteSkipped(skipped)
		}
		if err != nil {
			return err
		}
		if result.HasBlockers() || len(skipped) > 0 {
			return errBlockers
		}
		return nil
	}
	return migrate(ctx, o, f.Args())
}

// noteSkipped tells, on stderr, which packages were left out and why.
func noteSkipped(skipped []load.Skipped) {
	for _, s := range skipped {
		first, _, _ := strings.Cut(s.Error, "\n")
		fmt.Fprintf(os.Stderr, "skipped package %s: it does not load: %s\n", s.Package, first)
	}
}

func printReport(report *analysis.Report) error {
	var out strings.Builder
	position := func(p model.Position) string {
		return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
	}
	var subtests func([]model.Subtest, string)
	subtests = func(tests []model.Subtest, indent string) {
		for _, test := range tests {
			fmt.Fprintf(&out, "%ssubtest %s (%s)\n", indent, test.Name, position(test.Position))
			subtests(test.Subtests, indent+"  ")
		}
	}
	test := func(t model.Test, indent string) {
		fmt.Fprintf(&out, "%stest %s (%s)\n", indent, t.Name, position(t.Position))
		subtests(t.Subtests, indent+"  ")
	}
	for _, suite := range report.Suites {
		fmt.Fprintf(&out, "suite %s (%s) convertible=%t\n", suite.Name, position(suite.Position), suite.Convertible)
		for _, entry := range suite.EntryPoints {
			test(entry, "  entry point ")
		}
		for _, field := range suite.Fields {
			fmt.Fprintf(&out, "  field %s %s (%s)\n", field.Name, field.Type, position(field.Position))
		}
		for _, group := range []struct {
			name    string
			methods []model.Method
		}{{"hook", suite.Hooks}, {"helper", suite.Helpers}} {
			for _, method := range group.methods {
				fmt.Fprintf(&out, "  %s %s (%s) reads=%v writes=%v calls=%v\n", group.name, method.Name, position(method.Position), method.Reads, method.Writes, method.Calls)
			}
		}
		for _, method := range suite.Tests {
			fmt.Fprintf(&out, "  test %s.%s (%s) parallel=%t reads=%v writes=%v calls=%v\n", suite.Name, method.Name, position(method.Position), method.CanRunInParallel, method.Reads, method.Writes, method.Calls)
		}
	}
	for _, ordinary := range report.Tests {
		test(ordinary.Test, "")
		fmt.Fprintf(&out, "  parallel=%t\n", ordinary.CanRunInParallel)
	}
	for _, finding := range report.Findings {
		subject := finding.Suite
		if finding.Test != "" {
			if subject != "" {
				subject += "."
			}
			subject += finding.Test
		}
		fmt.Fprintf(&out, "%s %s %s (%s): %s\n  Suggested fix: %s\n  Rule: %s\n", finding.RuleID, finding.Severity, subject, finding.Position, finding.Reason, finding.SuggestedFix, finding.RuleURL)
	}
	out.WriteString("Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.\n")
	_, err := fmt.Fprint(os.Stdout, out.String())
	return err
}

func validate(key, value string) error {
	switch key {
	case "assert":
		if value == "testify" || value == "stdlib" {
			return nil
		}
		return fmt.Errorf("assert %q: expected testify or stdlib", value)
	case "style":
		if value == "fixture" || value == "functions" {
			return nil
		}
		return fmt.Errorf("style %q: expected fixture or functions", value)
	default:
		return fmt.Errorf("unrecognized setting %q", key)
	}
}

// Find the repository root using directory markers, without reading source files.
func readConfig() (map[string]string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("locate .unsuite.yaml: %w", err)
	}
	root := dir
	for {
		root = dir
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			root, err = os.Getwd()
			if err != nil {
				return nil, err
			}
			break
		}
		dir = parent
	}
	path := filepath.Join(root, ".unsuite.yaml")
	data, err := os.ReadFile(path)
	result := map[string]string{}
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read .unsuite.yaml: %w", err)
	}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf(".unsuite.yaml line %d: expected setting: value", i+1)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if before, _, found := strings.Cut(value, " #"); found {
			value = strings.TrimSpace(before)
		}
		value = strings.Trim(value, "\"'")
		if err := validate(key, value); err != nil {
			return nil, fmt.Errorf(".unsuite.yaml: %w", err)
		}
		if _, exists := result[key]; exists {
			return nil, fmt.Errorf(".unsuite.yaml: duplicate setting %q", key)
		}
		result[key] = value
	}
	return result, nil
}

func terminal() bool {
	switch os.Getenv("UNSUITE_TERMINAL") {
	case "1":
		return true
	case "0":
		return false
	}
	return stdoutTerminal()
}

// analyzeDir loads, discovers and analyzes patterns in the working directory,
// the first stages both commands share.
func analyzeDir(ctx context.Context, command string, patterns, trust []string, o options) (string, *model.Report, *analysis.Report, []load.Skipped, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("%s: working directory: %w", command, err)
	}
	progress(o, "Loading packages")
	done := o.metrics.measure("load")
	packages, skipped, err := load.Packages(ctx, dir, patterns)
	done()
	if err != nil {
		return "", nil, nil, nil, err
	}
	progress(o, "Discovering suites and tests")
	done = o.metrics.measure("discover")
	discovered, err := model.Discover(packages, dir)
	done()
	if err != nil {
		return "", nil, nil, nil, err
	}
	progress(o, "Analyzing safety")
	done = o.metrics.measure("analyze")
	analyzed := analysis.AnalyzeWithOptions(discovered, analysis.Options{Trust: trust, Dir: dir, Context: ctx})
	done()
	if ctx.Err() != nil {
		return "", nil, nil, nil, ctx.Err()
	}
	return dir, discovered, analyzed, skipped, nil
}
