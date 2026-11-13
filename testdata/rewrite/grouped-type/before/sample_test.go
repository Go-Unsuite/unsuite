package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type (
	GroupedSuite struct{ suite.Suite }
	Unrelated    struct{ Name string }
)

func (s *GroupedSuite) TestGrouped() { s.True(true) }
func TestGroupedSuite(t *testing.T)  { suite.Run(t, new(GroupedSuite)) }
