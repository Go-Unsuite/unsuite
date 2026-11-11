package mocksample

import (
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"testing"
)

type MockSuite struct {
	suite.Suite
	Client mock.Mock
}

func (s *MockSuite) TestMock() { s.Client.On("Ping").Return(true) }
func TestMock(t *testing.T)    { suite.Run(t, new(MockSuite)) }
