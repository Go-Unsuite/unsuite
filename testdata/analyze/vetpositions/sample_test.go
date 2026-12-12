package vetpositions

import (
	"github.com/Go-Unsuite/unsuite/testdata/analyze/vetpositions/helper"
	"testing"
)

var shared int

func TestBeforeParallel(t *testing.T) {
	shared++
	t.Parallel()
}
func TestImportedHelper(t *testing.T) { helper.Environment() }
