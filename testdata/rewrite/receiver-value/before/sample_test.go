package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type ValueSuite struct{ suite.Suite }

func helper(value any)            {}
func (s *ValueSuite) TestValue()  { helper(s) }
func TestValueSuite(t *testing.T) { suite.Run(t, new(ValueSuite)) }
