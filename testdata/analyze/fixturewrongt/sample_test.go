package fixturewrongt

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"testing"
)

func TestParentAssert(t *testing.T) {
	checks := assert.New(t)
	t.Run("child", func(t *testing.T) { checks.Equal(1, 1) })
}
func TestParentRequire(t *testing.T) {
	checks := require.New(t)
	t.Run("child", func(t *testing.T) { checks.Equal(1, 1) })
}

type FixtureSuite struct{ suite.Suite }

func (s *FixtureSuite) TestParentSuiteAssertion() {
	checks := s.Assert()
	s.T().Run("child", func(t *testing.T) { checks.Equal(1, 1) })
}
func TestFixtureSuite(t *testing.T) { suite.Run(t, new(FixtureSuite)) }
