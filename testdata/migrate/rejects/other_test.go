package rejects

import errors "github.com/stretchr/testify/assert"

func (s *ClashSuite) TestOther() { errors.True(s.T(), true) }
