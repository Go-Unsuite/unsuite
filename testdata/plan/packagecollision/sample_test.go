package p

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type RewardsSuite struct{ suite.Suite }

func (s *RewardsSuite) TestInternal() {}
func TestRewardsSuite(t *testing.T)   { suite.Run(t, new(RewardsSuite)) }
