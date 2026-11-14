package sharedparallel

import "testing"

var shared int

func TestSequential(t *testing.T) { shared++ }
func TestParallel(t *testing.T) {
	t.Parallel()
	shared++
}

var values = map[string]int{}

func TestParallelMap(t *testing.T) {
	t.Parallel()
	values["key"] = 1
}

// Parenthesized targets have distinct upstream and P012 source positions.
// Exact-position suppression must not discard the upstream diagnostic here.
func TestParallelParen(t *testing.T) {
	t.Parallel()
	(shared)++
}
func TestSequentialParen(t *testing.T) {
	(shared)++
}
