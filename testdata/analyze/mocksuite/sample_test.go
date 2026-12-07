package mocksuite

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

type client struct{ mock.Mock }

// SharedMockSuite creates its mock once, so every test shares expectations.
type SharedMockSuite struct {
	suite.Suite
	client *client
}

func (s *SharedMockSuite) SetupSuite() { s.client = &client{} }
func (s *SharedMockSuite) TestPing()   { s.client.On("Ping").Return(true) }
func TestSharedMock(t *testing.T)      { suite.Run(t, new(SharedMockSuite)) }

// OwnMockSuite creates a mock per test.
type OwnMockSuite struct {
	suite.Suite
	client *client
}

func (s *OwnMockSuite) SetupTest() { s.client = &client{} }
func (s *OwnMockSuite) TestPing()  { s.client.On("Ping").Return(true) }
func TestOwnMock(t *testing.T)     { suite.Run(t, new(OwnMockSuite)) }
