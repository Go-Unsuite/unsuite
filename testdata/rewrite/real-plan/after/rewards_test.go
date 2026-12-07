package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type rewardsFixture struct {
	*assert.Assertions
	t       *testing.T
	Balance int
}

func newRewardsFixture(t *testing.T) *rewardsFixture {
	t.Helper()
	f := &rewardsFixture{Assertions: assert.New(t), t: t}
	f.Balance = 10
	t.Cleanup(func() {
		f.Balance = 0
	})
	return f
}

func (f *rewardsFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func (f *rewardsFixture) reward(n int) {
	f.t.Helper()
	f.Balance += n
}

func TestRewards_GrantsReward(t *testing.T) {
	f := newRewardsFixture(t)
	f.reward(7)
	f.Equal(17, f.Balance)
}
