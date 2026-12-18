package p010

import "testing"

func inputs() []int { return []int{1, 2, 3} }

func TestSamplingProperties(t *testing.T) {
	xs := inputs()
	t.Run("positive", func(t *testing.T) {
		for _, x := range xs {
			if x <= 0 {
				t.Fatal(x)
			}
		}
	})
	t.Run("small", func(t *testing.T) {
		if len(xs) > 10 {
			t.Fatal(len(xs))
		}
	})
}
