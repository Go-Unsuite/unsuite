package state

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// stateFixture keeps a counter.
type stateFixture struct {
	count int // mutable counter
}

func newStateFixture(t *testing.T) *stateFixture {
	t.Helper()
	f := &stateFixture{}
	return f
}

// bump changes the counter.
func (f *stateFixture) bump(t *testing.T, n int) int {
	t.Helper()
	// Add the requested amount.
	f.count += n
	return f.count
}

// TestChanges checks mutation.
func TestState_Changes(t *testing.T) {
	f := newStateFixture(t)
	assert.Equal(t, 1, f.bump(t, 1)) // first change
}
