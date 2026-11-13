package main

import (
	"bytes"
	_ "github.com/mchau/unsuite/internal/testutil"
	"testing"
)

func TestRunPrintsProjectName(t *testing.T) {
	var output bytes.Buffer
	run(&output)
	if output.String() != "unsuite\n" {
		t.Fatalf("output = %q", output.String())
	}
}
