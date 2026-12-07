package sample

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type splitFixture struct {
	*assert.Assertions
	t *testing.T
}

func newSplitFixture(t *testing.T) *splitFixture {
	t.Helper()
	f := &splitFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *splitFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func (f *splitFixture) describe() string {
	f.t.Helper()
	return fmt.Sprintf("%d", 7)
}

func TestSplit_Converted(t *testing.T) {
	f := newSplitFixture(t)
	f.Equal("7", f.describe())
}
