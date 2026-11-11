package helpers

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type HelperSuite struct {
	suite.Suite
	Count  int
	Label  string
	Unused bool
}

func (s *HelperSuite) SetupTest() { s.reset() }
func (s *HelperSuite) reset()     { s.Count = 0 }
func (s *HelperSuite) value() int { return s.Count }
func (s *HelperSuite) TestFlow() {
	s.Label = "ready"
	s.Count += s.value()
	s.Count++
	_ = s.Label
	s.reset()
	s.reset()
	local := struct{ Count int }{}
	local.Count++
}
func TestHelpers(t *testing.T) { suite.Run(t, new(HelperSuite)) }
