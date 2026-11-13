package sample

import (
	"github.com/stretchr/testify/suite"
	"testing"
)
import (
	"fmt"
	"strings"
)

type SplitSuite struct{ suite.Suite }

func unrelated() string                { return strings.ToUpper("keep") }
func (s *SplitSuite) describe() string { return fmt.Sprintf("%d", 7) }
func (s *SplitSuite) TestSplit()       { s.Equal("7", s.describe()) }
func TestSplitSuite(t *testing.T)      { suite.Run(t, new(SplitSuite)) }
