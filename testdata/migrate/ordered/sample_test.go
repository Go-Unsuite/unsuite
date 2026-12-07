package ordered

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// OrderedSuite passes only because testify runs TestFirst before TestSecond
// on one shared struct; per-test fixtures break it, which --verify catches.
type OrderedSuite struct {
	suite.Suite
	shared int
}

func (s *OrderedSuite) TestFirst()  { s.shared = 2 }
func (s *OrderedSuite) TestSecond() { s.Equal(2, s.shared) }
func TestOrdered(t *testing.T)      { suite.Run(t, new(OrderedSuite)) }
