package verify_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "github.com/Go-Unsuite/unsuite/internal/testutil" // accepts the repository-wide -update flag
	"github.com/Go-Unsuite/unsuite/internal/verify"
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

func TestCancellationStopsRunningVerification(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	marker := filepath.Join(root, "started")
	input := []byte(fmt.Sprintf(`package cancel
import ("os"; "testing"; "time")
func TestWait(t *testing.T) { if err:=os.WriteFile(%q, []byte("started"), 0600); err!=nil { t.Fatal(err) }; time.Sleep(time.Hour) }
`, marker))
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/cancel\n\ngo 1.26\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a_test.go"), input, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := verify.Packages(ctx, root, map[string][]byte{"a_test.go": input}, 1); result <- err }()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-result:
			t.Fatalf("verification exited before cancellation: %v", err)
		case <-deadline.C:
			t.Fatal("test process did not start")
		case <-ticker.C:
			if _, err := os.Stat(marker); err == nil {
				cancel()
				select {
				case err := <-result:
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("unexpected cancellation: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("verification did not stop")
				}
				return
			}
		}
	}
}
