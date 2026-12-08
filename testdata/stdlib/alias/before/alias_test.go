package alias

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
)

// errors takes the standard package's name, as goravel's own errors package
// does, so the rewrite imports it as stderrors.
var errors = []error{fs.ErrNotExist}

func TestAlias(t *testing.T) {
	assert.ErrorIs(t, errors[0], fs.ErrNotExist)
}
