package deferredcancel

import (
	"context"
	"testing"
)

func TestDeferredCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		if ctx.Err() != nil { // want "P010"
			t.Fatal(ctx.Err()) // want "P010"
		}
	})
}

func TestDeferredCancelAliases(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stop := cancel
	defer stop()
	alias := ctx
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		if alias.Err() != nil { // want "P010"
			t.Fatal(alias.Err()) // want "P010"
		}
	})
}

func TestDeferredCancelValueSpec(t *testing.T) {
	var ctx, cancel = context.WithCancel(context.Background())
	var stop = cancel
	defer stop()
	var alias = ctx
	t.Run("child", func(t *testing.T) {
		t.Parallel()
		if alias.Err() != nil { // want "P010"
			t.Fatal(alias.Err()) // want "P010"
		}
	})
}
