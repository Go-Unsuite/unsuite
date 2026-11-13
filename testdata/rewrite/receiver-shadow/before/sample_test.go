package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type ShadowSuite struct{ suite.Suite }

func (s *ShadowSuite) TestShadow() {
	s.Equal(7, 7)
	value := func(s int) int { return s + 1 }(7)
	s.Equal(8, value)
}
func TestShadowSuite(t *testing.T) { suite.Run(t, new(ShadowSuite)) }
