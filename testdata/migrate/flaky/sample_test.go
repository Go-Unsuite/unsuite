package flaky

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Both tests use one file, which static analysis cannot see. Run one at a
// time they pass; run in parallel, TestWriter overwrites the file while
// TestOwner waits, so TestOwner reads the wrong content.
var (
	ready = make(chan struct{})
	done  = make(chan struct{})
)

func sharedFile() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("unsuite-flaky-%d", os.Getpid()))
}

func TestOwner(t *testing.T) {
	if err := os.WriteFile(sharedFile(), []byte("owner"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(ready)
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	got, err := os.ReadFile(sharedFile())
	if err != nil || string(got) != "owner" {
		t.Fatalf("file = %q, %v; want owner", got, err)
	}
}

func TestWriter(t *testing.T) {
	select {
	case <-ready:
	case <-time.After(time.Second):
	}
	if err := os.WriteFile(sharedFile(), []byte("writer"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(done)
}

func TestIndependent(t *testing.T) {
	if 2*2 != 4 {
		t.Fatal("math")
	}
}
