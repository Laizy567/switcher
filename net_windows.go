package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Two /1 prefixes cover all IPv4 addresses and win over the default route.
var halves = [][4]byte{{0, 0, 0, 0}, {128, 0, 0, 0}}

func checkPrivileges() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("запустите от имени администратора / run as Administrator")
	}
	return nil
}

// Names by which Windows knows the running program and its autostart task.
const (
	mutexName = `Global\switcher`
	appClass  = "SwitcherApp"
	taskName  = "switcher"
)

func singleInstance() (func(), error) {
	name, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

// Windows picks the outgoing interface by source address.
func bindDialer(d *net.Dialer, proto, _, ip string) {
	d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(ip)}
	if proto == "udp" {
		d.LocalAddr = &net.UDPAddr{IP: net.ParseIP(ip)}
	}
}

// ping uses the system's own function: raw sockets are closed by the firewall.
func ping(to net.IP, _ string, s Snap, timeout time.Duration) error {
	from, dst := net.ParseIP(s.IP).To4(), to.To4()
	if from == nil || dst == nil {
		return errors.New("ping: no IPv4 address")
	}
	h, _, err := iphlpapi.NewProc("IcmpCreateFile").Call()
	if windows.Handle(h) == windows.InvalidHandle {
		return fmt.Errorf("ping: %w", err)
	}
	defer iphlpapi.NewProc("IcmpCloseHandle").Call(h)
	data := []byte("switcher")
	var reply [16]uint64 // address, status, time and the data
	n, _, err := iphlpapi.NewProc("IcmpSendEcho2Ex").Call(h, 0, 0, 0,
		uintptr(binary.LittleEndian.Uint32(from)), uintptr(binary.LittleEndian.Uint32(dst)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0,
		uintptr(unsafe.Pointer(&reply[0])), unsafe.Sizeof(reply), uintptr(timeout.Milliseconds()))
	if n == 0 {
		return fmt.Errorf("ping: %w", err)
	}
	if status := uint32(reply[0] >> 32); status != 0 {
		return fmt.Errorf("ping: status %d", status)
	}
	return nil
}

// adapterRow returns the counters and the kind of an adapter.
func adapterRow(index int) (r windows.MibIfRow2, ok bool) {
	r.InterfaceIndex = uint32(index)
	return r, index != 0 && windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &r) == nil
}

func traffic(_ string, index int) (rx, tx uint64, ok bool) {
	r, ok := adapterRow(index)
	return r.InOctets, r.OutOctets, ok
}

// adapters lists the network cards by name with their models. Virtual ones are left
// out: they do not lead to the internet by themselves.
func adapters() (names []string, models map[string]string) {
	models = map[string]string{}
	var virtual []string
	eachAdapter(func(a *windows.IpAdapterAddresses) {
		const ppp, loopback, hardware, mobile, mobile2 = 23, 24, 1, 243, 244
		name := windows.UTF16PtrToString(a.FriendlyName)
		models[name] = windows.UTF16PtrToString(a.Description)
		r, _ := adapterRow(int(a.IfIndex))
		switch {
		case a.IfType == loopback:
		case r.InterfaceAndOperStatusFlags&hardware != 0, a.IfType == ppp, a.IfType == mobile, a.IfType == mobile2:
			names = append(names, name)
		default:
			virtual = append(virtual, name)
		}
	})
	if len(names) == 0 {
		names = virtual
	}
	return names, models
}

// defaultInterface is the one that Windows itself prefers for the internet.
func defaultInterface() string {
	rows, err := listRoutes()
	if err != nil {
		return ""
	}
	name, best := "", uint32(math.MaxUint32)
	eachAdapter(func(a *windows.IpAdapterAddresses) {
		for i := range rows {
			r := &rows[i]
			if r.InterfaceIndex != a.IfIndex || r.DestinationPrefix.PrefixLength != 0 || a.OperStatus != windows.IfOperStatusUp {
				continue
			}
			if m := r.Metric + a.Ipv4Metric; m < best {
				name, best = windows.UTF16PtrToString(a.FriendlyName), m
			}
		}
	})
	return name
}

// eachAdapter calls f for every network adapter.
func eachAdapter(f func(*windows.IpAdapterAddresses)) {
	size := uint32(16 * 1024)
	for range 3 {
		buf := make([]uint64, size/8+1) // uint64 keeps the structures aligned
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_INCLUDE_GATEWAYS, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err == nil {
			for a := first; a != nil; a = a.Next {
				f(a)
			}
		}
		return
	}
}

func gateway(_ string, index int) string {
	gw := ""
	eachAdapter(func(a *windows.IpAdapterAddresses) {
		if a.IfIndex != uint32(index) {
			return
		}
		for g := a.FirstGatewayAddress; g != nil && gw == ""; g = g.Next {
			if ip := g.Address.IP(); ip.To4() != nil && !ip.IsUnspecified() {
				gw = ip.String()
			}
		}
	})
	return gw
}

// Routes are changed through the Windows API, not route.exe: that tool reports
// failures only as text in the system language. Variables, so tests can replace them.
var (
	iphlpapi    = windows.NewLazySystemDLL("iphlpapi.dll")
	createRoute = func(r *windows.MibIpForwardRow2) error { return callRoute("CreateIpForwardEntry2", r) }
	deleteRoute = func(r *windows.MibIpForwardRow2) error { return callRoute("DeleteIpForwardEntry2", r) }
	listRoutes  = systemRoutes
)

func callRoute(proc string, r *windows.MibIpForwardRow2) error {
	if code, _, _ := iphlpapi.NewProc(proc).Call(uintptr(unsafe.Pointer(r))); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func systemRoutes() ([]windows.MibIpForwardRow2, error) {
	var t *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &t); err != nil {
		return nil, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(t))
	return append([]windows.MibIpForwardRow2(nil), t.Rows()...), nil
}

func inet4(a [4]byte) (s windows.RawSockaddrInet) {
	p := (*windows.RawSockaddrInet4)(unsafe.Pointer(&s))
	p.Family, p.Addr = windows.AF_INET, a
	return s
}

func addr4(s *windows.RawSockaddrInet) [4]byte {
	return (*windows.RawSockaddrInet4)(unsafe.Pointer(s)).Addr
}

// routeRow describes one route. An empty gateway means a link without one (some modems).
func routeRow(dst [4]byte, bits uint8, gw string, index int) (*windows.MibIpForwardRow2, error) {
	var hop [4]byte
	if gw != "" {
		ip := net.ParseIP(gw).To4()
		if ip == nil {
			return nil, fmt.Errorf("bad gateway / неверный шлюз: %q", gw)
		}
		hop = [4]byte(ip)
	}
	r := new(windows.MibIpForwardRow2)
	iphlpapi.NewProc("InitializeIpForwardEntry").Call(uintptr(unsafe.Pointer(r)))
	r.InterfaceIndex = uint32(index)
	r.DestinationPrefix = windows.IpAddressPrefix{Prefix: inet4(dst), PrefixLength: bits}
	r.NextHop = inet4(hop)
	r.Metric = 0
	r.Protocol = windows.MIB_IPPROTO_NETMGMT
	return r, nil
}

func addRoutes(_ string, s Snap) error {
	for _, dst := range halves {
		r, err := routeRow(dst, 1, s.GW, s.Index)
		if err == nil {
			err = createRoute(r)
		}
		if err != nil && !errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			delRoutes("", s)
			return fmt.Errorf("route %s/1 -> %s: %w", net.IP(dst[:]), s.GW, err)
		}
	}
	return nil
}

// ourRoutes finds the routes that addRoutes makes.
func ourRoutes(s Snap) (ours []windows.MibIpForwardRow2, err error) {
	if s.Index == 0 {
		return nil, nil
	}
	rows, err := listRoutes()
	for _, r := range rows {
		dst := addr4(&r.DestinationPrefix.Prefix)
		if r.InterfaceIndex == uint32(s.Index) && r.DestinationPrefix.PrefixLength == 1 && (dst == halves[0] || dst == halves[1]) {
			ours = append(ours, r)
		}
	}
	return ours, err
}

// hasRoutes checks that our routes are still there: Windows drops them when the
// cable is pulled out even for a moment.
func hasRoutes(_ string, s Snap) bool {
	rows, err := ourRoutes(s)
	return err != nil || len(rows) >= len(halves)
}

// delRoutes removes our two routes. Nothing to remove is not an error.
func delRoutes(_ string, s Snap) error {
	rows, err := ourRoutes(s)
	for i := range rows {
		r := &rows[i]
		if e := deleteRoute(r); e != nil && !errors.Is(e, windows.ERROR_NOT_FOUND) && err == nil {
			dst := addr4(&r.DestinationPrefix.Prefix)
			err = fmt.Errorf("delete route %s/1: %w", net.IP(dst[:]), e)
		}
	}
	return err
}

func loosen(string)  {}
func restoreFilter() {}

func shell(cmd string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "cmd")
	// cmd has its own quoting rules: pass the line as is, so names in quotes work.
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd /D /S /C "` + cmd + `"`}
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(consoleText(out)))
	}
	return nil
}

// consoleText decodes command output, which is in the OEM code page (cp866 in Russia).
func consoleText(b []byte) string {
	if len(b) == 0 || utf8.Valid(b) {
		return string(b)
	}
	const cpOEM = 1
	w := make([]uint16, len(b))
	n, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), &w[0], int32(len(w)))
	if err != nil {
		return strings.ToValidUTF8(string(b), "?")
	}
	return windows.UTF16ToString(w[:n])
}
