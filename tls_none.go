//go:build mips || mipsle

package main

import (
	"errors"
	"net"
)

// These routers have little flash, and the TLS library takes several megabytes.
func secure(net.Conn, string, string) (net.Conn, error) {
	return nil, errors.New("https is not supported on this router, use http or ping")
}
