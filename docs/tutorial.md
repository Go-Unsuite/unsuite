# Convert one testify suite

You will turn a testify suite into a plain Go test. Each test builds its own fixture, and `t.Parallel()` is added because nothing in the test is shared.

By the end you can run `unsuite migrate` on a package and read the file it writes.

## What you'll need

- A Go module. unsuite is built with the Go version in its `go.mod` (1.26). The binary cannot read a module whose language version is newer than the Go that built unsuite. Rebuild unsuite with that newer toolchain if `load packages` reports this. Subtests inside a `for` loop are parallelized only in files that use Go 1.22 or newer.
- A module that already depends on `github.com/stretchr/testify`.

Install the command:

```sh
go install github.com/Go-Unsuite/unsuite/cmd/unsuite@latest
```

From a clone of this repository, `go run ./cmd/unsuite` does the same thing.

## Step 1: Write the suite

Create `rewards/rewards_test.go` in a module:

```go
package rewards

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type database struct{}

func (*database) Close() error { return nil }

type service struct{}

func (*service) Grant() (int, error) { return 7, nil }

// RewardsSuite exercises rewards.
type RewardsSuite struct {
	suite.Suite
	db  *database // per-test connection
	svc *service
}

// SetupTest opens the resources.
func (s *RewardsSuite) SetupTest() {
	// Create a fresh connection.
	s.db = &database{}
	s.svc = &service{}
}

// TearDownTest closes the resources.
func (s *RewardsSuite) TearDownTest() {
	s.NoError(s.db.Close()) // close the connection
}

// AssertValidReward checks the reward.
func (s *RewardsSuite) AssertValidReward(reward int) {
	s.Equal(7, reward) // reward value
}

// TestGrantsReward grants a reward.
func (s *RewardsSuite) TestGrantsReward() {
	// Grant once.
	reward, err := s.svc.Grant()
	s.NoError(err)
	s.Require().NotZero(reward)
	s.AssertValidReward(reward)
	s.T().Log("granted")
}

func TestRewards(t *testing.T) { suite.Run(t, new(RewardsSuite)) }
```

testify runs `TestGrantsReward` on one shared `RewardsSuite` value. That is safe only while the tests run one at a time. This suite has a single test, and its setup creates new values every time, so it can run in parallel with other tests in the package.

## Step 2: See what analysis says

From the module root:

```sh
unsuite analyze ./rewards
```

Text output lists the suite, its fields, hooks, helpers, and tests, then any findings. This suite has none. `--json` prints the same report as one document. The field list and exit codes are in [cli.md](cli.md). Findings and their severities are in [rules/schema.md](rules/schema.md).

Exit status `0` means no finding has severity `error` or `blocks-parallel`, and every matched package loaded. A `report` finding (the suite must stay a suite) does not by itself change the exit status. `migrate` still refuses to convert that suite.

## Step 3: Preview the rewrite

Flags go before package patterns.

```sh
unsuite migrate ./rewards
```

Nothing is written. stdout is a unified diff. The suite stays in `rewards_test.go` because that is already the file name unsuite would choose (`Rewards` + `_test.go`). The result matches the listing below. Comments on the setup and the helper stay attached to the same lines.

```go
package rewards

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type database struct{}

func (*database) Close() error { return nil }

type service struct{}

func (*service) Grant() (int, error) { return 7, nil }

// rewardsFixture exercises rewards.
type rewardsFixture struct {
	*assert.Assertions
	t   *testing.T
	db  *database // per-test connection
	svc *service
}

// SetupTest opens the resources.
func newRewardsFixture(t *testing.T) *rewardsFixture {
	t.Helper()
	f := &rewardsFixture{Assertions: assert.New(t), t: t}
	// Create a fresh connection.
	f.db = &database{}
	f.svc = &service{}
	// TearDownTest closes the resources.
	t.Cleanup(func() {
		f.NoError(f.db.Close()) // close the connection
	})
	return f
}

func (f *rewardsFixture) Require() *require.Assertions {
	return require.New(f.t)
}

// AssertValidReward checks the reward.
func (f *rewardsFixture) AssertValidReward(reward int) {
	f.t.Helper()
	f.Equal(7, reward) // reward value
}

// TestGrantsReward grants a reward.
func TestRewards_GrantsReward(t *testing.T) {
	t.Parallel()
	f := newRewardsFixture(t)
	// Grant once.
	reward, err := f.svc.Grant()
	f.NoError(err)
	f.Require().NotZero(reward)
	f.AssertValidReward(reward)
	t.Log("granted")
}
```

What changed:

- `suite.Run` is gone. The test is `TestRewards_GrantsReward`.
- `SetupTest` is the body of `newRewardsFixture`. `TearDownTest` is `t.Cleanup`, so it runs after the test even when the test fails.
- `s.Equal` is still `assert`. Pass `--assert=stdlib` when you also want plain `if` checks. See [examples/stdlib-assertions.md](examples/stdlib-assertions.md).
- `s.T().Log` became `t.Log` because this method is the test. Inside a helper it would be `f.t.Log`.
- `t.Parallel()` is first, before the fixture is built.

## Step 4: Write it, after the tests pass

```sh
unsuite migrate --write --verify ./rewards
```

`--verify` runs `go vet` and `go test -race -shuffle=on` against an overlay, so the working tree stays untouched until those commands pass. `--write` then updates the files. Packages that fail verification are left as they were and listed on stderr.

```sh
go test -race -shuffle=on ./rewards
```

## What you built

`rewards` no longer imports `suite`. The next test you add to this file should follow the same shape: `t.Parallel()`, then `f := newRewardsFixture(t)`, and use `f` for assertions.

Next:

- [examples/README.md](examples/README.md) for setup that runs once, embedded base suites, subtests, and assertions.
- [how-to.md](how-to.md) for a module that does not convert cleanly.
- [explanation.md](explanation.md) for why the fixture is copied, and why some tests stay sequential.
