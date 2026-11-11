package dbreadonly

import (
	"database/sql"
	"github.com/stretchr/testify/suite"
	"testing"
)

var shared *sql.DB

func TestQuery(t *testing.T) {
	rows, _ := shared.Query("SELECT id FROM items")
	if rows != nil {
		_ = rows.Close()
	}
}
func TestQueryRow(t *testing.T) { _ = shared.QueryRow("SELECT id FROM items") }
func TestPing(t *testing.T)     { _ = shared.Ping() }

type ReadSuite struct {
	suite.Suite
	DB *sql.DB
}

func (s *ReadSuite) SetupSuite() { s.DB, _ = sql.Open("unused", "") }
func (s *ReadSuite) TestRead()   { _ = s.DB.QueryRow("SELECT 1") }
func TestReadSuite(t *testing.T) { suite.Run(t, new(ReadSuite)) }
