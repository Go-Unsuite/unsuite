package suiteonce

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
)

type store struct{ closed bool }

func open() (*store, error) { return &store{}, nil }

func (s *store) Close() error {
	if s.closed {
		return errors.New("closed twice")
	}
	s.closed = true
	return nil
}

// StoreSuite shares one store across its tests.
type StoreSuite struct {
	suite.Suite
	db   *store
	seen int
}

// SetupSuite opens the shared store.
func (s *StoreSuite) SetupSuite() {
	db, err := open()
	s.Require().NoError(err)
	s.db = db
	s.T().Log("store opened")
}

// SetupTest resets per-test state.
func (s *StoreSuite) SetupTest() { s.seen = 0 }

// TearDownSuite closes the shared store.
func (s *StoreSuite) TearDownSuite() { _ = s.db.Close() }

func (s *StoreSuite) TestOpen() {
	s.False(s.db.closed)
	s.seen++
	s.Equal(1, s.seen)
}

func (s *StoreSuite) TestStillOpen() {
	s.NotNil(s.db)
	s.Zero(s.seen)
}

func TestStore(t *testing.T) { suite.Run(t, new(StoreSuite)) }
