package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func helper(value any) {}

type valueFixture struct {
	*assert.Assertions
	t *testing.T
}

func newValueFixture(t *testing.T) *valueFixture {
	t.Helper()
	f := &valueFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *valueFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestValue_Converted(t *testing.T) {
	f := newValueFixture(t)
	helper(f)
}
