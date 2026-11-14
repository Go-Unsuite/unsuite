package upstreamflaky

import (
	"github.com/stretchr/testify/assert"
	"net"
	"testing"
	"time"
)

func TestSleep(t *testing.T) {
	time.Sleep(time.Second)
	assert.True(t, true)
}
func TestPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
}
func TestEnvironment(t *testing.T) { t.Setenv("EXAMPLE", "value") }
