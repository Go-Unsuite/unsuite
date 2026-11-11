package hooks

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type HookSuite struct {
	suite.Suite
	Count int
}

func (s *HookSuite) SetupSuite()            { s.reset() }
func (s *HookSuite) TearDownSuite()         {}
func (s *HookSuite) SetupTest()             {}
func (s *HookSuite) TearDownTest()          {}
func (s *HookSuite) BeforeTest(_, _ string) {}
func (s *HookSuite) AfterTest(_, _ string)  {}
func (s *HookSuite) SetupSubTest()          {}
func (s *HookSuite) TearDownSubTest()       {}
func (s *HookSuite) reset()                 { s.Count = 0 }
func (s *HookSuite) TestWorks()             { s.Count++ }
func TestHooks(t *testing.T)                { suite.Run(t, &HookSuite{}) }
