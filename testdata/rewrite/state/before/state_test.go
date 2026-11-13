package state

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

// StateSuite keeps a counter.
type StateSuite struct {
	suite.Suite
	count int // mutable counter
}

// bump changes the counter.
func (s *StateSuite) bump(n int) int {
	// Add the requested amount.
	s.count += n
	return s.count
}

// TestChanges checks mutation.
func (s *StateSuite) TestChanges() {
	s.Equal(1, s.bump(1)) // first change
}
func TestState(t *testing.T) { suite.Run(t, new(StateSuite)) }
