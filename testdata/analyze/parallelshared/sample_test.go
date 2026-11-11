package parallelshared

import (
	"bytes"
	"os"
	"testing"
)

func TestParentResource(t *testing.T) {
	resource := bytes.NewBufferString("shared")
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		_ = resource.String()
	})
}
func TestParentDefer(t *testing.T) {
	resource, err := os.CreateTemp(t.TempDir(), "resource")
	if err != nil {
		t.Fatal(err)
	}
	defer resource.Close()
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		_, _ = resource.Stat()
	})
}
func TestChildResource(t *testing.T) {
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		resource := bytes.NewBufferString("own")
		_ = resource.String()
	})
}
func TestSequentialCapture(t *testing.T) {
	resource := bytes.NewBufferString("shared")
	t.Run("child", func(t *testing.T) { _ = resource.String() })
}
