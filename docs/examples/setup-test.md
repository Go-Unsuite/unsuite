# SetupTest and TearDownTest

`CartSuite` builds a cart in `SetupTest` and clears it in `TearDownTest`. The cart type is production code in the same file. Each test only uses the cart `SetupTest` just created, so both tests can run in parallel.

## Before

```go
package cart

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type item struct {
	SKU string
	Qty int
}

type cart struct {
	items []item
}

func (c *cart) Add(sku string, qty int) {
	c.items = append(c.items, item{SKU: sku, Qty: qty})
}

func (c *cart) TotalQty() int {
	n := 0
	for _, it := range c.items {
		n += it.Qty
	}
	return n
}

func (c *cart) Clear() { c.items = nil }

// CartSuite checks the cart one test at a time.
type CartSuite struct {
	suite.Suite
	cart *cart
}

// SetupTest starts from an empty cart.
func (s *CartSuite) SetupTest() {
	s.cart = &cart{}
}

// TearDownTest drops items the test added.
func (s *CartSuite) TearDownTest() {
	s.cart.Clear()
}

func (s *CartSuite) TestAddItem() {
	s.cart.Add("mug", 2)
	s.Equal(2, s.cart.TotalQty())
}

func (s *CartSuite) TestStartsEmpty() {
	s.Zero(s.cart.TotalQty())
}

func TestCart(t *testing.T) { suite.Run(t, new(CartSuite)) }
```

## Analyze

```sh
unsuite analyze .
```

Exit status 0. Stdout:

```text
suite CartSuite (cart_test.go:33:6) convertible=true
  entry point test TestCart (cart_test.go:57:1)
  field Suite suite.Suite (cart_test.go:34:8)
  field cart *cart.cart (cart_test.go:35:2)
  hook SetupTest (cart_test.go:39:1) reads=[] writes=[cart] calls=[]
  hook TearDownTest (cart_test.go:44:1) reads=[cart] writes=[] calls=[]
  test CartSuite.TestAddItem (cart_test.go:48:1) parallel=true reads=[cart] writes=[] calls=[]
  test CartSuite.TestStartsEmpty (cart_test.go:53:1) parallel=true reads=[cart] writes=[] calls=[]
Static analysis can miss problems hidden behind interfaces and reflection; --verify is the backstop.
```

`convertible=true` means migrate will rewrite this suite. `parallel=true` means the rewrite may insert `t.Parallel()`. This suite has no findings.

## Migrate

```sh
unsuite migrate --write --verify .
```

Exit status 0. Stdout was the unified diff. Stderr:

```text
wrote 1 file
```

`cart_test.go` is rewritten in place. The file name is already the one unsuite chooses (`Cart` plus `_test.go`). The cart type stays. The suite is gone.

## After

```go
package cart

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type item struct {
	SKU string
	Qty int
}

type cart struct {
	items []item
}

func (c *cart) Add(sku string, qty int) {
	c.items = append(c.items, item{SKU: sku, Qty: qty})
}

func (c *cart) TotalQty() int {
	n := 0
	for _, it := range c.items {
		n += it.Qty
	}
	return n
}

func (c *cart) Clear() { c.items = nil }

// cartFixture checks the cart one test at a time.
type cartFixture struct {
	*assert.Assertions
	t    *testing.T
	cart *cart
}

// SetupTest starts from an empty cart.
func newCartFixture(t *testing.T) *cartFixture {
	t.Helper()
	f := &cartFixture{Assertions: assert.New(t), t: t}
	f.cart = &cart{}
	// TearDownTest drops items the test added.
	t.Cleanup(func() {
		f.cart.Clear()
	})
	return f
}

func (f *cartFixture) Require() *require.Assertions {
	return require.New(f.t)
}

func TestCart_AddItem(t *testing.T) {
	t.Parallel()
	f := newCartFixture(t)
	f.cart.Add("mug", 2)
	f.Equal(2, f.cart.TotalQty())
}

func TestCart_StartsEmpty(t *testing.T) {
	t.Parallel()
	f := newCartFixture(t)
	f.Zero(f.cart.TotalQty())
}
```

`SetupTest` is the body of `newCartFixture`. `TearDownTest` is `t.Cleanup`. `s.Equal` is still an `assert` method on the fixture. Pass `--assert=stdlib` when you also want plain `if` checks.
