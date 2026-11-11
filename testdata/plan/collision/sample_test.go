package collision

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type RewardsSuite struct{ suite.Suite }
type Rewards struct{ suite.Suite }

func (s *RewardsSuite) TestExample() {}
func (s *Rewards) TestExample()      {}
func TestSuites(t *testing.T) {
	suite.Run(t, new(RewardsSuite))
	suite.Run(t, new(Rewards))
}
