package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type rewardsFixture struct {
	Balance int
}

func newRewardsFixture(t *testing.T) *rewardsFixture {
	t.Helper()
	f := &rewardsFixture{}
	f.Balance = 10
	t.Cleanup(func() {
		f.Balance = 0
	})
	return f
}

func (f *rewardsFixture) reward(t *testing.T, n int) {
	t.Helper()
	f.Balance += n
}

func TestRewards_GrantsReward(t *testing.T) {
	f := newRewardsFixture(t)
	f.reward(t, 7)
	assert.Equal(t, 17, f.Balance)
}
