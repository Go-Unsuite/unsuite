package hookargument

import (
	"github.com/stretchr/testify/suite"
	"strings"
	"testing"
)

type HookSuite struct {
	suite.Suite
	Name string
}

func (s *HookSuite) BeforeTest(suiteName, testName string) { s.Name = suiteName }
func (s *HookSuite) TestSafe()                             {}
func TestHook(t *testing.T)                                { suite.Run(t, new(HookSuite)) }

// CallSuite's hooks ignore their parameters, so it converts like SetupTest.
type CallSuite struct {
	suite.Suite
	dir string
}

func (s *CallSuite) BeforeTest(_, _ string)   { s.dir = s.T().TempDir() }
func (s *CallSuite) AfterTest(string, string) { s.NotEmpty(strings.TrimSpace(s.dir)) }
func (s *CallSuite) TestDir()                 { s.DirExists(s.dir) }
func TestCall(t *testing.T)                   { suite.Run(t, new(CallSuite)) }
