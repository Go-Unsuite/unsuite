package fixtureownt

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestChildAssert(t *testing.T) {
	checks := assert.New(t)
	checks.Equal(1, 1)
	t.Run("child", func(t *testing.T) {
		checks := assert.New(t)
		checks.Equal(1, 1)
	})
}
func TestChildRequire(t *testing.T) {
	parent := t
	t.Run("child", func(child *testing.T) {
		checks := require.New(child)
		checks.Equal(1, 1)
	})
	_ = parent
}
