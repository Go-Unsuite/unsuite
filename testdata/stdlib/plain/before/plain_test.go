package plain

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type point struct{ X, Y int }

func double(n int) int { return 2 * n }

func TestTranslated(t *testing.T) {
	n := 3
	name := "unsuite"
	data := []byte("abc")
	items := []string{"a", "b"}
	ages := map[string]int{"ann": 3}
	var nothing *point
	err := errors.New("boom")
	wrapped := fmt.Errorf("wrap: %w", fs.ErrNotExist)

	// Comments above an assertion stay with its replacement.
	assert.Equal(t, 3, n)
	assert.Equal(t, 6, double(n), "double of %d", n)
	assert.Equal(t, "unsuite", name, "100% the name")
	assert.NotEqual(t, 4, n)
	assert.Equal(t, []byte("abc"), data)
	assert.Equal(t, point{1, 2}, point{X: 1, Y: 2})
	assert.True(t, n > 2)
	assert.True(t, n == 3)
	assert.False(t, n == 4)
	assert.Nil(t, nothing)
	require.NotNil(t, ages)
	require.NoError(t, os.WriteFile(filepath.Join(t.TempDir(), "x"), nil, 0o600))
	assert.Error(t, err)
	assert.ErrorIs(t, wrapped, fs.ErrNotExist)
	assert.EqualError(t, err, "boom")
	assert.ErrorContains(t, wrapped, "not exist")
	assert.Len(t, items, 2)
	var empty string
	assert.Empty(t, empty)
	assert.NotEmpty(t, items)
	assert.Contains(t, name, "suite")
	assert.Contains(t, items, "b")
	assert.NotContains(t, ages, "bob")
	assert.Greater(t, n, 2)
	assert.LessOrEqual(t, n, 3)
	var zero int
	assert.Zero(t, zero)
	require.Equalf(t, 3, n, "n is %d", n)
}

func TestLeftAsTestify(t *testing.T) {
	assert.ElementsMatch(t, []int{1, 2}, []int{2, 1})
	var v any
	assert.Nil(t, v)
	if !assert.True(t, true) {
		return
	}
	got := 1
	assert.Equal(t, got, double(got)/2)
}

type stub struct{ name string }

func (s stub) Name() string { return s.name }

func lookup(name string) (string, error) { return name, nil }

func TestForms(t *testing.T) {
	// The body runs when the assertion passes.
	if got, err := lookup("a"); assert.NoError(t, err) {
		assert.Equal(t, "a", got)
	} else {
		t.Log("lookup failed")
	}
	if _, err := lookup("b"); !assert.NoError(t, err) {
		return
	}
	assert.Equal(t, "x", stub{"x"}.Name())
	assert.True(t, stub{"x"} == stub{name: "x"})
	assert.Regexp(t, "^a+$", "aaa")

	is := assert.New(t)
	is.Equal(2, double(1))
	check := func(n int) {
		is.Positive(n)
	}
	check(1)
}

func TestMore(t *testing.T) {
	p := &point{1, 2}
	q := p
	assert.Same(t, p, q)
	var hook func()
	assert.Nil(t, hook)
}

func TestShadowedPackage(t *testing.T) {
	// strings is a local here; earlier tests import the strings package.
	strings := []string{"abc"}
	assert.Contains(t, strings[0], "b")
}
