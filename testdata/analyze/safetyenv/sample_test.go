package safetyenv

import (
	"github.com/stretchr/testify/suite"
	"os"
	"testing"
)

type SafetySuite struct{ suite.Suite }

func TestSuite(t *testing.T)          { suite.Run(t, new(SafetySuite)) }
func helperSet(t *testing.T)          { _ = os.Setenv("REWARD_TTL", "1") }
func (s *SafetySuite) methodSet()     { helperSet(s.T()) }
func TestDirectSet(t *testing.T)      { _ = os.Setenv("REWARD_TTL", "1") }
func TestHelperSet(t *testing.T)      { helperSet(t); helperSet(t) }
func (s *SafetySuite) TestDirectSet() { _ = os.Setenv("REWARD_TTL", "1") }
func (s *SafetySuite) TestHelperSet() { s.methodSet() }
func TestSubSet(t *testing.T) {
	t.Run("direct", func(t *testing.T) { _ = os.Setenv("REWARD_TTL", "1") })
	t.Run("helper", func(t *testing.T) { helperSet(t) })
}
func helperTSet(t *testing.T)          { t.Setenv("T_TTL", "1") }
func (s *SafetySuite) methodTSet()     { helperTSet(s.T()) }
func TestDirectTSet(t *testing.T)      { t.Setenv("T_TTL", "1") }
func TestHelperTSet(t *testing.T)      { helperTSet(t); helperTSet(t) }
func (s *SafetySuite) TestDirectTSet() { s.T().Setenv("T_TTL", "1") }
func (s *SafetySuite) TestHelperTSet() { s.methodTSet() }
func TestSubTSet(t *testing.T) {
	t.Run("direct", func(t *testing.T) { t.Setenv("T_TTL", "1") })
	t.Run("helper", func(t *testing.T) { helperTSet(t) })
}
func helperUnset(t *testing.T)          { _ = os.Unsetenv("OLD_TTL") }
func (s *SafetySuite) methodUnset()     { helperUnset(s.T()) }
func TestDirectUnset(t *testing.T)      { _ = os.Unsetenv("OLD_TTL") }
func TestHelperUnset(t *testing.T)      { helperUnset(t); helperUnset(t) }
func (s *SafetySuite) TestDirectUnset() { _ = os.Unsetenv("OLD_TTL") }
func (s *SafetySuite) TestHelperUnset() { s.methodUnset() }
func TestSubUnset(t *testing.T) {
	t.Run("direct", func(t *testing.T) { _ = os.Unsetenv("OLD_TTL") })
	t.Run("helper", func(t *testing.T) { helperUnset(t) })
}
func helperClear(t *testing.T)          { os.Clearenv() }
func (s *SafetySuite) methodClear()     { helperClear(s.T()) }
func TestDirectClear(t *testing.T)      { os.Clearenv() }
func TestHelperClear(t *testing.T)      { helperClear(t); helperClear(t) }
func (s *SafetySuite) TestDirectClear() { os.Clearenv() }
func (s *SafetySuite) TestHelperClear() { s.methodClear() }
func TestSubClear(t *testing.T) {
	t.Run("direct", func(t *testing.T) { os.Clearenv() })
	t.Run("helper", func(t *testing.T) { helperClear(t) })
}
func recursiveA(t *testing.T)    { recursiveB(t) }
func recursiveB(t *testing.T)    { recursiveA(t); helperSet(t) }
func TestRecursive(t *testing.T) { recursiveA(t) }
func twoSites()                  { _ = os.Setenv("FIRST", "1"); _ = os.Setenv("SECOND", "2") }
func TestTwoSites(t *testing.T)  { twoSites(); twoSites() }

func (s *SafetySuite) TestSubSet() {
	s.T().Run("direct", func(t *testing.T) { _ = os.Setenv("REWARD_TTL", "1") })
	s.T().Run("helper", func(t *testing.T) { helperSet(t) })
}

func (s *SafetySuite) TestSubTSet() {
	s.T().Run("direct", func(t *testing.T) { t.Setenv("T_TTL", "1") })
	s.T().Run("helper", func(t *testing.T) { helperTSet(t) })
}

func (s *SafetySuite) TestSubUnset() {
	s.T().Run("direct", func(t *testing.T) { _ = os.Unsetenv("OLD_TTL") })
	s.T().Run("helper", func(t *testing.T) { helperUnset(t) })
}

func (s *SafetySuite) TestSubClear() {
	s.T().Run("direct", func(t *testing.T) { os.Clearenv() })
	s.T().Run("helper", func(t *testing.T) { helperClear(t) })
}
