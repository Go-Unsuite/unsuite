package fixture

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// counterFixture holds a counter for each test.
type counterFixture struct {
	*assert.Assertions
	t     *testing.T
	count int
}

func newCounterFixture(t *testing.T) *counterFixture {
	t.Helper()
	f := &counterFixture{Assertions: assert.New(t), t: t}
	f.count = 1
	return f
}

func (f *counterFixture) Require() *require.Assertions {
	return require.New(f.t)
}

// withT points f at a subtest's t and returns a func that restores the parent's.
func (f *counterFixture) withT(t *testing.T) func() {
	assertions, parent := f.Assertions, f.t
	f.Assertions, f.t = assert.New(t), t
	return func() { f.Assertions, f.t = assertions, parent }
}

func (f *counterFixture) checkPositive() {
	f.t.Helper()
	f.Greater(f.count, 0)
}

func TestCounter_Increment(t *testing.T) {
	t.Parallel()
	f := newCounterFixture(t)
	f.count++
	f.Equal(2, f.count)
	var err error
	f.Require().NoError(err)
	t.Run("again", func(t *testing.T) {
		defer f.withT(t)()
		f.count++
		f.Equal(3, f.count)
		f.Assertions.Positive(f.count)
	})
	f.checkPositive()
}

// listFixture keeps its assertions: ElementsMatch has no plain form.
type listFixture struct {
	*assert.Assertions
	t *testing.T
}

func newListFixture(t *testing.T) *listFixture {
	t.Helper()
	return &listFixture{Assertions: assert.New(t), t: t}
}

func TestList_Match(t *testing.T) {
	t.Parallel()
	f := newListFixture(t)
	f.ElementsMatch([]int{1, 2}, []int{2, 1})
	f.Len([]int{1}, 1)
}

func TestCounter_Start(t *testing.T) {
	t.Parallel()
	f := newCounterFixture(t)
	f.Equal(1, 1)
}

func TestCounter_Arguments(t *testing.T) {
	t.Parallel()
	f := newCounterFixture(t)
	// f stays: the rewritten check still reads f.count.
	f.Equal(1, f.count)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Require().Positive(f.count)
	}()
	<-done
}

func TestCounter_Nested(t *testing.T) {
	t.Parallel()
	f := newCounterFixture(t)
	f.Require().NoError(func() error {
		f.Require().Positive(f.count)
		return nil
	}())
}

func TestCounter_Closure(t *testing.T) {
	t.Parallel()
	f := newCounterFixture(t)
	run := func() { f.Equal(1, 1) }
	run()
}
