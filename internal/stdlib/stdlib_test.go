package stdlib_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Go-Unsuite/unsuite/internal/stdlib"
	"github.com/Go-Unsuite/unsuite/internal/testutil"
)

// TestGoldens rewrites testdata/stdlib/<case>/before and compares each file
// with after/<file>.golden, and the findings with after/findings.json.
func TestGoldens(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plain", "fixture", "alias"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rel := "testdata/stdlib/" + name
			sources, err := filepath.Glob(filepath.Join(root, rel, "before", "*.go"))
			if err != nil || len(sources) == 0 {
				t.Fatalf("no sources: %v", err)
			}
			files := map[string][]byte{}
			var changed []string
			for _, source := range sources {
				data, err := os.ReadFile(source)
				if err != nil {
					t.Fatal(err)
				}
				key := rel + "/before/" + filepath.Base(source)
				files[key] = data
				changed = append(changed, key)
			}
			got, findings, err := stdlib.Apply(context.Background(), root, files, changed)
			if err != nil {
				t.Fatal(err)
			}
			// The output type-checks (or its package would be reported) and is
			// final: a second pass changes nothing and reports the same calls.
			again, second, err := stdlib.Apply(context.Background(), root, got, changed)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range changed {
				if string(again[key]) != string(got[key]) {
					t.Errorf("a second pass changed %s:\n%s", key, again[key])
				}
			}
			if !reflect.DeepEqual(second, findings) {
				t.Errorf("second pass findings = %+v, want the first pass's %+v", second, findings)
			}
			// Each position points at the kept call in the written file.
			for _, f := range findings {
				lines := strings.Split(string(got[f.Position.File]), "\n")
				method := f.Assertion[strings.LastIndex(f.Assertion, ".")+1:]
				if f.Position.Line < 1 || f.Position.Line > len(lines) || !strings.Contains(lines[f.Position.Line-1], method) {
					t.Errorf("finding %s at line %d, which in the written file is not that call", f.Assertion, f.Position.Line)
				}
			}
			report, err := json.MarshalIndent(findings, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			outputs := map[string][]byte{"findings.json": append(report, '\n')}
			for _, key := range changed {
				outputs[filepath.Base(key)+".golden"] = got[key]
			}
			for name, data := range outputs {
				golden := filepath.Join(root, rel, "after", name)
				if testutil.Update {
					if err := os.MkdirAll(filepath.Dir(golden), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(golden, data, 0o600); err != nil {
						t.Fatal(err)
					}
					continue
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatal(err)
				}
				if string(want) != string(data) {
					t.Errorf("%s differs from %s:\n%s", name, golden, data)
				}
			}
		})
	}
}
