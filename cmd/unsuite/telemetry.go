package main

import (
	"fmt"
	"os"
	"time"
)

type timings map[string]float64

func (t timings) measure(stage string) func() {
	start := time.Now()
	return func() {
		if t != nil {
			t[stage] += time.Since(start).Seconds()
		}
	}
}

func progress(o options, message string) {
	if o.Progress {
		fmt.Fprintln(os.Stderr, message)
	}
}
