package rewards

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type database struct{}

func (*database) Close() error { return nil }

type service struct{}

func (*service) Grant() (int, error) { return 7, nil }

// RewardsSuite exercises rewards.
type RewardsSuite struct {
	suite.Suite
	db  *database // per-test connection
	svc *service
}

// SetupTest opens the resources.
func (s *RewardsSuite) SetupTest() {
	// Create a fresh connection.
	s.db = &database{}
	s.svc = &service{}
}

// TearDownTest closes the resources.
func (s *RewardsSuite) TearDownTest() {
	s.NoError(s.db.Close()) // close the connection
}

// AssertValidReward checks the reward.
func (s *RewardsSuite) AssertValidReward(reward int) {
	s.Equal(7, reward) // reward value
}

// TestGrantsReward grants a reward.
func (s *RewardsSuite) TestGrantsReward() {
	// Grant once.
	reward, err := s.svc.Grant()
	s.NoError(err)
	s.Require().NotZero(reward)
	s.AssertValidReward(reward)
	s.T().Log("granted")
}

func TestRewards(t *testing.T) { suite.Run(t, new(RewardsSuite)) }
