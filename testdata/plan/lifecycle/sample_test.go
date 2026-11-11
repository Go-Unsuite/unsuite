package lifecycle

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type LifecycleSuite struct{ suite.Suite }

// Declaration order deliberately differs from lifecycle order.
func (s *LifecycleSuite) AfterTest(_, _ string)  {}
func (s *LifecycleSuite) TearDownTest()          {}
func (s *LifecycleSuite) BeforeTest(_, _ string) {}
func (s *LifecycleSuite) TearDownSuite()         {}
func (s *LifecycleSuite) SetupTest()             {}
func (s *LifecycleSuite) SetupSuite()            {}
func (s *LifecycleSuite) TestX()                 {}
func TestLifecycleSuite(t *testing.T)            { suite.Run(t, new(LifecycleSuite)) }
