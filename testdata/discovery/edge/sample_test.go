package edge

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type FirstSuite struct{ suite.Suite }
type SecondSuite struct{ suite.Suite }
type IndirectSuite struct{ *FirstSuite }

func (s *FirstSuite) TestWorks()  {}
func (s *SecondSuite) TestWorks() {}
func TestBoth(t *testing.T) {
	suite.Run(t, new(FirstSuite))
	suite.Run(t, new(SecondSuite))
	t.Run("zebra", func(t *testing.T) {})
	t.Run("alpha", func(t *testing.T) { t.Run("child", func(t *testing.T) {}) })
}
func TestOrdinary(t *testing.T) { t.Run("ordinary", func(t *testing.T) {}) }
func TestIndirect(t *testing.T) {
	suite.Run(t, new(IndirectSuite))
	t.Run("indirect", func(t *testing.T) {})
}
func external()
