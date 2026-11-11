package hookargument

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type HookSuite struct {
	suite.Suite
	Name string
}

func (s *HookSuite) BeforeTest(suiteName, testName string) { s.Name = suiteName }
func (s *HookSuite) TestSafe()                             {}
func TestHook(t *testing.T)                                { suite.Run(t, new(HookSuite)) }
