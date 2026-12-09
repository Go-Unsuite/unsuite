# Examples

Each listing is the input and the output the tests check. Paths are relative to the repository root. Run `unsuite migrate` (and `--parallelize` or `--assert=stdlib` where the section says so) on a module that contains the "before" files.

The small suite in [tutorial.md](tutorial.md) is the shape everything else builds on: one fixture per test, setup in the constructor, teardown in `t.Cleanup`.

## Setup that runs once

`testdata/migrate/suiteonce/sample_test.go`. `SetupSuite` opens a store. `TearDownSuite` closes it. `SetupTest` resets an `int` that must not leak from one test to the next.

unsuite runs `SetupSuite` once, under the first test's `t`, behind `sync.Once`. Each later test copies that fixture. `TearDownSuite` moves to `TestMain`, after every test has finished. `SetupTest` runs on the copy.

Before, the hooks:

```go
func (s *StoreSuite) SetupSuite() {
	db, err := open()
	s.Require().NoError(err)
	s.db = db
	s.T().Log("store opened")
}

func (s *StoreSuite) SetupTest() { s.seen = 0 }

func (s *StoreSuite) TearDownSuite() { _ = s.db.Close() }
```

The constructor and `TestMain` in `testdata/migrate/suiteonce/after/store_test.go.golden` are:

```go
var storeShared struct {
	once    sync.Once
	fixture *storeFixture
}

func newStoreFixture(t *testing.T) *storeFixture {
	t.Helper()
	storeShared.once.Do(func() {
		f := &storeFixture{Assertions: assert.New(t), t: t}
		db, err := open()
		f.Require().NoError(err)
		f.db = db
		f.t.Log("store opened")
		storeShared.fixture = f
	})
	if storeShared.fixture == nil {
		t.Fatal("SetupSuite failed in an earlier test")
	}
	f := new(storeFixture)
	*f = *storeShared.fixture
	f.Assertions, f.t = assert.New(t), t
	f.seen = 0
	return f
}

func TestMain(m *testing.M) {
	code := m.Run()
	if f := storeShared.fixture; f != nil {
		_ = f.db.Close()
	}
	os.Exit(code)
}
```

The struct is copied. `seen` is an `int`, so each test gets its own, and the `SetupTest` body sets it to `0` on the copy. `db` is a pointer, so every test shares that store. A slice, map, or channel field is shared the same way: the copy duplicates the header, not the backing data. Writing through `db` from a parallel test is still a race. Analysis allows this suite because the tests only read `db` and write `seen`.

`SetupSuite` is refused for the once-per-package form when it calls `t.TempDir`, `t.Cleanup`, `t.Context`, or passes `t` into something that outlives the first test. `TearDownSuite` is refused when it calls assertions or helpers, when the package already has `TestMain`, or when another suite in the directory already took `TestMain`. Both hooks then run inside each test's constructor and `t.Cleanup`, and the plan field `suite_setup_per_test` says why. See [plan-schema.md](plan-schema.md).

## A base suite several suites embed

`testdata/migrate/basesuite/`. `BaseSuite` embeds `suite.Suite`, has `SetupTest` and `TearDownTest`, a helper, and no tests of its own. `UserSuite` embeds it by value and calls `s.BaseSuite.SetupTest()` as the first statement of its own `SetupTest`.

```go
type BaseSuite struct {
	suite.Suite
	dir string
}

func (s *BaseSuite) SetupTest() { s.dir = s.T().TempDir() }

func (s *BaseSuite) TearDownTest() { s.NoError(os.RemoveAll(s.dir)) }

func (s *BaseSuite) write(name, data string) string {
	path := filepath.Join(s.dir, name)
	s.Require().NoError(os.WriteFile(path, []byte(data), 0o600))
	return path
}

type UserSuite struct {
	BaseSuite
	name string
}

func (s *UserSuite) SetupTest() {
	s.BaseSuite.SetupTest()
	s.name = "ann"
}
```

After, `baseFixture` is a normal struct and `userFixture` embeds a pointer to it. The helper stays on the base. `s.Run` becomes `t.Run`, and `withT` points the fixture's assertions at the subtest's `t` for the duration of the callback.

```go
type userFixture struct {
	*baseFixture
	name string
}

func newUserFixture(t *testing.T) *userFixture {
	t.Helper()
	f := &userFixture{baseFixture: newBaseFixture(t)}
	f.name = "ann"
	return f
}

func TestUser_Run(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	t.Run("nested", func(t *testing.T) {
		defer f.withT(t)()
		f.NotEmpty(f.baseFixture.dir)
	})
}
```

A test that calls `s.SetupTest()` itself, usually to reset state inside `s.Run`, keeps that method on the fixture. The constructor still calls it. `SetupSubTest` and `TearDownSubTest` become `setupSubTest` and `tearDownSubTest`. Every converted `s.Run` points the fixture at the subtest's `t`, calls setup, and defers teardown, which is testify's order.

The base converts only together with every suite that embeds it. If one derived suite must stay unchanged, the base stays too, with reason code `base`. The rules are in [rules/R001.md](rules/R001.md).

A derived `SetupTest` that does not call the base first, or a `TearDownTest` that does not call the base last, leaves the whole group unchanged. testify's order is the order the generated constructor uses.

## Subtests on an ordinary test

`testdata/migrate/subtests/sample_test.go`, migrated with `--parallelize`. Suite tests do not need that flag. Ordinary tests and their direct `t.Run` callbacks do.

These gain `t.Parallel()` on the parent and the child. The child only reads its case, or it has its own `*testing.T`:

```go
func TestTable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		in, out int
	}{{"one", 1, 2}, {"two", 2, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := double(tc.in); got != tc.out {
				t.Fatalf("double(%d) = %d", tc.in, got)
			}
		})
	}
}
```

These keep the child sequential. The parent of a safe test can still be parallel. The parent of an unsafe child stays sequential too, so the child cannot overlap other tests.

| Test | Why the child stays sequential |
| --- | --- |
| `TestDeferredTeardown` | The parent `defer` runs before parallel children resume. |
| `TestCollects` | The child appends to a slice the parent and the other children share. |
| `TestParentT` | The child calls the parent's `t`, so a failure is reported on the parent. |
| `TestEnvironmentChild` | The child calls `os.Setenv`. The whole test stays sequential. |

The file must be Go 1.22 or newer. Before that, loop variables are shared across iterations, and unsuite will not add `t.Parallel()` inside the loop. Nested `t.Run` calls are not parallelized. The full decision is in [plan-schema.md](plan-schema.md).

## Assertions as plain checks

`--assert=stdlib` rewrites testify assertions in files this run already changed. `require` becomes `t.Fatalf`. `assert` becomes `t.Errorf`. The comparison follows the type: `!=` for basic values, `bytes.Equal` for `[]byte`, `reflect.DeepEqual` for structs.

From `testdata/stdlib/plain/before/plain_test.go` and its golden:

```go
assert.Equal(t, 3, n)
assert.Equal(t, []byte("abc"), data)
assert.ErrorIs(t, wrapped, fs.ErrNotExist)
require.NoError(t, os.WriteFile(filepath.Join(t.TempDir(), "x"), nil, 0o600))
```

```go
if n != 3 {
	t.Errorf("n = %v, want 3", n)
}
if want := []byte("abc"); !bytes.Equal(data, want) {
	t.Errorf("data = %+v, want %+v", data, want)
}
if !errors.Is(wrapped, fs.ErrNotExist) {
	t.Errorf("wrapped = %v, want %v", wrapped, fs.ErrNotExist)
}
if err := os.WriteFile(filepath.Join(t.TempDir(), "x"), nil, 0o600); err != nil {
	t.Fatalf("os.WriteFile: %v", err)
}
```

A comment directly above an assertion stays above the `if`.

Some calls stay testify, and the run exits 1. The JSON `assertions` array names the call and the reason. Three from that fixture:

| Call | Reason |
| --- | --- |
| `assert.ElementsMatch`, `assert.JSONEq`, `assert.Eventually` | No standard library form has the same result. |
| `assert.Nil` on an `any` | testify also treats a typed nil inside an interface as nil. `== nil` does not. |
| `assert.Equal` whose message or binding would hide a variable the call also uses | The rewrite would change what the statement means. |

`if assert.NoError(t, err) { ... }` becomes an `if err != nil` that reports the failure, with the old body in the `else` branch, so the body still runs only when the check passes. An assertion whose bool result is used in any other way is left alone.

On a generated fixture, `f.Equal` rewrites the same way and reports through `f.t`. When every assertion on a fixture was rewritten, the embedded `*assert.Assertions` and the `Require` method are removed.

## A suite that must stay a suite

`testdata/analyze/setupwrite/sample_test.go`:

```go
func (s *SetupWriteSuite) SetupSuite() { s.Values = []int{1} }
func (s *SetupWriteSuite) TestDirect() { s.Values = []int{2} }
```

`SetupSuite` publishes `Values`. `TestDirect` replaces it. That is [P004](rules/P004.md), severity `report`. `analyze` still exits 0, because a report is not a parallel-safety error. `migrate` leaves the suite unchanged, prints the reason, and exits 1. The fix is to set `Values` in `SetupTest`, or to stop writing it after setup.

A test that only reads a field another test writes is [P006](rules/P006.md). The suite still converts. The reading test does not get `t.Parallel()`.

## Names the rewrite produces

| Suite | File | Fixture | Test method `TestGrantsReward` |
| --- | --- | --- | --- |
| `RewardsSuite` | `rewards_test.go` | `rewardsFixture`, `newRewardsFixture` | `TestRewards_GrantsReward` |
| `ProviderRepositoryTestSuite` | `provider_repository_test.go` | `providerRepositoryFixture` | `TestProviderRepository_GrantsReward` |
| `rewardsSuite` | `rewards_test.go` | `rewardsFixture` | `TestRewards_GrantsReward` |

The stem drops a final `Suite`, then a final `Test`. The fixture's first letter is lower. A leading acronym follows Go's usual spelling: `HTTPClient` becomes `httpClient` in the fixture name and `http_client_test.go` on disk.

If that file, fixture, constructor, or test name already exists in the directory, or two suites want the same one, both suites stay unchanged. An internal test package and the matching external (`package foo_test`) package share that directory, so they can collide with each other.
