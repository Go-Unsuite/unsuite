package relpath

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWritesRelative(t *testing.T) {
	if err := os.WriteFile("out.txt", nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// remove passes its argument to os.RemoveAll, like a project's file helpers.
func remove(path string) error { return os.RemoveAll(path) }

func TestRemovesThroughHelper(t *testing.T) {
	defer func() { _ = remove("app") }()
}

func TestJoinsRelative(t *testing.T) {
	if err := os.MkdirAll(filepath.Join("app", "http"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestWritesTempDir(t *testing.T) {
	if err := os.WriteFile(filepath.Join(t.TempDir(), "out.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadsRelative(t *testing.T) {
	_, _ = os.ReadFile("testdata/in.txt")
}

// writeIn writes name under dir; only dir decides where the file goes.
func writeIn(dir, name string) error {
	return os.WriteFile(filepath.Join(dir, name), nil, 0o600)
}

func TestWritesNameUnderTempDir(t *testing.T) {
	_ = writeIn(t.TempDir(), "out.txt")
}

func TestWritesUnderRelativeDir(t *testing.T) {
	_ = writeIn("out", "out.txt")
}

// envPath is a variable, like goravel's support.EnvFilePath.
var envPath = ".env"

func TestWritesThroughPathVariable(t *testing.T) {
	if err := os.WriteFile(envPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// tempPath holds no initializer path, so writes through it are not reported.
var tempPath string

func TestWritesThroughUnsetVariable(t *testing.T) {
	tempPath = filepath.Join(t.TempDir(), "out.txt")
	if err := os.WriteFile(tempPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
