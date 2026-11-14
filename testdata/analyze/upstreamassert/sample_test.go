package upstreamassert

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"testing"
)

func actual() int              { return 2 }
func TestSwapped(t *testing.T) { assert.Equal(t, actual(), 1) }

type AssertionSuite struct{ suite.Suite }

func (s *AssertionSuite) TestSwapped() { s.Equal(actual(), 1) }
