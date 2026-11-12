package safetydir

import (
	"github.com/stretchr/testify/suite"
	"os"
	"testing"
)

type SafetySuite struct{ suite.Suite }

func TestSuite(t *testing.T)         { suite.Run(t, new(SafetySuite)) }
func helperOS(t *testing.T)          { _ = os.Chdir(".") }
func (s *SafetySuite) methodOS()     { helperOS(s.T()) }
func TestDirectOS(t *testing.T)      { _ = os.Chdir(".") }
func TestHelperOS(t *testing.T)      { helperOS(t); helperOS(t) }
func (s *SafetySuite) TestDirectOS() { _ = os.Chdir(".") }
func (s *SafetySuite) TestHelperOS() { s.methodOS() }
func TestSubOS(t *testing.T) {
	t.Run("direct", func(t *testing.T) { _ = os.Chdir(".") })
	t.Run("helper", func(t *testing.T) { helperOS(t) })
}
func helperT(t *testing.T)          { t.Chdir(".") }
func (s *SafetySuite) methodT()     { helperT(s.T()) }
func TestDirectT(t *testing.T)      { t.Chdir(".") }
func TestHelperT(t *testing.T)      { helperT(t); helperT(t) }
func (s *SafetySuite) TestDirectT() { s.T().Chdir(".") }
func (s *SafetySuite) TestHelperT() { s.methodT() }
func TestSubT(t *testing.T) {
	t.Run("direct", func(t *testing.T) { t.Chdir(".") })
	t.Run("helper", func(t *testing.T) { helperT(t) })
}
func recursiveA(t *testing.T)    { recursiveB(t) }
func recursiveB(t *testing.T)    { recursiveA(t); helperOS(t) }
func TestRecursive(t *testing.T) { recursiveA(t) }

func (s *SafetySuite) TestSubOS() {
	s.T().Run("direct", func(t *testing.T) { _ = os.Chdir(".") })
	s.T().Run("helper", func(t *testing.T) { helperOS(t) })
}

func (s *SafetySuite) TestSubT() {
	s.T().Run("direct", func(t *testing.T) { t.Chdir(".") })
	s.T().Run("helper", func(t *testing.T) { helperT(t) })
}
