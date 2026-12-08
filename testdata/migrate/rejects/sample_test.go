package rejects

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

// shout keeps this file using the strings package after PruneSuite moves.
func shout(s string) string { return strings.ToUpper(s) }

// PruneSuite has a local variable named strings, which is not the package.
type PruneSuite struct {
	suite.Suite
}

type box struct{ n int }

func (s *PruneSuite) TestLocal() {
	strings := box{n: 1}
	s.Equal(1, strings.n)
	s.Equal("A", shout("a"))
}

func TestPrune(t *testing.T) { suite.Run(t, new(PruneSuite)) }

// BenchSuite is built by a benchmark, which would lose the type.
type BenchSuite struct {
	suite.Suite
}

func (s *BenchSuite) TestNothing() {}

func TestBench(t *testing.T) { suite.Run(t, new(BenchSuite)) }

func BenchmarkBench(b *testing.B) {
	s := new(BenchSuite)
	_ = s
}

// GoSuite asserts from a goroutine that outlives its s.Run subtest.
type GoSuite struct {
	suite.Suite
}

func (s *GoSuite) TestLeak() {
	s.Run("leak", func() {
		go func() { s.True(true) }()
		time.Sleep(time.Millisecond)
	})
}

func TestGo(t *testing.T) { suite.Run(t, new(GoSuite)) }

// ClashSuite's methods use two different packages named errors.
type ClashSuite struct {
	suite.Suite
}

func (s *ClashSuite) TestStd() { s.Error(errors.New("x")) }

func TestClash(t *testing.T) { suite.Run(t, new(ClashSuite)) }

// GoTableSuite starts the goroutine from a table case the subtest calls.
type GoTableSuite struct {
	suite.Suite
}

func (s *GoTableSuite) TestLeak() {
	cases := []func(){func() {
		done := make(chan struct{})
		go func() { s.True(true); close(done) }()
		<-done
	}}
	for _, c := range cases {
		s.Run("case", func() { c() })
	}
}

func TestGoTable(t *testing.T) { suite.Run(t, new(GoTableSuite)) }
