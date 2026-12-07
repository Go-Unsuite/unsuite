package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type alphaFixture struct {
	*assert.Assertions
	t *testing.T
}

func newAlphaFixture(t *testing.T) *alphaFixture {
	t.Helper()
	f := &alphaFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *alphaFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestAlpha_Converted(t *testing.T) {
	f := newAlphaFixture(t)
	f.True(true)
}

type betaFixture struct {
	*assert.Assertions
	t *testing.T
}

func newBetaFixture(t *testing.T) *betaFixture {
	t.Helper()
	f := &betaFixture{Assertions: assert.New(t), t: t}
	return f
}

func (f *betaFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestBeta_Converted(t *testing.T) {
	f := newBetaFixture(t)
	f.True(true)
}
