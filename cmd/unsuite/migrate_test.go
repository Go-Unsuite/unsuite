package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// migrationRepository copies the module manifest and one sample file into an
// isolated module root.
func migrationRepository(t *testing.T, samples ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range append([]string{"../../go.mod", "../../go.sum"}, samples...) {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const rewardsSample = "../../testdata/rewrite/rewards/before/rewards_test.go"

func TestMigrateConciseFixtures(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, sample := range []string{rewardsSample, "../../testdata/migrate/concise/sample_test.go"} {
		t.Run(filepath.Base(filepath.Dir(sample)), func(t *testing.T) {
			t.Parallel()
			dir := migrationRepository(t, sample)
			r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify")
			requireCode(t, r, 0)
			files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
			if err != nil {
				t.Fatal(err)
			}
			var got string
			for _, name := range files {
				data, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				got += string(data)
			}
			for _, unwanted := range []string{"*assert.Assertions", "Require() *require.Assertions", "f.t", "withT", "t.Helper()\n\tt.Helper()"} {
				if strings.Contains(string(got), unwanted) {
					t.Errorf("unnecessary fixture scaffolding %q:\n%s", unwanted, got)
				}
			}
			if sample == rewardsSample {
				for _, want := range []string{"assert.NoError(t, err)", "require.NotZero(t, reward)", "f.AssertValidReward(t, reward)", "AssertValidReward(t *testing.T, reward int)"} {
					if !strings.Contains(string(got), want) {
						t.Errorf("concise output lacks %q:\n%s", want, got)
					}
				}
			} else if strings.Contains(string(got), "bareFixture") || strings.Contains(string(got), "newBareFixture") {
				t.Errorf("stateless tests need no fixture:\n%s", got)
			}
		})
	}
}

func TestMigratePreservesBoundFixtureContext(t *testing.T) {
	t.Parallel()
	dir := migrationRepository(t, "../../testdata/migrate/boundcontext/sample_test.go")
	r := runUnsuite(t, buildUnsuite(t), dir, "0", "migrate", "--write", "--verify")
	requireCode(t, r, 0)
	for _, name := range []string{"bound_test.go", "shadow_test.go", "param_test.go", "field_test.go"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "*assert.Assertions") {
			t.Errorf("%s must preserve the bound assertion context:\n%s", name, data)
		}
	}
	t.Run("dot import with a shadowed function", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, "../../testdata/migrate/dotassertions/sample_test.go")
		r := runUnsuite(t, buildUnsuite(t), dir, "0", "migrate", "--write", "--verify")
		requireCode(t, r, 0)
	})
}

func TestMigrateDryRunPrintsDiffWithoutWriting(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, rewardsSample)
	before := snapshot(t, dir)
	r := runUnsuite(t, binary, dir, "0", "migrate")
	requireCode(t, r, 0)
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Error("dry run changed files")
	}
	for _, want := range []string{"--- a/rewards_test.go", "+++ b/rewards_test.go", "+type rewardsFixture struct {", "+func TestRewards_GrantsReward(t *testing.T) {", "-func TestRewards(t *testing.T) { suite.Run(t, new(RewardsSuite)) }"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("diff lacks %q:\n%s", want, r.stdout)
		}
	}
	// testify and the packages it calls are trusted by default.
	if !strings.Contains(r.stdout, "+\tt.Parallel()") {
		t.Errorf("converted test must run in parallel:\n%s", r.stdout)
	}
}

func TestMigrateWriteMatchesGolden(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, rewardsSample)
	r := runUnsuite(t, binary, dir, "0", "migrate", "--write")
	requireCode(t, r, 0)
	got, err := os.ReadFile(filepath.Join(dir, "rewards_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../testdata/rewrite/rewards/after/rewards_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("written file differs from golden:\n%s", got)
	}
	// A second run finds nothing left to migrate.
	again := runUnsuite(t, binary, dir, "0", "migrate")
	requireCode(t, again, 0)
	if again.stdout != "" {
		t.Errorf("second run must produce no diff, got:\n%s", again.stdout)
	}
}

func TestMigrateJSONReportsPlanAndChanges(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	r := runUnsuite(t, binary, migrationRepository(t, rewardsSample), "0", "migrate", "--json")
	requireCode(t, r, 0)
	var report struct {
		Schema   int `json:"schema"`
		Settings struct {
			Command string `json:"command"`
		} `json:"settings"`
		Plan struct {
			Files []struct {
				Suites []struct {
					Action string `json:"action"`
				} `json:"suites"`
			} `json:"files"`
		} `json:"plan"`
		Diagnostics []any `json:"diagnostics"`
		Changes     []struct {
			Path    string `json:"path"`
			Created bool   `json:"created"`
			Diff    string `json:"diff"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, r.stdout)
	}
	if report.Schema != 1 || report.Settings.Command != "migrate" || len(report.Diagnostics) != 0 {
		t.Errorf("unexpected header: %s", r.stdout)
	}
	if len(report.Plan.Files) != 1 || len(report.Plan.Files[0].Suites) != 1 || report.Plan.Files[0].Suites[0].Action != "convert" {
		t.Errorf("plan must convert the one suite: %s", r.stdout)
	}
	if len(report.Changes) != 1 || report.Changes[0].Path != "rewards_test.go" || report.Changes[0].Created || !strings.Contains(report.Changes[0].Diff, "+type rewardsFixture struct {") {
		t.Errorf("unexpected changes: %+v", report.Changes)
	}
}

func TestMigrateSuiteFilterSkipsOtherSuites(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	r := runUnsuite(t, binary, migrationRepository(t, rewardsSample), "0", "migrate", "--suite=^Other")
	requireCode(t, r, 0)
	if r.stdout != "" {
		t.Errorf("filtered-out suite must not change:\n%s", r.stdout)
	}
	bad := runUnsuite(t, binary, migrationRepository(t, rewardsSample), "0", "migrate", "--suite=(")
	requireCode(t, bad, 2)
}

func TestMigrateUnchangedSuiteExitsOne(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/plan/reported/sample_test.go")
	before := snapshot(t, dir)
	r := runUnsuite(t, binary, dir, "0", "migrate", "--write")
	requireCode(t, r, 1)
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Error("an unchanged suite must leave files alone")
	}
	if !strings.Contains(r.stderr, "unchanged suite") {
		t.Errorf("stderr must explain the unchanged suite: %q", r.stderr)
	}
}

func TestMigrateRefusesUnimplementedSettings(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	for _, flag := range []string{"--style=functions"} {
		t.Run(flag, func(t *testing.T) {
			t.Parallel()
			dir := migrationRepository(t, rewardsSample)
			before := snapshot(t, dir)
			r := runUnsuite(t, binary, dir, "0", "migrate", "--write", flag)
			requireCode(t, r, 2)
			if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
				t.Error("refused migration changed files")
			}
			if !strings.Contains(r.stderr, "not implemented") {
				t.Errorf("stderr must say the setting is not implemented: %q", r.stderr)
			}
		})
	}
}

func TestMigrateAssertStdlib(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	t.Run("converted", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, rewardsSample)
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--assert=stdlib")
		requireCode(t, r, 0)
		got, err := os.ReadFile(filepath.Join(dir, "rewards_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`t.Errorf("reward = %v, want 7", reward)`, `t.Fatalf("reward is the zero value")`, "// close the connection\n\t\tif err := f.db.Close(); err != nil {"} {
			if !strings.Contains(string(got), want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
		if strings.Contains(string(got), "testify") {
			t.Errorf("no testify import may remain:\n%s", got)
		}
	})
	t.Run("kept", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t)
		source := "package sample\n\nimport (\n\t\"testing\"\n\n\t\"github.com/stretchr/testify/suite\"\n)\n\ntype ListSuite struct{ suite.Suite }\n\nfunc (s *ListSuite) TestMatch() {\n\ts.ElementsMatch([]int{1, 2}, []int{2, 1})\n\ts.Len([]int{1}, 1)\n}\n\nfunc TestList(t *testing.T) { suite.Run(t, new(ListSuite)) }\n"
		if err := os.WriteFile(filepath.Join(dir, "list_test.go"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		text := runUnsuite(t, binary, dir, "0", "migrate", "--assert=stdlib")
		requireCode(t, text, 1)
		if !strings.Contains(text.stderr, "kept assert.ElementsMatch (list_test.go:") {
			t.Errorf("text output must name the kept assertion:\n%s", text.stderr)
		}
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--json", "--assert=stdlib")
		requireCode(t, r, 1)
		var report struct {
			Assertions []struct{ Assertion, Reason string } `json:"assertions"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
			t.Fatal(err)
		}
		if len(report.Assertions) != 1 || report.Assertions[0].Assertion != "assert.ElementsMatch" || report.Assertions[0].Reason == "" {
			t.Errorf("assertions = %+v, want ElementsMatch kept with a reason", report.Assertions)
		}
		got, err := os.ReadFile(filepath.Join(dir, "list_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), "assert.ElementsMatch(t,") || !strings.Contains(string(got), "if got := len([]int{1}); got != 1 {") {
			t.Errorf("want ElementsMatch kept and Len rewritten:\n%s", got)
		}
	})
}

func TestMigrateVerifyWritesOnlyPassingPackages(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	t.Run("passing", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, rewardsSample)
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify")
		requireCode(t, r, 0)
		got, err := os.ReadFile(filepath.Join(dir, "rewards_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), "func TestRewards_GrantsReward(t *testing.T) {") {
			t.Errorf("verified package must be written:\n%s", got)
		}
	})
	t.Run("broken by migration", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, "../../testdata/migrate/ordered/sample_test.go")
		before := snapshot(t, dir)
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--json")
		requireCode(t, r, 1)
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Error("a package that fails verification must not be written")
		}
		var report struct {
			Verification []struct {
				Package        string `json:"package"`
				Step           string `json:"step"`
				Output         string `json:"output"`
				AlreadyFailing bool   `json:"already_failing"`
			} `json:"verification"`
			Changes []any `json:"changes"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, r.stdout)
		}
		if len(report.Verification) != 1 || report.Verification[0].Package != "." || report.Verification[0].Step != "test" || report.Verification[0].AlreadyFailing || !strings.Contains(report.Verification[0].Output, "TestOrdered_Second") {
			t.Errorf("unexpected verification: %+v", report.Verification)
		}
		if len(report.Changes) != 0 {
			t.Errorf("rolled-back package must report no changes: %v", report.Changes)
		}
	})
}

func TestMigrateParallelizeAddsParallelOnlyToSafeOrdinaryTests(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	const sample = "../../testdata/migrate/ordinary/sample_test.go"
	without := runUnsuite(t, binary, migrationRepository(t, sample), "0", "migrate")
	requireCode(t, without, 1) // P001 on TestEnvironment
	if without.stdout != "" {
		t.Errorf("ordinary tests must not change without --parallelize:\n%s", without.stdout)
	}
	dir := migrationRepository(t, sample)
	r := runUnsuite(t, binary, dir, "0", "migrate", "--parallelize", "--write")
	requireCode(t, r, 1)
	got, err := os.ReadFile(filepath.Join(dir, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func TestSafe(t *testing.T) {\n\tt.Parallel()\n\tif 1+1 != 2 {",
		"func TestEnvironment(t *testing.T) {\n\t_ = os.Setenv",
		"func TestAlreadyParallel(t *testing.T) {\n\tt.Parallel()\n}",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := strings.Count(string(got), "t.Parallel()"); n != 2 {
		t.Errorf("t.Parallel() count = %d, want 2:\n%s", n, got)
	}
}

func TestMigrateParallelizeSubtestsOnlyWithoutHazards(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/subtests/sample_test.go")
	r := runUnsuite(t, binary, dir, "0", "migrate", "--parallelize", "--verify", "--write")
	requireCode(t, r, 1) // P001 on TestEnvironmentChild
	if strings.Contains(r.stderr, "unchanged package") {
		t.Fatalf("parallelized subtests must pass verification: %s", r.stderr)
	}
	got, err := os.ReadFile(filepath.Join(dir, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../testdata/migrate/subtests/after.golden")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("output differs from after.golden:\n%s", got)
	}
}

func TestMigrateVerifyKeepsFlakyTestsSequential(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/flaky/sample_test.go")
	// The fixture's test pairs must run at once; go test -parallel defaults to
	// GOMAXPROCS, which is 2 on small CI runners.
	r := runUnsuiteEnv(t, binary, dir, "0", []string{"GOMAXPROCS=8"}, "migrate", "--parallelize", "--verify", "--write", "--json")
	requireCode(t, r, 1)
	var report struct {
		Verification []any `json:"verification"`
		Flaky        []struct {
			Package string   `json:"package"`
			Tests   []string `json:"tests"`
			Seed    string   `json:"seed"`
		} `json:"flaky"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, r.stdout)
	}
	if len(report.Verification) != 0 {
		t.Errorf("a flaky test must not roll back its package: %v", report.Verification)
	}
	if len(report.Flaky) != 1 || report.Flaky[0].Package != "." || !reflect.DeepEqual(report.Flaky[0].Tests, []string{"TestOwner"}) || report.Flaky[0].Seed == "" {
		t.Errorf("unexpected flaky report: %+v", report.Flaky)
	}
	got, err := os.ReadFile(filepath.Join(dir, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for test, parallel := range map[string]bool{"TestOwner": false, "TestWriter": true, "TestIndependent": true} {
		header := "func " + test + "(t *testing.T) {\n"
		if has := strings.Contains(string(got), header+"\tt.Parallel()"); has != parallel {
			t.Errorf("%s parallel = %v, want %v:\n%s", test, has, parallel, got)
		}
	}
}

func TestMigrateVerifyMakesPackageSequentialWhenRetryStillFails(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/flakyround/sample_test.go")
	// The fixture's test pairs must run at once; go test -parallel defaults to
	// GOMAXPROCS, which is 2 on small CI runners.
	r := runUnsuiteEnv(t, binary, dir, "0", []string{"GOMAXPROCS=8"}, "migrate", "--parallelize", "--verify", "--write", "--json")
	requireCode(t, r, 1)
	var report struct {
		Verification []any `json:"verification"`
		Flaky        []struct {
			Tests []string `json:"tests"`
		} `json:"flaky"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, r.stdout)
	}
	if len(report.Verification) != 0 {
		t.Errorf("the package must pass once sequential, not roll back: %v", report.Verification)
	}
	want := []string{"TestLate", "TestLateWriter", "TestOwner", "TestWriter"}
	if len(report.Flaky) != 1 || !reflect.DeepEqual(report.Flaky[0].Tests, want) {
		t.Errorf("flaky = %+v, want one package with %v", report.Flaky, want)
	}
	got, err := os.ReadFile(filepath.Join(dir, "sample_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "t.Parallel()") {
		t.Errorf("no test may stay parallel:\n%s", got)
	}
}

func TestMigrateLeavesSuitesUnchangedWhenConversionWouldBreakThem(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/rejects/sample_test.go", "../../testdata/migrate/rejects/other_test.go")
	r := runUnsuite(t, binary, dir, "0", "migrate", "--verify", "--write")
	requireCode(t, r, 1)
	for _, want := range []string{
		"unchanged suite BenchSuite (sample_test.go:31:6)\n  rewrite: BenchSuite is used outside its methods in sample_test.go",
		"unchanged suite GoSuite (sample_test.go:45:6)\n  rewrite: method TestLeak starts a goroutine that uses s inside s.Run",
		"unchanged suite ClashSuite (sample_test.go:59:6)\n  rewrite: imports in clash_test.go:",
		"unchanged suite GoTableSuite (sample_test.go:68:6)\n  rewrite: method TestLeak starts a goroutine",
		"wrote 2 files",
	} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, r.stderr)
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, "prune_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), `"strings"`) {
		t.Errorf("a local variable named strings must not keep the strings import:\n%s", got)
	}
}

func TestMigrateInPlaceSuiteGathersMethodsAndImportsFromOtherFiles(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/split/worker_test.go", "../../testdata/migrate/split/unique_test.go")
	r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify")
	requireCode(t, r, 0)
	if _, err := os.Stat(filepath.Join(dir, "unique_test.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unique_test.go held only a suite method and must be removed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "worker_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "import (\n\t\"context\"\n\t\"testing\"\n\n") || !strings.Contains(string(got), "func TestWorker_There(t *testing.T) {") {
		t.Errorf("worker_test.go must hold both tests with context in the standard group:\n%s", got)
	}
}

func TestBrokenAndExcludedPackagesDoNotStopTheRun(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t)
	for name, source := range map[string]string{
		"good/good_test.go":     "package good\n\nimport (\n\t\"testing\"\n\n\t\"github.com/stretchr/testify/suite\"\n)\n\ntype GoodSuite struct{ suite.Suite }\n\nfunc (s *GoodSuite) TestOK() { s.True(true) }\n\nfunc TestGood(t *testing.T) { suite.Run(t, new(GoodSuite)) }\n",
		"broken/broken_test.go": "package broken\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { missingSymbol() }\n",
		"tagged/tagged.go":      "//go:build never\n\npackage tagged\n",
	} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, command := range []string{"analyze", "migrate"} {
		r := runUnsuite(t, binary, dir, "0", command, "--json", "./...")
		requireCode(t, r, 1)
		var report struct {
			Skipped []struct{ Package, Error string } `json:"skipped"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
			t.Fatalf("%s: invalid JSON: %v\n%s", command, err, r.stdout)
		}
		if len(report.Skipped) != 1 || !strings.HasSuffix(report.Skipped[0].Package, "/broken") || !strings.Contains(report.Skipped[0].Error, "missingSymbol") {
			t.Errorf("%s: skipped = %+v, want only the broken package", command, report.Skipped)
		}
		if !strings.Contains(r.stdout, "GoodSuite") {
			t.Errorf("%s: the good package must still be handled:\n%s", command, r.stdout)
		}
	}
	text := runUnsuite(t, binary, dir, "0", "migrate", "./...")
	if !strings.Contains(text.stderr, "skipped package github.com/Go-Unsuite/unsuite/broken: it does not load:") {
		t.Errorf("text output must name the skipped package:\n%s", text.stderr)
	}
}

func TestMigrateSuiteSetupRunsOnceAndTearDownInTestMain(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/suiteonce/sample_test.go")
	r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify")
	requireCode(t, r, 0)
	for _, name := range []string{"store_test.go", "sample_test.go"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("../../testdata/migrate/suiteonce/after", name+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from golden:\n%s", name, got)
		}
	}
}

func TestMigrateSuiteRunSetupTestCallsAndNameClashes(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/suiterun/sample_test.go", "../../testdata/migrate/suiterun/recorder_test.go")
	r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--parallelize")
	requireCode(t, r, 0)
	if !strings.Contains(r.stderr, "wrote 5 files, removed 1 file") {
		t.Errorf("summary must count the removed file: %s", r.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "sample_test.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("sample_test.go held only the suite and must be removed: %v", err)
	}
	for _, name := range []string{"counter_test.go", "reset_test.go", "clash_test.go", "embed_test.go", "sub_test.go"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("../../testdata/migrate/suiterun/after", name+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from golden:\n%s", name, got)
		}
	}
}

func TestMigrateBaseSuiteBecomesSharedFixture(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	var sources []string
	for _, name := range []string{"base_test.go", "user_test.go", "order_test.go"} {
		sources = append(sources, "../../testdata/migrate/basesuite/"+name)
	}
	t.Run("converted", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, sources...)
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--parallelize")
		requireCode(t, r, 0)
		for _, name := range []string{"base_test.go", "user_test.go", "order_test.go"} {
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(filepath.Join("../../testdata/migrate/basesuite/after", name+".golden"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("%s differs from golden:\n%s", name, got)
			}
		}
	})
	t.Run("stdlib", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, sources...)
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--parallelize", "--assert=stdlib")
		requireCode(t, r, 1) // FileExists has no standard library form
		if !strings.Contains(r.stderr, "kept assert.FileExists (order_test.go:") {
			t.Errorf("FileExists must be kept and reported: %s", r.stderr)
		}
		user, err := os.ReadFile(filepath.Join(dir, "user_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(user), "f.NoError") || !strings.Contains(string(user), "t.Errorf(\"err: %v\", err)") {
			t.Errorf("derived fixture assertions must report through the base fixture's t:\n%s", user)
		}
	})
	t.Run("together or not at all", func(t *testing.T) {
		t.Parallel()
		dir := migrationRepository(t, sources...)
		// Without the explicit call, testify would skip the base SetupTest for
		// UserSuite, which the shared constructor cannot express.
		user := filepath.Join(dir, "user_test.go")
		data, err := os.ReadFile(user)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(user, []byte(strings.Replace(string(data), "\ts.BaseSuite.SetupTest()\n", "", 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, dir)
		r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--json")
		requireCode(t, r, 1)
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Error("no suite may change when one of them cannot convert")
		}
		var report struct {
			Diagnostics []struct {
				Suite   string `json:"suite"`
				Reasons []struct {
					Message string `json:"message"`
				} `json:"reasons"`
			} `json:"diagnostics"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{
			"UserSuite":  "SetupTest replaces BaseSuite.SetupTest without calling it as its first statement",
			"BaseSuite":  "UserSuite, which embeds it, stays unchanged",
			"OrderSuite": "Its base suite BaseSuite stays unchanged",
		}
		for _, d := range report.Diagnostics {
			found := false
			for _, reason := range d.Reasons {
				found = found || strings.Contains(reason.Message, want[d.Suite])
			}
			if !found {
				t.Errorf("%s reasons = %+v, want %q", d.Suite, d.Reasons, want[d.Suite])
			}
			delete(want, d.Suite)
		}
		if len(want) > 0 {
			t.Errorf("missing diagnostics for %v", want)
		}
	})
}

func TestMigrateSuiteSetupFallsBackPerTestWithReasons(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, "../../testdata/migrate/suitepertest/sample_test.go")
	r := runUnsuite(t, binary, dir, "0", "migrate", "--write", "--verify", "--json")
	requireCode(t, r, 1) // ShadowSuite stays unchanged
	var report struct {
		Plan struct {
			Files []struct {
				Suites []struct {
					Name    string `json:"name"`
					Action  string `json:"action"`
					Reasons []struct {
						Code string `json:"code"`
					} `json:"reasons"`
					Conversion *struct {
						Fixture struct {
							Shared string `json:"shared"`
						} `json:"fixture"`
						PerTest string `json:"suite_setup_per_test"`
					} `json:"conversion"`
				} `json:"suites"`
			} `json:"files"`
		} `json:"plan"`
		Verification []any `json:"verification"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, r.stdout)
	}
	if len(report.Verification) != 0 {
		t.Errorf("converted packages must pass verification: %v", report.Verification)
	}
	want := map[string]string{
		"TempSuite":    "s.T()",
		"CheckedSuite": "TearDownSuite uses s.Equal",
		"ClosedSuite":  "already declares TestMain",
	}
	seen := 0
	for _, s := range report.Plan.Files[0].Suites {
		switch {
		case s.Name == "ShadowSuite":
			if s.Action != "unchanged" || len(s.Reasons) != 1 || s.Reasons[0].Code != "rewrite" {
				t.Errorf("ShadowSuite must stay unchanged for a rewrite reason: %+v", s)
			}
		case s.Name == "OnceSuite":
			if s.Conversion == nil || s.Conversion.Fixture.Shared != "onceShared" || s.Conversion.PerTest != "" {
				t.Errorf("OnceSuite setup must run once: %+v", s.Conversion)
			}
		case want[s.Name] != "":
			if s.Conversion == nil || s.Conversion.Fixture.Shared != "" || !strings.Contains(s.Conversion.PerTest, want[s.Name]) {
				t.Errorf("%s must run setup per test because %q: %+v", s.Name, want[s.Name], s.Conversion)
			}
		default:
			continue
		}
		seen++
	}
	if seen != 5 {
		t.Errorf("checked %d of 5 suites", seen)
	}
	if _, err := os.Stat(filepath.Join(dir, "shadow_test.go")); !os.IsNotExist(err) {
		t.Error("an unchanged suite must not get a new file")
	}
}
