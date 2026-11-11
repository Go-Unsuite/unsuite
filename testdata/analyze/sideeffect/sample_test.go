package sideeffect

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type SideEffectSuite struct {
	suite.Suite
	Shared, Own, Initialized int
}

func (s *SideEffectSuite) SetupTest()       { s.Initialized = 1 }
func (s *SideEffectSuite) TestFirst()       { s.Shared = 2 }
func (s *SideEffectSuite) TestSecond()      { _ = s.Shared }
func (s *SideEffectSuite) TestIndependent() { s.Own = 3; _ = s.Own }
func (s *SideEffectSuite) TestSetupRead()   { _ = s.Initialized }
func TestSideEffect(t *testing.T)           { suite.Run(t, new(SideEffectSuite)) }
