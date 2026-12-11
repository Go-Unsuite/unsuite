package verify_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	_ "github.com/mchau/unsuite/internal/testutil" // accepts the repository-wide -update flag
	"github.com/mchau/unsuite/internal/verify"
)

const (
	passing = "package %s\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n"
	failing = "package %s\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) { t.Fatal(\"broken\") }\n"
	badVet  = "package %s\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\nfunc TestOK(t *testing.T) { fmt.Printf(\"%%d\", \"x\") }\n"
)

func source(format, pkg string) []byte { return []byte(fmt.Sprintf(format, pkg)) }

func TestPackagesReportsOnlyFailingPackagesWithoutTouchingFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	original := map[string][]byte{
		"go.mod":          []byte("module example.test/v\n\ngo 1.22\n"),
		"good/a_test.go":  source(passing, "good"),
		"bad/a_test.go":   source(passing, "bad"),
		"vet/a_test.go":   source(passing, "vet"),
		"old/a_test.go":   source(failing, "old"),
		"moved/a_test.go": source(failing, "moved"),
	}
	for name, data := range original {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	changed := map[string][]byte{
		"good/a_test.go": source(passing, "good"),
		"good/b_test.go": source("package %s\n", "good"), // a created file
		"bad/a_test.go":  source(failing, "bad"),
		"vet/a_test.go":  source(badVet, "vet"),
		"old/a_test.go":  source(failing, "old"),
		// a_test.go is deleted; keeping it would fail and redeclare TestOK.
		"moved/a_test.go": nil,
		"moved/b_test.go": source(passing, "moved"),
	}
	failures, err := verify.PackagesWithOptions(context.Background(), root, changed, verify.Options{Count: 1, Jobs: 2, Seed: "37"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]any{}
	for _, f := range failures {
		got[f.Package] = [2]any{f.Step, f.AlreadyFailing}
		if f.Output == "" {
			t.Errorf("%s: failure must carry the go command output", f.Package)
		}
		if f.Step == "test" && (f.Seed != "37" || !strings.Contains(f.Output, "-test.shuffle 37") || (f.AlreadyFailing && !strings.Contains(f.BaselineOutput, "-test.shuffle 37"))) {
			t.Errorf("rewritten and baseline tests must use the recorded seed: %+v", f)
		}
	}
	if failures[0].Package != "bad" || failures[1].Package != "old" || failures[2].Package != "vet" {
		t.Errorf("failures are not sorted: %+v", failures)
	}
	want := map[string][2]any{"bad": {"test", false}, "vet": {"vet", false}, "old": {"test", true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("failures = %v, want %v", got, want)
	}
	for name, data := range original {
		current, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !reflect.DeepEqual(current, data) {
			t.Errorf("%s changed on disk", name)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "good/b_test.go")); !os.IsNotExist(err) {
		t.Error("overlay-only file was created on disk")
	}
}

func TestInvalidOptions(t *testing.T) {
	t.Parallel()
	for _, options := range []verify.Options{{Count: 0}, {Count: 1, Jobs: -1}, {Count: 1, Seed: "on"}} {
		if _, err := verify.PackagesWithOptions(context.Background(), t.TempDir(), nil, options); err == nil {
			t.Errorf("accepted %+v", options)
		}
	}
}
