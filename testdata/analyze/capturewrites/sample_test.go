package capturewrites

import "testing"

func TestAssign(t *testing.T) {
	x := 0
	t.Run("child", func(t *testing.T) { x = 1 })
	_ = x
}
func TestIndex(t *testing.T) {
	xs := []int{1}
	t.Run("child", func(t *testing.T) { xs[0] = 2 })
}
func TestAppend(t *testing.T) {
	xs := []int{1}
	t.Run("child", func(t *testing.T) { xs = append(xs, 2) })
}
func TestIncrement(t *testing.T) {
	x := 0
	t.Run("child", func(t *testing.T) { x++ })
}
func change(x *int) { *x = 1 }
func TestAddress(t *testing.T) {
	x := 0
	t.Run("child", func(t *testing.T) { change(&x) })
}
func TestCleanupAfter(t *testing.T) {
	xs := []int{1}
	t.Run("child", func(t *testing.T) { _ = xs[0] })
	t.Cleanup(func() { xs = nil })
}
