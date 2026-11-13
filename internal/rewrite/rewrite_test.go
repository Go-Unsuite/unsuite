package rewrite_test

import (
	"bytes"
	"context"
	"encoding/json"
	"go/format"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mchau/unsuite/internal/analysis"
	"github.com/mchau/unsuite/internal/load"
	"github.com/mchau/unsuite/internal/model"
	"github.com/mchau/unsuite/internal/plan"
	"github.com/mchau/unsuite/internal/rewrite"
	"github.com/mchau/unsuite/internal/testutil"
)

func root(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func readTree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
func write(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0644); err != nil {
		t.Fatal(err)
	}
}
func applyCase(t *testing.T, name string) *rewrite.Result {
	t.Helper()
	dir := filepath.Join(root(t), "testdata/rewrite", name, "before")
	packages, err := load.Packages(context.Background(), dir, []string{"."})
	if err != nil {
		t.Fatalf("load before sample: %v", err)
	}
	d, err := model.Discover(packages, dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &analysis.Report{Schema: 1}
	for _, s := range d.Suites {
		as := analysis.Suite{Suite: s, Convertible: true}
		for _, m := range s.Tests {
			as.Tests = append(as.Tests, analysis.Method{Method: m, CanRunInParallel: name == "rewards"})
		}
		a.Suites = append(a.Suites, as)
	}
	planned, err := plan.Build(d, a)
	if err != nil {
		t.Fatal(err)
	}
	for i := range planned.Files {
		for j := range planned.Files[i].Suites {
			s := &planned.Files[i].Suites[j]
			if s.Name == "LegacySuite" {
				s.Action = plan.Unchanged
				s.Conversion = nil
				s.Reasons = []plan.Reason{{Code: "manual", Message: "Keep legacy lifecycle unchanged."}}
			}
		}
	}
	sources := readTree(t, dir)
	before := readTree(t, dir)
	planBytes, err := json.Marshal(planned)
	if err != nil {
		t.Fatal(err)
	}
	got, err := rewrite.Apply(sources, planned)
	if err != nil {
		t.Fatalf("Apply must produce rewritten sources, got %v", err)
	}
	if got == nil {
		t.Fatal("Apply returned nil result")
	}
	if !reflect.DeepEqual(sources, before) {
		t.Error("Apply modified source input")
	}
	afterPlan, err := json.Marshal(planned)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(planBytes, afterPlan) {
		t.Error("Apply modified plan")
	}
	again, err := rewrite.Apply(sources, planned)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, again) {
		t.Error("Apply output is not deterministic")
	}
	return got
}
func diagnosticBytes(t *testing.T, r *rewrite.Result) []byte {
	t.Helper()
	b, err := json.MarshalIndent(r.Diagnostics, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// This is the single golden writer. Normal verification only reads testdata.
func TestRewriteGoldens(t *testing.T) {
	for _, name := range []string{"rewards", "state"} {
		t.Run(name, func(t *testing.T) {
			got := applyCase(t, name)
			dir := filepath.Join(root(t), "testdata/rewrite", name)
			if testutil.Update {
				if err := os.RemoveAll(filepath.Join(dir, "after")); err != nil {
					t.Fatal(err)
				}
				for p, b := range got.Files {
					write(t, filepath.Join(dir, "after", p), b)
				}
				write(t, filepath.Join(dir, "diagnostics.json"), diagnosticBytes(t, got))
			}
			want := readTree(t, filepath.Join(dir, "after"))
			if !reflect.DeepEqual(got.Files, want) {
				for p, b := range got.Files {
					if !bytes.Equal(b, want[p]) {
						t.Errorf("golden difference %s\nwant:\n%s\ngot:\n%s", p, want[p], b)
					}
				}
				for p := range want {
					if _, ok := got.Files[p]; !ok {
						t.Errorf("golden difference: missing output file %s", p)
					}
				}
			}
			b, err := os.ReadFile(filepath.Join(dir, "diagnostics.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(b, diagnosticBytes(t, got)) {
				t.Errorf("diagnostics.json difference\nwant:\n%s\ngot:\n%s", b, diagnosticBytes(t, got))
			}
		})
	}
}
func TestAC1_RewardsFixtureMatchesExpectedCode(t *testing.T) {
	got := applyCase(t, "rewards")
	want := readTree(t, filepath.Join(root(t), "testdata/rewrite/rewards/after"))
	if !reflect.DeepEqual(got.Files, want) {
		t.Fatalf("RewardsSuite output differs\nwant: %s\ngot: %s", want["rewards_test.go"], got.Files["rewards_test.go"])
	}
	if len(got.Diagnostics) != 0 {
		t.Errorf("converted suite diagnostics = %+v, want none", got.Diagnostics)
	}
}
func TestAC2_CommentsAndUnchangedReasonsFollowPlan(t *testing.T) {
	got := applyCase(t, "state")
	want := readTree(t, filepath.Join(root(t), "testdata/rewrite/state/after"))
	for p, b := range want {
		if !bytes.Equal(got.Files[p], b) {
			t.Errorf("%s differs\nwant:\n%s\ngot:\n%s", p, b, got.Files[p])
		}
	}
	if bytes.Contains(got.Files["state_test.go"], []byte("t.Parallel()")) {
		t.Error("non-parallel plan must not gain t.Parallel")
	}
	if len(got.Diagnostics) != 1 || got.Diagnostics[0].Suite != "LegacySuite" || len(got.Diagnostics[0].Reasons) != 1 || got.Diagnostics[0].Reasons[0].Message != "Keep legacy lifecycle unchanged." {
		t.Errorf("missing unchanged reason: %+v", got.Diagnostics)
	}
	before := readTree(t, filepath.Join(root(t), "testdata/rewrite/state/before"))
	if !bytes.Equal(before["legacy_test.go"], got.Files["legacy_test.go"]) {
		t.Error("unchanged suite bytes changed")
	}
}
func command(t *testing.T, dir string, args ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly", "UNSUITE_REWRITE_CHILD=1")
	return cmd.CombinedOutput()
}
func TestAC3_RewrittenPackagesAreFormattedAndVetClean(t *testing.T) {
	for _, name := range []string{"rewards", "state"} {
		t.Run(name, func(t *testing.T) {
			before := readTree(t, filepath.Join(root(t), "testdata/rewrite"))
			got := applyCase(t, name)
			dir := t.TempDir()
			mod, err := os.ReadFile(filepath.Join(root(t), "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			sum, err := os.ReadFile(filepath.Join(root(t), "go.sum"))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "go.mod"), mod)
			write(t, filepath.Join(dir, "go.sum"), sum)
			for p, b := range got.Files {
				formatted, err := format.Source(b)
				if err != nil {
					t.Fatalf("%s invalid Go: %v", p, err)
				}
				if !bytes.Equal(b, formatted) {
					t.Errorf("%s is not gofmt clean", p)
				}
				write(t, filepath.Join(dir, p), b)
			}
			formatCmd := exec.CommandContext(context.Background(), "gofmt", "-l", ".")
			formatCmd.Dir = dir
			if out, err := formatCmd.CombinedOutput(); err != nil || len(out) != 0 {
				t.Fatalf("generated package fails gofmt: %v\n%s", err, out)
			}
			if out, err := command(t, dir, "vet", "./..."); err != nil {
				t.Fatalf("generated package fails go vet: %v\n%s", err, out)
			}
			if !reflect.DeepEqual(before, readTree(t, filepath.Join(root(t), "testdata/rewrite"))) {
				t.Error("verification wrote inside testdata")
			}
		})
	}
}
func copyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	err := filepath.WalkDir(root(t), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root(t), p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		write(t, filepath.Join(dir, rel), b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestAC4_UpdateRegeneratesMissingGoldensAcrossAllPackages(t *testing.T) {
	if os.Getenv("UNSUITE_REWRITE_CHILD") == "1" {
		return
	}
	dir := copyRepo(t)
	golden := filepath.Join(dir, "testdata/rewrite/rewards")
	if err := os.RemoveAll(filepath.Join(golden, "after")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(golden, "diagnostics.json"), []byte("stale\n"))
	out, err := command(t, dir, "test", "./...", "-run", "^TestRewriteGoldens$", "-update")
	if err != nil {
		t.Fatalf("whole repository must accept -update and regenerate goldens: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(readTree(t, filepath.Join(golden, "after")), readTree(t, filepath.Join(root(t), "testdata/rewrite/rewards/after"))) {
		t.Error("-update did not regenerate expected after files")
	}
	b, err := os.ReadFile(filepath.Join(golden, "diagnostics.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "[]\n" {
		t.Errorf("updated diagnostics = %q, want []", b)
	}
	if out, err := command(t, dir, "test", "./..."); err != nil {
		t.Fatalf("tests after regeneration failed: %v\n%s", err, out)
	}
}
func TestAC5_StaleGoldenFailsWithDifferenceWithoutWriting(t *testing.T) {
	if os.Getenv("UNSUITE_REWRITE_CHILD") == "1" {
		return
	}
	for _, file := range []string{"after/rewards_test.go", "diagnostics.json"} {
		t.Run(file, func(t *testing.T) {
			dir := copyRepo(t)
			p := filepath.Join(dir, "testdata/rewrite/rewards", file)
			write(t, p, []byte("stale golden\n"))
			before := readTree(t, filepath.Join(dir, "testdata/rewrite"))
			out, err := command(t, dir, "test", "./internal/rewrite", "-run", "^TestRewriteGoldens$")
			if err == nil {
				t.Fatal("stale golden passed; want a failing test")
			}
			if !strings.Contains(string(out), "difference") || !strings.Contains(string(out), filepath.Base(file)) {
				t.Errorf("failure must show golden difference for %s, got:\n%s", file, out)
			}
			if !reflect.DeepEqual(before, readTree(t, filepath.Join(dir, "testdata/rewrite"))) {
				t.Error("normal golden comparison modified repository")
			}
		})
	}
}
