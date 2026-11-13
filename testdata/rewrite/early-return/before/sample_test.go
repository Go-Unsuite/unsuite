package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type EarlySuite struct{ suite.Suite }

func (s *EarlySuite) SetupTest() {
	if true {
		return
	}
}
func (s *EarlySuite) TestEarly()  { s.True(true) }
func TestEarlySuite(t *testing.T) { suite.Run(t, new(EarlySuite)) }
