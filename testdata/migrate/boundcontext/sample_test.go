package boundcontext

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type BoundSuite struct{ suite.Suite }

func (s *BoundSuite) check(suffix string) {
	s.True(strings.HasSuffix(s.T().Name(), suffix))
}

func (s *BoundSuite) TestContext() {
	check := s.check
	callback := func() { s.check("child") }
	s.Run("child", func() {
		check("child")
		callback()
	})
	check("Context")
	equal := s.Equal
	equal(7, 7)
	require := s.Require
	require().Equal(7, 7)
}

func TestBound(t *testing.T) { suite.Run(t, new(BoundSuite)) }

type ShadowSuite struct{ suite.Suite }

func (s *ShadowSuite) TestLocal() {
	assert, require := 7, 7
	s.Equal(assert, require)
}

func TestShadow(t *testing.T) { suite.Run(t, new(ShadowSuite)) }

type ParamSuite struct{ suite.Suite }

func (s *ParamSuite) check(assert int) { s.Equal(7, 7) }

func (s *ParamSuite) TestParam() { s.check(7) }

func TestParam(t *testing.T) { suite.Run(t, new(ParamSuite)) }

type FieldSuite struct {
	suite.Suite
	Equal func(int, int) bool
}

func (s *FieldSuite) SetupTest() {
	s.Equal = func(a, b int) bool { return a == b }
}

func (s *FieldSuite) TestField() { s.True(s.Equal(7, 7)) }

func TestField(t *testing.T) { suite.Run(t, new(FieldSuite)) }
