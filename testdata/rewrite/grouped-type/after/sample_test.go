package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type (
	Unrelated struct{ Name string }
)

func TestGrouped_Converted(t *testing.T) {
	assert.True(t, true)
}
