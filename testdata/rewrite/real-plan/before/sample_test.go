package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type RewardsSuite struct {
	suite.Suite
	Balance int
}

func (s *RewardsSuite) SetupTest()        { s.Balance = 10 }
func (s *RewardsSuite) TearDownTest()     { s.Balance = 0 }
func (s *RewardsSuite) reward(n int)      { s.Balance += n }
func (s *RewardsSuite) TestGrantsReward() { s.reward(7); s.Equal(17, s.Balance) }
func TestRewardsSuite(t *testing.T)       { suite.Run(t, new(RewardsSuite)) }
