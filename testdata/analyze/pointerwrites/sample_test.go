package p012

import (
	"os"
	"sync"
	"testing"
)

type sink struct {
	mu   sync.Mutex
	file *os.File
}

var direct sink
var viaPtr = &sink{}

func (o *sink) open(f *os.File) { o.mu.Lock(); o.file = f; o.mu.Unlock() }

func TestDirect(t *testing.T)     { direct.file = os.Stdout } // want "P012"
func TestViaPointer(t *testing.T) { viaPtr.open(os.Stdout) }  // want "P012"

func set(p *sink)                       { p.file = os.Stdout }
func forward(p *sink)                   { set(p) }
func TestPointerParameter(t *testing.T) { set(&direct) }    // want "P012"
func TestPointerArgument(t *testing.T)  { set(viaPtr) }     // want "P012"
func TestForwardedPointer(t *testing.T) { forward(viaPtr) } // want "P012"
func TestLocalPointer(t *testing.T)     { local := &sink{}; local.open(os.Stdout); set(local) }

type value struct{ file *os.File }

var copied value

func (v value) open()                  { v.file = os.Stdout }
func TestValueCopy(t *testing.T)       { copied.open(); local := copied; local.file = os.Stdout }
func TestRebindParameter(t *testing.T) { rebind(viaPtr) }
func rebind(p *sink)                   { p = &sink{}; _ = p }

func copyValue(v value)                        { v.file = os.Stdout }
func TestValueParameter(t *testing.T)          { copyValue(copied) }
func TestValueMethodExpression(t *testing.T)   { value.open(copied) }
func TestPointerMethodExpression(t *testing.T) { (*sink).open(viaPtr, os.Stdout) } // want "P012"
var number int

func setNumber(p *int)                    { *p = 1 }
func TestPointerDereference(t *testing.T) { setNumber(&number) } // want "P012"
