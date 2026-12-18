package ownpass

import (
	"bytes"
	"database/sql"
	external "github.com/Go-Unsuite/unsuite/testdata/analyze/safetyexternal"
	"github.com/stretchr/testify/suite"
	"os"
	"testing"
)

var shared int
var db *sql.DB

func TestEnvironment(t *testing.T) { t.Setenv("OWN", "1") }                // want "P001"
func TestDirectory(t *testing.T)   { _ = os.Chdir(".") }                   // want "P002"
func TestUnknown(t *testing.T)     { external.Touch() }                    // want "P007"
func TestWrite(t *testing.T)       { shared++ }                            // want "P012"
func TestDatabase(t *testing.T)    { _, _ = db.Exec("DELETE FROM items") } // want "P011"
func TestRelative(t *testing.T)    { _ = os.Remove("out.txt") }            // want "P013"
type checks struct{}

func newChecks(t *testing.T) *checks { return &checks{} }
func (*checks) Check()               {}
func TestWrongT(t *testing.T) {
	c := newChecks(t)
	t.Run("child", func(t *testing.T) { c.Check() }) // want "P008"
}
func TestResource(t *testing.T) {
	resource := bytes.NewBufferString("shared")
	defer resource.Reset()
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		_ = resource.String() // want "P010"
	})
}

type StateSuite struct {
	suite.Suite
	Value int
}

func (s *StateSuite) SetupSuite() { s.Value = 1 }
func (s *StateSuite) TestWrite()  { s.Value = 2 } // want "P004"
type OrderSuite struct {
	suite.Suite
	Value int
}

func (s *OrderSuite) TestWrite() { s.Value = 1 }
func (s *OrderSuite) TestRead()  { _ = s.Value } // want "P006"
func (s *OrderSuite) SetUpTest() {}              // want "P009"
