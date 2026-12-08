package suitepertest

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
)

func TestMain(m *testing.M) { os.Exit(m.Run()) }

// TempSuite's directory would be removed when the first test ends.
type TempSuite struct {
	suite.Suite
	dir string
}

func (s *TempSuite) SetupSuite() { s.dir = s.T().TempDir() }
func (s *TempSuite) TestDir()    { s.DirExists(s.dir) }
func TestTemp(t *testing.T)      { suite.Run(t, new(TempSuite)) }

// CheckedSuite asserts in TearDownSuite, where no test is left to report.
type CheckedSuite struct {
	suite.Suite
	n int
}

func (s *CheckedSuite) SetupSuite()    { s.n = 1 }
func (s *CheckedSuite) TearDownSuite() { s.Equal(1, s.n) }
func (s *CheckedSuite) TestN()         { s.Equal(1, s.n) }
func TestChecked(t *testing.T)         { suite.Run(t, new(CheckedSuite)) }

// ClosedSuite would need TestMain, which the package already declares.
type ClosedSuite struct {
	suite.Suite
	f *os.File
}

func (s *ClosedSuite) SetupSuite() {
	file, err := os.Open(os.DevNull)
	s.Require().NoError(err)
	s.f = file
}
func (s *ClosedSuite) TearDownSuite() { _ = s.f.Close() }
func (s *ClosedSuite) TestFile()      { s.NotNil(s.f) }
func TestClosed(t *testing.T)         { suite.Run(t, new(ClosedSuite)) }

// OnceSuite needs no teardown, so its setup still runs once.
type OnceSuite struct {
	suite.Suite
	n int
}

func (s *OnceSuite) SetupSuite() { s.n = 7 }
func (s *OnceSuite) TestN()      { s.Equal(7, s.n) }
func TestOnce(t *testing.T)      { suite.Run(t, new(OnceSuite)) }

// ShadowSuite passes a method value to s.Run, which the rewriter cannot
// convert, so it stays unchanged while the other suites convert.
type ShadowSuite struct {
	suite.Suite
	name string
}

func (s *ShadowSuite) SetupTest() { s.name = "shadow" }
func (s *ShadowSuite) check()     { s.Equal("shadow", s.name) }
func (s *ShadowSuite) TestName()  { s.Run("name", s.check) }
func TestShadow(t *testing.T)     { suite.Run(t, new(ShadowSuite)) }
