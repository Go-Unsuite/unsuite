package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type shadowFixture struct {
	*assert.Assertions
	t *testing.T
}

func newShadowFixture(t *testing.T) *shadowFixture {
	t.Helper()
	f := &shadowFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *shadowFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestShadow_Converted(t *testing.T) {
	f := newShadowFixture(t)
	f.Equal(7, 7)
	value := func(s int) int { return s + 1 }(7)
	f.Equal(8, value)
}
