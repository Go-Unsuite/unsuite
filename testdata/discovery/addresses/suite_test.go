package addresses

import "github.com/stretchr/testify/suite"

type AddressSuite struct {
	suite.Suite
	Count int
}

func (s *AddressSuite) TestAddressWrite() {
	p := &s.Count
	*p = 1
}

func (s *AddressSuite) TestMethodValue() {
	f := s.helper
	f()
}

func (s *AddressSuite) TestGoCall() {
	go s.helper()
}

func (s *AddressSuite) helper() {}
