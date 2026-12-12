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
	db  *database // per-test connection
	svc *service
}

// SetupTest opens the resources.
func newRewardsFixture(t *testing.T) *rewardsFixture {
	t.Helper()
	f := &rewardsFixture{}
	// Create a fresh connection.
	f.db = &database{}
	f.svc = &service{}
	// TearDownTest closes the resources.
	t.Cleanup(func() {
		assert.NoError(t, f.db.Close()) // close the connection
	})
	return f
}

// AssertValidReward checks the reward.
func (f *rewardsFixture) AssertValidReward(t *testing.T, reward int) {
	t.Helper()
	assert.Equal(t, 7, reward) // reward value
}

// TestGrantsReward grants a reward.
func TestRewards_GrantsReward(t *testing.T) {
	t.Parallel()
	f := newRewardsFixture(t)
	// Grant once.
	reward, err := f.svc.Grant()
	assert.NoError(t, err)
	require.NotZero(t, reward)
	f.AssertValidReward(t, reward)
	t.Log("granted")
}
