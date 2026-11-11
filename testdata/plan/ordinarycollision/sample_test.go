package ordinarycollision

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type RewardsSuite struct{ suite.Suite }

func (s *RewardsSuite) TestX()      {}
func TestRewardsSuite(t *testing.T) { suite.Run(t, new(RewardsSuite)) }
