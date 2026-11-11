package clean

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type RewardsSuite struct {
	suite.Suite
	Balance int
}

func (s *RewardsSuite) SetupTest()        { s.Balance = 1 }
func (s *RewardsSuite) TearDownTest()     { s.Balance = 0 }
func (s *RewardsSuite) reward()           { s.Balance++ }
func (s *RewardsSuite) TestGrantsReward() { s.reward() }
func TestRewardsSuite(t *testing.T)       { suite.Run(t, new(RewardsSuite)) }
