package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	Unrelated struct{ Name string }
)

type groupedFixture struct {
	*assert.Assertions
	t *testing.T
}

func newGroupedFixture(t *testing.T) *groupedFixture {
	t.Helper()
	f := &groupedFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *groupedFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestGrouped_Converted(t *testing.T) {
	f := newGroupedFixture(t)
	f.True(true)
}
