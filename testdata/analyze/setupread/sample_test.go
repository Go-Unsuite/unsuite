package setupread

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type SetupReadSuite struct {
	suite.Suite
	Values []int
}

func (s *SetupReadSuite) SetupSuite() { s.initialize() }
func (s *SetupReadSuite) initialize() { s.Values = []int{1} }
func (s *SetupReadSuite) TestDirect() { _ = len(s.Values) }
func (s *SetupReadSuite) TestHelper() { _ = s.value() }
func (s *SetupReadSuite) value() int  { return s.Values[0] }
func TestSetupRead(t *testing.T)      { suite.Run(t, new(SetupReadSuite)) }
