package sample

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// OrderSuite uses the base setup as is.
type OrderSuite struct{ BaseSuite }

func (s *OrderSuite) TestWrite() {
	s.FileExists(s.write("order", "1"))
}

func TestOrder(t *testing.T) { suite.Run(t, new(OrderSuite)) }
