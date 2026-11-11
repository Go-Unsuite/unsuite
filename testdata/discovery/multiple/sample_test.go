package multiple

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type ZebraSuite struct {
	suite.Suite
	Zebra string
	Alpha int
}
type AlphaSuite struct{ suite.Suite }

func (s *ZebraSuite) TestZebra() {}
func (s *ZebraSuite) TestAlpha() {}
func (s *AlphaSuite) TestWorks() {}
func TestZebra(t *testing.T)     { suite.Run(t, new(ZebraSuite)) }
func TestAlpha(t *testing.T)     { suite.Run(t, new(AlphaSuite)) }
