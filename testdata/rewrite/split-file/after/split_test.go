package sample

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

type splitFixture struct{}

func newSplitFixture(t *testing.T) *splitFixture {
	t.Helper()
	f := &splitFixture{}
	return f
}

func (f *splitFixture) describe(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("%d", 7)
}

func TestSplit_Converted(t *testing.T) {
	f := newSplitFixture(t)
	assert.Equal(t, "7", f.describe(t))
}
