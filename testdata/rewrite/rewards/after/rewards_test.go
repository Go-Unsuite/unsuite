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
