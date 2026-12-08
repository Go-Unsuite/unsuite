package split

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// WorkerSuite converts in place, and its other method lives in unique_test.go.
type WorkerSuite struct {
	suite.Suite
}

func (s *WorkerSuite) TestHere() { s.True(true) }

func TestWorker(t *testing.T) { suite.Run(t, new(WorkerSuite)) }
