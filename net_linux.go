//go:build !phone

package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var halves = []string{"0.0.0.0/1", "128.0.0.0/1"}

func checkPrivileges() error {
	if os.Geteuid() != 0 {
		return errors.New("нужен root / run as root (sudo)")
	}
	if _, err := exec.LookPath("ip"); err != nil {
		return errors.New("команда 'ip' не найдена / 'ip' command not found")
	}
	return nil
}

func singleInstance() (func(), error) {
	// An abstract socket is released by the kernel even after kill -9.
	l, err := net.Listen("unix", "@switcher.lock")
	if err != nil {
		return nil, err
	}
	return func() { l.Close() }, nil
}

func bindDialer(d *net.Dialer, _, iface, _ string) {
	d.Control = func(_, _ string, c syscall.RawConn) error {
		var e error
		if err := c.Control(func(fd uintptr) { e = syscall.BindToDevice(int(fd), iface) }); err != nil {
			return err
		}
		return e
	}
}

type kernelRoute struct {
	iface   string
	dst, gw net.IP
	bits    int
	metric  int
}

func kernelRoutes() (list []kernelRoute) {
	b, _ := os.ReadFile("/proc/net/route")
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		var ips [3]net.IP
		for i, s := range []string{f[1], f[2], f[7]} {
			if raw, err := hex.DecodeString(s); err == nil && len(raw) == 4 {
				// The kernel prints addresses in host byte order (MIPS routers are big-endian).
				ips[i] = make(net.IP, 4)
				binary.NativeEndian.PutUint32(ips[i], binary.BigEndian.Uint32(raw))
			}
		}
		if ips[0] == nil || ips[1] == nil || ips[2] == nil {
			continue // the header
		}
		bits, _ := net.IPMask(ips[2]).Size()
		metric, _ := strconv.Atoi(f[6])
		list = append(list, kernelRoute{f[0], ips[0], ips[1], bits, metric})
	}
	return list
}

func gateway(iface string, _ int) string {
	for _, r := range kernelRoutes() {
		if r.iface == iface && r.bits == 0 && !r.gw.IsUnspecified() {
			return r.gw.String()
		}
	}
	return ""
}

// cards lists the network adapters. Bridges, containers and VPNs have no device behind them.
func cards() (list []card) {
	gateways := map[string]bool{}
	for _, r := range kernelRoutes() {
		if r.bits == 0 && !r.gw.IsUnspecified() {
			gateways[r.iface] = true
		}
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		dir := "/sys/class/net/" + i.Name
		bus, err := os.Readlink(dir + "/device/subsystem")
		c := card{name: i.Name, physical: err == nil, ready: gateways[i.Name] && snapshot(i.Name).Up}
		_, noRadio := os.Stat(dir + "/phy80211")
		switch {
		case !c.physical:
		case noRadio == nil:
			c.kind = kindWifi
		case strings.HasSuffix(bus, "/usb"):
			c.kind = kindUSB
		case len(i.HardwareAddr) == 6:
			c.kind = kindEthernet
		}
		list = append(list, c)
	}
	return list
}

// routeChanges calls report when the kernel says that an interface, an address or a
// route has changed.
func routeChanges(report func()) {
	const link, address, route = 1, 0x10, 0x40
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return // changes will be noticed at the next check
	}
	defer syscall.Close(fd)
	if syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: link | address | route}) != nil {
		return
	}
	buf := make([]byte, 8192)
	for {
		_, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil && err != syscall.EINTR && err != syscall.ENOBUFS {
			return
		}
		report()
	}
}

// defaultInterface is the one that the system itself prefers for the internet.
func defaultInterface() string {
	name, best := "", math.MaxInt
	for _, r := range kernelRoutes() {
		if r.bits == 0 && r.metric < best {
			name, best = r.iface, r.metric
		}
	}
	return name
}

// hasRoutes checks that our routes are still there: the kernel drops them when the
// interface goes down even for a moment.
func hasRoutes(iface string, _ Snap) bool {
	n := 0
	for _, r := range kernelRoutes() {
		if r.iface == iface && r.bits == 1 {
			n++
		}
	}
	return n >= len(halves)
}

func traffic(iface string, _ int) (rx, tx uint64, ok bool) {
	read := func(name string) uint64 {
		b, err := os.ReadFile("/sys/class/net/" + iface + "/statistics/" + name)
		n, bad := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		ok = err == nil && bad == nil
		return n
	}
	return read("rx_bytes"), read("tx_bytes"), ok
}

func ping(to net.IP, iface string, s Snap, timeout time.Duration) error {
	d := net.Dialer{Timeout: timeout}
	bindDialer(&d, "ip", iface, s.IP)
	c, err := d.Dial("ip4:icmp", to.String())
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	id := rand.Uint32() // identifier and number together
	msg := binary.BigEndian.AppendUint32([]byte{8, 0, 0, 0}, id)
	sum := 8<<8 + id>>16 + id&0xffff
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(msg[2:], ^uint16(sum))
	if _, err := c.Write(msg); err != nil {
		return err
	}
	buf := make([]byte, 1500)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return err
		}
		b := buf[:n]
		if n >= 20 && b[0]>>4 == 4 { // with the IP header
			b = b[min(n, int(b[0]&15)*4):]
		}
		if len(b) >= 8 && b[0] == 0 && binary.BigEndian.Uint32(b[4:]) == id {
			return nil
		}
	}
}

func run(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)+" "+err.Error()))
	}
	return nil
}

// addRoutes sends all IPv4 traffic to the backup with two /1 routes. They are more
// specific than "default", so the original routes stay untouched.
func addRoutes(iface string, s Snap) error {
	for _, dst := range halves {
		args := []string{"ip", "route", "add", dst}
		if s.GW != "" {
			args = append(args, "via", s.GW)
		}
		if err := run(append(args, "dev", iface)...); err != nil {
			delRoutes(iface, s)
			return err
		}
	}
	return nil
}

// delRoutes removes our two routes. Nothing to remove is not an error: the kernel drops
// them itself when a cable or a modem is pulled out.
func delRoutes(iface string, _ Snap) error {
	ours := func(r kernelRoute) bool { return r.iface == iface && r.bits == 1 }
	var first error
	for _, r := range kernelRoutes() {
		if ours(r) {
			if err := run("ip", "route", "del", r.dst.String()+"/1", "dev", iface); err != nil && first == nil {
				first = err
			}
		}
	}
	if first != nil && !slices.ContainsFunc(kernelRoutes(), ours) {
		return nil // gone while we were removing them
	}
	return first
}

var savedFilter = map[string]string{}

// loosen relaxes strict reverse path filtering on one interface. Without this the
// kernel drops replies to probes on the interface that does not carry the traffic.
func loosen(iface string) {
	p := "/proc/sys/net/ipv4/conf/" + iface + "/rp_filter"
	old, err := os.ReadFile(p)
	if err != nil || strings.TrimSpace(string(old)) == "2" {
		return
	}
	all, _ := os.ReadFile("/proc/sys/net/ipv4/conf/all/rp_filter")
	if strings.TrimSpace(string(old)) != "1" && strings.TrimSpace(string(all)) != "1" {
		return
	}
	if os.WriteFile(p, []byte("2\n"), 0o644) == nil {
		if _, ok := savedFilter[p]; !ok {
			savedFilter[p] = string(old)
		}
	}
}

func restoreFilter() {
	for p, v := range savedFilter {
		os.WriteFile(p, []byte(v), 0o644)
		delete(savedFilter, p)
	}
}

func shell(cmd string) error {
	return run("/bin/sh", "-c", cmd)
}
