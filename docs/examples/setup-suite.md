# SetupSuite and TearDownSuite

`SetupSuite` runs once for the package when that is safe. When it is not, both suite hooks run inside every test. These two packages were migrated separately.

## Shared once

`LedgerSuite` opens a database in `SetupSuite`, resets an `int` in `SetupTest`, and closes the database in `TearDownSuite`. The tests read `db` and write `seq`. `seq` is an `int`, so a struct copy gives each test its own. `db` is a pointer, so every test shares that database. Analysis allows the suite because the tests only read through `db`.

### Before

`store/store_test.go`:

```go
package store

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
)

type db struct{ closed bool }

func openDB() (*db, error) { return &db{}, nil }

func (d *db) Close() error {
	if d.closed {
		return errors.New("closed twice")
	}
	d.closed = true
	return nil
}

// LedgerSuite shares one database across its tests.
type LedgerSuite struct {
	suite.Suite
	db  *db
	seq int
}

// SetupSuite opens the database once.
func (s *LedgerSuite) SetupSuite() {
	db, err := openDB()
	s.Require().NoError(err)
	s.db = db
	s.T().Log("database opened")
}

// SetupTest clears the per-test counter.
func (s *LedgerSuite) SetupTest() { s.seq = 0 }

// TearDownSuite closes the shared database.
func (s *LedgerSuite) TearDownSuite() { _ = s.db.Close() }

func (s *LedgerSuite) TestOpen() {
	s.False(s.db.closed)
	s.seq++
	s.Equal(1, s.seq)
}

func (s *LedgerSuite) TestSeqResets() {
	s.Zero(s.seq)
	s.NotNil(s.db)
}

func TestLedger(t *testing.T) { suite.Run(t, new(LedgerSuite)) }
```

### Analyze

```sh
unsuite analyze ./store
```

Exit status 0. Stdout:

```text
suite LedgerSuite (store/store_test.go:23:6) convertible=true
  entry point test TestLedger (store/store_test.go:54:1)
  field Suite suite.Suite (store/store_test.go:24:8)
  field db *store.db (store/store_test.go:25:2)
  field seq int (store/store_test.go:26:2)
  hook SetupSuite (store/store_test.go:30:1) reads=[] writes=[db] calls=[]
  hook SetupTest (store/store_test.go:38:1) reads=[] writes=[seq] calls=[]
  hook TearDownSuite (store/store_test.go:41:1) reads=[db] writes=[] calls=[]
  test LedgerSuite.TestOpen (store/store_test.go:43:1) parallel=true reads=[db seq] writes=[seq] calls=[]
  test LedgerSuite.TestSeqResets (store/store_test.go:49:1) parallel=true reads=[db seq] writes=[] calls=[]
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

### Migrate

```sh
unsuite migrate --write --verify ./store
```

Exit status 0. Stderr:

```text
wrote 2 files
```

The suite moves to `store/ledger_test.go` (`Ledger` plus `_test.go`). `openDB` and the `db` type stay in `store_test.go`, because they are not part of the suite.

`store/store_test.go` after the run:

```go
package store

import "errors"

type db struct{ closed bool }

func openDB() (*db, error) { return &db{}, nil }

func (d *db) Close() error {
	if d.closed {
		return errors.New("closed twice")
	}
	d.closed = true
	return nil
}
```

`store/ledger_test.go`:

```go
package store

import (
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ledgerFixture shares one database across its tests.
type ledgerFixture struct {
	*assert.Assertions
	t   *testing.T
	db  *db
	seq int
}

var ledgerShared struct {
	once    sync.Once
	fixture *ledgerFixture
}

// SetupTest clears the per-test counter.
func newLedgerFixture(t *testing.T) *ledgerFixture {
	t.Helper()
	ledgerShared.once.Do(func() {
		f := &ledgerFixture{Assertions: assert.New(t), t: t}
		// SetupSuite opens the database once.
		db, err := openDB()
		f.Require().NoError(err)
		f.db = db
		f.t.Log("database opened")
		ledgerShared.fixture = f
	})
	if ledgerShared.fixture == nil {
		t.Fatal("SetupSuite failed in an earlier test")
	}
	f := new(ledgerFixture)
	*f = *ledgerShared.fixture
	f.Assertions, f.t = assert.New(t), t
	f.seq = 0
	return f
}

func (f *ledgerFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestMain(m *testing.M) {
	code := m.Run()
	if f := ledgerShared.fixture; f != nil {
		// TearDownSuite closes the shared database.
		_ = f.db.Close()
	}
	os.Exit(code)
}

func TestLedger_Open(t *testing.T) {
	t.Parallel()
	f := newLedgerFixture(t)
	f.False(f.db.closed)
	f.seq++
	f.Equal(1, f.seq)
}

func TestLedger_SeqResets(t *testing.T) {
	t.Parallel()
	f := newLedgerFixture(t)
	f.Zero(f.seq)
	f.NotNil(f.db)
}
```

`SetupSuite` runs under the first test's `t`, behind `sync.Once`. Later tests copy the struct, then set `seq` to `0` on the copy. That assignment is the `SetupTest` body. `TearDownSuite` runs from `TestMain` after every test, which is why it only closes `db`. In `migrate --json`, the plan records `SetupSuite` with target `suite_once` and `TearDownSuite` with target `test_main`. The shared value is named `ledgerShared`.

A slice, map, or channel field is shared the same way as `db`: the copy duplicates the header, not the backing data.

## Per-test fallback

`SessionSuite` calls `s.T().TempDir()` inside `SetupSuite`. The directory would be removed when the first test finished, while later tests still held the path. Setup runs inside every constructor instead.

### Before

`session/session_test.go`:

```go
package session

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// SessionSuite keeps files in a temporary directory.
// TempDir is tied to one test, so this setup cannot run once for the package.
type SessionSuite struct {
	suite.Suite
	dir string
}

func (s *SessionSuite) SetupSuite() {
	s.dir = s.T().TempDir()
}

func (s *SessionSuite) TestDir() {
	s.NotEmpty(s.dir)
	s.DirExists(s.dir)
}

func TestSession(t *testing.T) { suite.Run(t, new(SessionSuite)) }
```

### Analyze

```sh
unsuite analyze ./session
```

Exit status 0. The suite is `convertible=true` and `TestDir` is `parallel=true`. Analysis does not refuse the suite. The plan chooses where setup runs.

### Migrate

```sh
unsuite migrate --write --verify ./session
```

Exit status 0. Stderr:

```text
wrote 1 file
```

### After

```go
package session

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sessionFixture keeps files in a temporary directory.
// TempDir is tied to one test, so this setup cannot run once for the package.
type sessionFixture struct {
	*assert.Assertions
	t   *testing.T
	dir string
}

func newSessionFixture(t *testing.T) *sessionFixture {
	t.Helper()
	f := &sessionFixture{Assertions: assert.New(t), t: t}
	f.dir = f.t.TempDir()
	return f
}

func (f *sessionFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestSession_Dir(t *testing.T) {
	t.Parallel()
	f := newSessionFixture(t)
	f.NotEmpty(f.dir)
	f.DirExists(f.dir)
}
```

There is no `sync.Once` and no `TestMain`. `TempDir` runs in the constructor, so each test gets a directory tied to its own `t`. `migrate --json` sets `suite_setup_per_test` to:

```text
SetupSuite uses s.T() for something that would end with the first test
```

The same fallback is used when `TearDownSuite` calls assertions or helpers, when the package already has `TestMain`, or when another suite in the directory already took `TestMain`.
