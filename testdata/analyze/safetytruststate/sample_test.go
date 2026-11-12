package safetytruststate

import (
	external "github.com/mchau/unsuite/testdata/analyze/safetyexternal"
	"testing"
)

func TestEnvironment(t *testing.T) { external.Environment() }
func TestDirectory(t *testing.T)   { external.Directory() }
