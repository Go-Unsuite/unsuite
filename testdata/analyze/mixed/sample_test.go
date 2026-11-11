package mixed

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

func TestEnv(t *testing.T)      { t.Setenv("UNSUITE_SAMPLE", "value") }
func TestEnvAgain(t *testing.T) { t.Setenv("UNSUITE_SAMPLE", "again") }

var shared int

type MixedSuite struct{ suite.Suite }

func (s *MixedSuite) TestShared() { shared++ }
func (s *MixedSuite) TestSafe()   {}
func TestMixed(t *testing.T)      { suite.Run(t, new(MixedSuite)) }
func TestSafe(t *testing.T)       {}
