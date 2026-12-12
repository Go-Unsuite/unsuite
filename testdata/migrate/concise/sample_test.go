package concise

import (
	"strings"
	"testing"

	checks "github.com/stretchr/testify/assert"
	rq "github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

type ConciseSuite struct {
	suite.Suite
	value int
}

func (s *ConciseSuite) SetupTest() { s.value = 7 }

func (s *ConciseSuite) check(suffix string) {
	s.T().Helper()
	s.Equal(7, s.value)
	s.True(strings.HasSuffix(s.T().Name(), suffix))
}

// Equal is a user helper, not testify's promoted assertion.
func (s *ConciseSuite) Equal(want, got int) bool {
	return checks.Equal(s.T(), want, got)
}

func (s *ConciseSuite) ignored(int) {}

func (s *ConciseSuite) checkValues(values ...int) { s.Len(values, 1) }

func (s *ConciseSuite) TestNested() {
	s.ignored(7)
	s.checkValues([]int{7}...)
	rq.Equal(s.T(), 7, s.value)
	s.check("Nested")
	s.Run("child", func() {
		s.check("child")
		s.Assert().Equal(7, s.value)
		s.Require().Equal(7, s.value)
		s.Run("grandchild", func() { s.check("grandchild") })
	})
	s.check("Nested")
}

func TestConcise(t *testing.T) { suite.Run(t, new(ConciseSuite)) }

// BareSuite checks plain assertions without test data.
type BareSuite struct{ suite.Suite }

func (s *BareSuite) TestPlain() { s.Require().Equal(7, 7) }

func TestBare(t *testing.T) { suite.Run(t, new(BareSuite)) }
