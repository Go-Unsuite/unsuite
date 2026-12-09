package sample

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
)

// UserSuite inherits the directory and adds a user name.
type UserSuite struct {
	BaseSuite
	name string
}

func (s *UserSuite) SetupTest() {
	s.BaseSuite.SetupTest()
	s.name = "ann"
}

func (s *UserSuite) TestWrite() {
	path := s.write("user", s.name)
	data, err := os.ReadFile(path)
	s.NoError(err)
	s.Equal("ann", string(data))
}

func (s *UserSuite) TestRun() {
	s.Run("nested", func() {
		s.NotEmpty(s.BaseSuite.dir)
	})
}

func TestUser(t *testing.T) { suite.Run(t, new(UserSuite)) }
