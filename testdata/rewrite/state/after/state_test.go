package state

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stateFixture keeps a counter.
type stateFixture struct {
	*assert.Assertions
	t     *testing.T
	count int // mutable counter
}

func newStateFixture(t *testing.T) *stateFixture {
	t.Helper()
	f := &stateFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *stateFixture) Require() *require.Assertions {
	return require.New(f.t)
}

// bump changes the counter.
func (f *stateFixture) bump(n int) int {
	f.t.Helper()
	// Add the requested amount.
	f.count += n
	return f.count
}

// TestChanges checks mutation.
func TestState_Changes(t *testing.T) {
	f := newStateFixture(t)
	f.Equal(1, f.bump(1)) // first change
}
