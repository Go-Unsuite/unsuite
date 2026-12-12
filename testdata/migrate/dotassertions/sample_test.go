package dotassertions

import (
	"testing"

	. "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
)

type DotSuite struct{ suite.Suite }

func (s *DotSuite) TestBound() {
	True(s.T(), true)
	Equal := 7
	s.Equal(Equal, 7)
}

func TestDot(t *testing.T) { suite.Run(t, new(DotSuite)) }
