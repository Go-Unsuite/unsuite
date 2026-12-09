package custombase

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type Base struct{ suite.Suite }
type CustomSuite struct{ *Base }

func (s *CustomSuite) TestSafe() {}
func TestCustom(t *testing.T)    { suite.Run(t, new(CustomSuite)) }
