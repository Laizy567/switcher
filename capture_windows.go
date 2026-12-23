package main

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openSource uses Npcap, the driver that comes with Wireshark, when it is installed.
// Without it Windows itself can show IPv4 packets through a raw socket.
func openSource(s Snap) (source, error) {
	p, err := openNpcap(s)
	if err == nil {
		return p, nil
	}
	r, rawErr := openRaw(s)
	if rawErr == nil {
		return r, nil
	}
	return nil, errors.Join(err, rawErr)
}

// npcapMissing tells the screen to suggest installing Npcap. A variable for tests.
var npcapMissing = func() bool {
	_, err := loadNpcap()
	return err != nil
}

type npcapLib struct{ open, next, close, datalink uintptr }

var loadNpcap = sync.OnceValues(func() (*npcapLib, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	// The altered search path lets wpcap.dll find Packet.dll next to itself.
	h, err := windows.LoadLibraryEx(filepath.Join(dir, "Npcap", "wpcap.dll"), 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return nil, fmt.Errorf("Npcap: %w", err)
	}
	l := &npcapLib{}
	for name, p := range map[string]*uintptr{"pcap_open_live": &l.open, "pcap_next_ex": &l.next, "pcap_close": &l.close, "pcap_datalink": &l.datalink} {
		if *p, err = windows.GetProcAddress(h, name); err != nil {
			return nil, fmt.Errorf("Npcap: %s: %w", name, err)
		}
	}
	return l, nil
})

type npcap struct {
	*npcapLib
	h    uintptr
	link int
}

type pcapHeader struct {
	Sec, Usec   int32
	CapLen, Len uint32
}

func openNpcap(s Snap) (source, error) {
	l, err := loadNpcap()
	if err != nil {
		return nil, err
	}
	guid := ""
	eachAdapter(func(a *windows.IpAdapterAddresses) {
		if a.IfIndex == uint32(s.Index) {
			guid = windows.BytePtrToString(a.AdapterName)
		}
	})
	dev, err := windows.BytePtrFromString(`\Device\NPF_` + guid)
	if err != nil {
		return nil, err
	}
	var msg [256]byte
	const promiscuous, waitMs = 0, 250
	h, _, _ := syscall.SyscallN(l.open, uintptr(unsafe.Pointer(dev)), snapLen, promiscuous, waitMs, uintptr(unsafe.Pointer(&msg[0])))
	if h == 0 {
		return nil, fmt.Errorf("Npcap: %s", consoleText([]byte(windows.ByteSliceToString(msg[:]))))
	}
	p := &npcap{l, h, linkRaw}
	switch t, _, _ := syscall.SyscallN(l.datalink, h); int32(t) {
	case 1:
		p.link = linkEther
	case 12, 14, 101:
	default:
		p.close()
		return nil, fmt.Errorf("Npcap: link type %d", int32(t))
	}
	return p, nil
}

func (p *npcap) next() (packet, error) {
	var h *pcapHeader
	var data *byte
	r, _, _ := syscall.SyscallN(p.npcapLib.next, p.h, uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&data)))
	switch int32(r) {
	case 0:
		return packet{}, nil
	case 1:
		b := append([]byte(nil), unsafe.Slice(data, min(h.CapLen, snapLen))...)
		return packet{b, int(h.Len), time.Unix(int64(h.Sec), int64(h.Usec)*1000), p.link}, nil
	}
	return packet{}, errors.New("Npcap: capture stopped")
}

func (p *npcap) close() { syscall.SyscallN(p.npcapLib.close, p.h) }

type rawSocket struct {
	fd  windows.Handle
	buf []byte
}

func openRaw(s Snap) (source, error) {
	var d windows.WSAData
	if err := windows.WSAStartup(0x202, &d); err != nil {
		return nil, err
	}
	fd, err := windows.Socket(windows.AF_INET, windows.SOCK_RAW, windows.IPPROTO_IP)
	if err != nil {
		return nil, fmt.Errorf("raw socket: %w", err)
	}
	ip := net.ParseIP(s.IP).To4()
	if ip == nil {
		windows.Closesocket(fd)
		return nil, errors.New("raw socket: no IPv4 address")
	}
	err = windows.Bind(fd, &windows.SockaddrInet4{Addr: [4]byte(ip)})
	if err == nil {
		const sioRcvAll, ipLevel = 0x98000001, 3 // this computer's packets only
		mode, out := uint32(ipLevel), uint32(0)
		err = windows.WSAIoctl(fd, sioRcvAll, (*byte)(unsafe.Pointer(&mode)), 4, nil, 0, &out, nil, 0)
	}
	if err == nil {
		err = windows.SetsockoptInt(fd, windows.SOL_SOCKET, windows.SO_RCVTIMEO, 500)
	}
	if err != nil {
		windows.Closesocket(fd)
		return nil, fmt.Errorf("raw socket: %w", err)
	}
	return &rawSocket{fd, make([]byte, 65536)}, nil
}

func (r *rawSocket) next() (packet, error) {
	b := windows.WSABuf{Len: uint32(len(r.buf)), Buf: &r.buf[0]}
	var n, flags uint32
	err := windows.WSARecv(r.fd, &b, 1, &n, &flags, nil, nil)
	if err == windows.WSAETIMEDOUT {
		return packet{}, nil
	}
	if err != nil {
		return packet{}, err
	}
	return packet{append([]byte(nil), r.buf[:min(int(n), snapLen)]...), int(n), time.Now(), linkRaw}, nil
}

func (r *rawSocket) close() { windows.Closesocket(r.fd) }
