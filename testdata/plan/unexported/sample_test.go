package unexported

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type rewardsSuite struct {
	suite.Suite
	Balance int
}

func (s *rewardsSuite) TestX()      { s.Balance++ }
func TestRewardsSuite(t *testing.T) { suite.Run(t, new(rewardsSuite)) }
