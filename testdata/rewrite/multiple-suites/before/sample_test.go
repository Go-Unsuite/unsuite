package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type AlphaSuite struct{ suite.Suite }

func (s *AlphaSuite) TestAlpha()  { s.True(true) }
func TestAlphaSuite(t *testing.T) { suite.Run(t, new(AlphaSuite)) }

type BetaSuite struct{ suite.Suite }

func (s *BetaSuite) TestBeta()   { s.True(true) }
func TestBetaSuite(t *testing.T) { suite.Run(t, new(BetaSuite)) }
