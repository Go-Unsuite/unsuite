package eligibilitybad

import "github.com/stretchr/testify/suite"

type SameSuite struct {
	suite.Suite
	Value int
}

func (s *SameSuite) SetupSuite() { s.Value = 1 }
func (s *SameSuite) TestWrite()  { s.Value = 2 }
