package reported

import (
	"github.com/stretchr/testify/suite"
	"testing"
)

type ReportedSuite struct{ suite.Suite }

func (s *ReportedSuite) TearDownSuite() {}
func (s *ReportedSuite) TestExample()   {}
func TestReportedSuite(t *testing.T)    { suite.Run(t, new(ReportedSuite)) }
