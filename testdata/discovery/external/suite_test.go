package external

import "github.com/stretchr/testify/suite"

// S is exported only from the internal test variant.
type S struct {
	suite.Suite
	Count int
}

func (s *S) TestA() {}
