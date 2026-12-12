package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShadow_Converted(t *testing.T) {
	assert.Equal(t, 7, 7)
	value := func(s int) int { return s + 1 }(7)
	assert.Equal(t, 8, value)
}
