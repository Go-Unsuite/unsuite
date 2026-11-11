package subtesthook

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type SubtestSuite struct{ suite.Suite }

func (s *SubtestSuite) SetupSubTest() {}
func (s *SubtestSuite) TestX()        {}
func TestSubtestSuite(t *testing.T)   { suite.Run(t, new(SubtestSuite)) }
