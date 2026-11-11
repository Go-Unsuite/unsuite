package teardown

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type TeardownSuite struct{ suite.Suite }

func (s *TeardownSuite) TearDownSuite() {}
func (s *TeardownSuite) TestSafe()      {}
func TestTeardown(t *testing.T)         { suite.Run(t, new(TeardownSuite)) }
