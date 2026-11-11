package indirecthook

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type Lifecycle struct{}

func (*Lifecycle) SetupSuite() {}

type IndirectSuite struct {
	suite.Suite
	Lifecycle
}

func (s *IndirectSuite) TestSafe() {}
func TestIndirect(t *testing.T)    { suite.Run(t, new(IndirectSuite)) }
