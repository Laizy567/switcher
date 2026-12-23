//go:build !mips && !mipsle

package main

import (
	"crypto/tls"
	"net"
)

// secure starts HTTPS and checks the certificate.
func secure(c net.Conn, host, minVersion string) (net.Conn, error) {
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if minVersion == "1.3" {
		cfg.MinVersion = tls.VersionTLS13
	}
	t := tls.Client(c, cfg)
	return t, t.Handshake()
}
