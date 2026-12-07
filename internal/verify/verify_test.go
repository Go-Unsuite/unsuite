package verify_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
	failures, err := verify.Packages(context.Background(), root, changed, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]any{}
	for _, f := range failures {
		got[f.Package] = [2]any{f.Step, f.AlreadyFailing}
		if f.Output == "" {
			t.Errorf("%s: failure must carry the go command output", f.Package)
		}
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
