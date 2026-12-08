package entrywork

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
)

// WorkSuite's entry point writes a file and fills a field before running it.
type WorkSuite struct {
	suite.Suite
	path string
}

func (s *WorkSuite) TestPath() { s.FileExists(s.path) }

func TestWork(t *testing.T) {
	path := t.TempDir() + "/env"
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	suite.Run(t, &WorkSuite{path: path})
}

// PlainSuite's entry point only runs it, so it converts.
type PlainSuite struct {
	suite.Suite
}

func (s *PlainSuite) TestTrue() { s.True(true) }

func TestPlain(t *testing.T) {
	t.Parallel()
	suite.Run(t, &PlainSuite{})
}
