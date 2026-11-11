package hookspelling

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type HookSpellingSuite struct{ suite.Suite }

func (s *HookSpellingSuite) SetUpTest()             {}
func (s *HookSpellingSuite) TeardownTest()          {}
func (s *HookSpellingSuite) Setuptest()             {}
func (s *HookSpellingSuite) SetupTst()              {}
func (s *HookSpellingSuite) SetupTestx()            {}
func (s *HookSpellingSuite) SetupTesx()             {}
func (s *HookSpellingSuite) SetupSuite()            {}
func (s *HookSpellingSuite) TearDownSuite()         {}
func (s *HookSpellingSuite) SetupTest()             {}
func (s *HookSpellingSuite) TearDownTest()          {}
func (s *HookSpellingSuite) BeforeTest(_, _ string) {}
func (s *HookSpellingSuite) AfterTest(_, _ string)  {}
func (s *HookSpellingSuite) SetupSubTest()          {}
func (s *HookSpellingSuite) TearDownSubTest()       {}
func (s *HookSpellingSuite) helperData()            {}
func (s *HookSpellingSuite) TestSetupWorks()        {}
func TestHookSpelling(t *testing.T)                 { suite.Run(t, new(HookSpellingSuite)) }
