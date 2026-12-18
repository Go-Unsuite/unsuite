package helpercleanup

import "testing"

type database struct{ closed bool }

func (d *database) Close() { d.closed = true }
func newDB(t *testing.T) *database {
	d := &database{}
	t.Cleanup(d.Close)
	return d
}

func TestHelperCleanup(t *testing.T) {
	d := newDB(t)
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		if d.closed {
			t.Fatal("database closed before child")
		}
	})
}
