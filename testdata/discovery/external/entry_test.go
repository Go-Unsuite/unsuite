package external_test

import (
	"testing"

	x "github.com/Go-Unsuite/unsuite/testdata/discovery/external"
	"github.com/stretchr/testify/suite"
)

func TestX(t *testing.T) {
	t.Run("outer", func(t *testing.T) {
		t.Run("inner", func(t *testing.T) {
			suite.Run(t, new(x.S))
		})
	})
}

func TestOrdinary(t *testing.T) {}
