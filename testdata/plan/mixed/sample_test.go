package mixed

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

var shared int

type MixedSuite struct{ suite.Suite }

func (s *MixedSuite) TestSafe()        {}
func (s *MixedSuite) TestShared()      { shared++ }
func (s *MixedSuite) TestProcess()     { s.T().Setenv("PLAN_TEST", "value") }
func TestMixedSuite(t *testing.T)      { suite.Run(t, new(MixedSuite)) }
func TestOrdinarySafe(t *testing.T)    {}
func TestOrdinaryShared(t *testing.T)  { shared++ }
func TestOrdinaryProcess(t *testing.T) { t.Setenv("PLAN_TEST", "value") }
