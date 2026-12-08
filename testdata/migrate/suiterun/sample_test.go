package sample

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type CounterSuite struct {
	suite.Suite
	count int
}

func (s *CounterSuite) SetupTest() { s.count = 1 }

// inSubtest reports whether the current t belongs to the add subtest.
func (s *CounterSuite) inSubtest() bool {
	return strings.Contains(s.T().Name(), "/add")
}

func (s *CounterSuite) TestAdd() {
	for _, n := range []int{1, 2} {
		s.Run("add", func() {
			s.count += n
			s.True(s.inSubtest())
			s.Assert().Positive(s.count)
		})
	}
	s.Equal(4, s.count)
	s.False(s.inSubtest())
}

func TestCounter(t *testing.T) { suite.Run(t, new(CounterSuite)) }

// ResetSuite rebuilds its state per subtest by calling SetupTest itself.
type ResetSuite struct {
	suite.Suite
	seen []string
}

func (s *ResetSuite) SetupTest() {
	s.seen = []string{s.T().Name()}
}

func (s *ResetSuite) TestReset() {
	for _, name := range []string{"a", "b"} {
		s.Run(name, func() {
			s.SetupTest()
			s.Len(s.seen, 1)
			s.True(strings.HasSuffix(s.seen[0], "/"+name))
		})
	}
}

func TestReset(t *testing.T) { suite.Run(t, new(ResetSuite)) }

// ClashSuite already uses f and t as local names.
type ClashSuite struct {
	suite.Suite
	total int
}

func (s *ClashSuite) SetupTest() {
	f := 2
	s.total = f
}

func (s *ClashSuite) TestClash() {
	t := s.total
	s.Equal(2, t)
	s.NotNil(s.T())
}

func TestClash(t *testing.T) { suite.Run(t, new(ClashSuite)) }

// EmbedSuite calls a method promoted from an embedded helper type.
type EmbedSuite struct {
	suite.Suite
	recorder
}

func (s *EmbedSuite) TestRecord() { s.Equal(1, s.record()) }

func TestEmbed(t *testing.T) { suite.Run(t, new(EmbedSuite)) }

// SubSuite records the order testify runs its subtest hooks in.
type SubSuite struct {
	suite.Suite
	log []string
}

func (s *SubSuite) SetupSubTest()    { s.log = append(s.log, "setup "+s.T().Name()) }
func (s *SubSuite) TearDownSubTest() { s.log = append(s.log, "teardown") }

func (s *SubSuite) TestOrder() {
	s.Run("a", func() { s.log = append(s.log, "body") })
	s.Len(s.log, 3)
	s.True(strings.HasSuffix(s.log[0], "/a"), s.log[0])
	s.Equal([]string{"body", "teardown"}, s.log[1:])
}

func TestSub(t *testing.T) { suite.Run(t, new(SubSuite)) }
