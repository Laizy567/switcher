//go:build !phone

package main

import (
	"encoding/binary"
	"syscall"
	"time"
)

var npcapMissing = func() bool { return false } // Linux does not need it

type packetSocket struct {
	fd  int
	buf []byte
}

// htons gives the value in network byte order on any processor.
func htons(v uint16) uint16 {
	return binary.NativeEndian.Uint16([]byte{byte(v >> 8), byte(v)})
}

func openSource(s Snap) (source, error) {
	// Protocol 0 receives nothing until the socket is bound to its interface.
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	tv := syscall.NsecToTimeval(int64(500 * time.Millisecond))
	err = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)
	if err == nil {
		err = syscall.Bind(fd, &syscall.SockaddrLinklayer{Protocol: htons(syscall.ETH_P_ALL), Ifindex: s.Index})
	}
	if err != nil {
		syscall.Close(fd)
		return nil, err
	}
	return &packetSocket{fd, make([]byte, snapLen)}, nil
}

func (p *packetSocket) next() (packet, error) {
	n, from, err := syscall.Recvfrom(p.fd, p.buf, syscall.MSG_TRUNC) // n is the full length
	if err == syscall.EAGAIN || err == syscall.EINTR {
		return packet{}, nil
	}
	if err != nil {
		return packet{}, err
	}
	link := linkRaw // modems and tunnels have no Ethernet header
	if a, ok := from.(*syscall.SockaddrLinklayer); ok && (a.Hatype == syscall.ARPHRD_ETHER || a.Hatype == syscall.ARPHRD_LOOPBACK) {
		link = linkEther
	}
	return packet{append([]byte(nil), p.buf[:min(n, len(p.buf))]...), n, time.Now(), link}, nil
}

func (p *packetSocket) close() { syscall.Close(p.fd) }
