package sample

import (
	"os"
	"path/filepath"

	"github.com/stretchr/testify/suite"
)

// BaseSuite gives every store suite its own directory.
type BaseSuite struct {
	suite.Suite
	dir string
}

func (s *BaseSuite) SetupTest() {
	s.dir = s.T().TempDir()
}

func (s *BaseSuite) TearDownTest() {
	s.NoError(os.RemoveAll(s.dir))
}

// write puts a file in the test's directory.
func (s *BaseSuite) write(name, data string) string {
	path := filepath.Join(s.dir, name)
	s.Require().NoError(os.WriteFile(path, []byte(data), 0o600))
	return path
}
