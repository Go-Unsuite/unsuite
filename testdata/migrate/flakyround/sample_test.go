package flakyround

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two pairs of tests share files, which static analysis cannot see. In each
// pair the writer overwrites the file while the owner waits, so the owner
// fails whenever the pair runs in parallel. The second owner only checks once
// a marker from an earlier run exists, so the first verification sees only
// TestOwner fail and the retry, with TestOwner sequential, sees TestLate fail.
var (
	ready, done         = make(chan struct{}), make(chan struct{})
	lateReady, lateDone = make(chan struct{}), make(chan struct{})
)

func file(name string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("unsuite-flakyround-%s-%d", name, os.Getpid()))
}

func own(t *testing.T, name string, ready, done chan struct{}, check bool) {
	if err := os.WriteFile(file(name), []byte("owner"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(ready)
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	got, err := os.ReadFile(file(name))
	if check && (err != nil || string(got) != "owner") {
		t.Fatalf("file = %q, %v; want owner", got, err)
	}
}

func write(t *testing.T, name string, ready, done chan struct{}) {
	select {
	case <-ready:
	case <-time.After(time.Second):
	}
	if err := os.WriteFile(file(name), []byte("writer"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(done)
}

func TestOwner(t *testing.T)  { own(t, "first", ready, done, true) }
func TestWriter(t *testing.T) { write(t, "first", ready, done) }

func TestLate(t *testing.T) {
	// The marker must outlive this process, so it sits in the package
	// directory; a run-time path keeps P013 from keeping this test sequential.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(wd, "ran.marker")
	_, err = os.Stat(marker)
	armed := err == nil
	if !armed {
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	own(t, "late", lateReady, lateDone, armed)
}

func TestLateWriter(t *testing.T) { write(t, "late", lateReady, lateDone) }
