package setupwrite

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type SetupWriteSuite struct {
	suite.Suite
	Values []int
}

func (s *SetupWriteSuite) SetupSuite() { s.Values = []int{1} }
func (s *SetupWriteSuite) TestDirect() { s.Values = []int{2} }
func (s *SetupWriteSuite) TestHelper() { s.change(); s.change() }
func (s *SetupWriteSuite) change()     { s.Values = []int{3} }
func TestSetupWrite(t *testing.T)      { suite.Run(t, new(SetupWriteSuite)) }
