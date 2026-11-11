package dbwrite

import (
	"context"
	"database/sql"
	"github.com/stretchr/testify/suite"
	"testing"
)

var shared *sql.DB

// These tests are analyzed statically, never executed against a database.
func TestExec(t *testing.T) { _, _ = shared.Exec("INSERT INTO items VALUES (1)") }
func TestExecContext(t *testing.T) {
	_, _ = shared.ExecContext(context.Background(), "UPDATE items SET id = 2")
}

type DatabaseSuite struct {
	suite.Suite
	DB *sql.DB
}

func (s *DatabaseSuite) SetupSuite() { s.DB, _ = sql.Open("unused", "") }
func (s *DatabaseSuite) TestWrite()  { _, _ = s.DB.Exec("DELETE FROM items") }
func (s *DatabaseSuite) TestRead()   { _ = s.DB.Ping() }
func TestDatabaseSuite(t *testing.T) { suite.Run(t, new(DatabaseSuite)) }
