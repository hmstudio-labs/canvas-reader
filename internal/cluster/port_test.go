package cluster

import (
	"net"
	"testing"
)

// freePort reserves an ephemeral port and hands it back, so tests can bind
// it afterwards without clashing with each other.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}
