package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func buildUnsuite(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "unsuite")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/unsuite")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build unsuite: %v\n%s", err, out)
	}
	return binary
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "UNSUITE_TERMINAL=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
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
	binary := buildUnsuite(t)
	for _, command := range []string{"analyze", "migrate"} {
		t.Run(command, func(t *testing.T) {
			dir := repository(t, "")
			args := []string{command, "--json", "--verify", "--count=3", "--trust=a", "--trust=b", "--suite=TestSelected*", "--parallelize", "--assert=stdlib"}
			want := map[string]any{"json": true, "verify": true, "count": float64(3), "trust": []any{"a", "b"}, "suite": "TestSelected*", "parallelize": true, "assert": "stdlib"}
			if command == "migrate" {
				args = append(args, "--write", "--style=functions")
				want["write"] = true
				want["dry-run"] = false
				want["style"] = "functions"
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
	t.Run("analyze defaults", func(t *testing.T) {
		settings(t, runUnsuite(t, binary, repository(t, ""), "0", "analyze", "--json"), "analyze", map[string]any{"assert": "testify"})
	})
}

func TestAC3_ConfigAndCommandLinePrecedence(t *testing.T) {
	binary := buildUnsuite(t)
	dir := repository(t, "assert: stdlib\nstyle: functions\n")
	for _, tc := range []struct {
		name          string
		flags         []string
		assert, style string
	}{
		{"file", nil, "stdlib", "functions"}, {"flags", []string{"--assert=testify", "--style=fixture"}, "testify", "fixture"},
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
		{name: "zero count", args: []string{"analyze", "--count=0"}, words: []string{"count", "1"}},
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
					r := runUnsuite(t, binary, repository(t, tc.config), tc.terminal, append([]string{command}, tc.flags...)...)
					requireCode(t, r, 0)
					lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
					if tc.notice {
						if len(lines) != 1 || !strings.Contains(strings.ToLower(lines[0]), "default") || !strings.Contains(strings.ToLower(lines[0]), "testify") {
							t.Errorf("want exactly one stderr default notice naming testify, got %q", r.stderr)
						}
					} else if strings.TrimSpace(r.stderr) != "" {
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
