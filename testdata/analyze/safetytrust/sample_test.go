package safetytrust

import (
	external "github.com/Go-Unsuite/unsuite/testdata/analyze/safetyexternal"
	"github.com/stretchr/testify/suite"
	"testing"
)

func TestDirect(t *testing.T) { external.Touch() }
func helper()                 { external.Touch() }
func TestHelper(t *testing.T) { helper() }
func TestSub(t *testing.T)    { t.Run("child", func(t *testing.T) { external.Touch() }) }

type ExternalSuite struct{ suite.Suite }

func (s *ExternalSuite) TestDirect() { external.Touch() }
func (s *ExternalSuite) TestHelper() { helper() }
func TestExternalSuite(t *testing.T) { suite.Run(t, new(ExternalSuite)) }
