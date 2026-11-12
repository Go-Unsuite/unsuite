package safetyclean

import (
	"github.com/stretchr/testify/suite"
	"strings"
	"testing"
)

type CleanSuite struct{ suite.Suite }

func (s *CleanSuite) helper()    { _ = strings.ToUpper("clean") }
func (s *CleanSuite) TestClean() { s.helper() }
func TestSuite(t *testing.T)     { suite.Run(t, new(CleanSuite)) }
func TestClean(t *testing.T) {
	_ = strings.ToUpper("clean")
	t.Run("child", func(t *testing.T) { _ = strings.ToLower("CLEAN") })
}
