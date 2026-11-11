package p_test

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type REWARDSSuite struct{ suite.Suite }

func (s *REWARDSSuite) TestExternal() {}
func TestREWARDSSuite(t *testing.T)   { suite.Run(t, new(REWARDSSuite)) }
