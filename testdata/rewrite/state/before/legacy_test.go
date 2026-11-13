package state

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

// LegacySuite must remain byte-for-byte untouched.
type LegacySuite struct{ suite.Suite }

func (s *LegacySuite) TestOld() { s.True(true) } // keep this
func TestLegacy(t *testing.T)   { suite.Run(t, new(LegacySuite)) }
