package plain

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type PlainSuite struct {
	suite.Suite
	Count int
	Label string
}

func (s *PlainSuite) TestWorks() { _ = s.Label }
func TestPlain(t *testing.T)     { suite.Run(t, new(PlainSuite)) }
