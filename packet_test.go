package main

import (
	"crypto/tls"
	"encoding/binary"
	"math/rand"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func be16(v int) []byte { return []byte{byte(v >> 8), byte(v)} }

func join(parts ...[]byte) (out []byte) {
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func ethFrame(typ int, p []byte) []byte {
	return join([]byte{2, 0, 0, 0, 0, 1, 2, 0, 0, 0, 0, 2}, be16(typ), p)
}

func ip4Packet(proto byte, p []byte) []byte {
	return join([]byte{0x45, 0}, be16(20+len(p)), []byte{0, 1, 0x40, 0, 64, proto, 0, 0, 10, 0, 0, 2, 1, 1, 1, 1}, p)
}

func tcpSegment(sp, dp int, flags byte, p []byte) []byte {
	return join(be16(sp), be16(dp), []byte{0, 0, 0, 100, 0, 0, 0, 200, 0x50, flags, 4, 0, 0, 0, 0, 0}, p)
}

func udpDatagram(sp, dp int, p []byte) []byte {
	return join(be16(sp), be16(dp), be16(8+len(p)), []byte{0, 0}, p)
}

// clientHello is a real one, made by the Go TLS library.
func clientHello(t *testing.T) []byte {
	a, b := net.Pipe()
	defer b.Close()
	go func() {
		tls.Client(a, &tls.Config{ServerName: "example.com"}).Handshake()
		a.Close()
	}()
	buf := make([]byte, 8192)
	b.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := b.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	return buf[:n]
}

type sample struct {
	name, proto, info, layers string
	link                      int
	data                      []byte
}

func samples(t *testing.T) []sample {
	question := join([]byte("\x07example\x03com\x00"), be16(1), be16(1))
	query := join([]byte{0x12, 0x34, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}, question)
	answer := join([]byte{0x12, 0x34, 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0}, question,
		[]byte{0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 93, 184, 216, 34})
	dhcp := make([]byte, 240)
	dhcp[0], dhcp[7] = 2, 0x99
	copy(dhcp[16:], []byte{192, 168, 1, 50})
	dhcp = append(dhcp, 53, 1, 5, 3, 4, 192, 168, 1, 1, 255)
	arp := join([]byte{0, 1, 8, 0, 6, 4, 0, 1, 2, 0, 0, 0, 0, 2, 10, 0, 0, 2, 0, 0, 0, 0, 0, 0, 10, 0, 0, 1})
	ip6 := make([]byte, 40)
	ip6[0], ip6[5], ip6[6], ip6[7], ip6[23], ip6[39] = 0x60, 28, 6, 64, 1, 2
	return []sample{
		{"syn", "TCP", "50000 → 443 [SYN] Seq=100 Win=1024 Len=0", "eth ip tcp", linkEther, ethFrame(0x800, ip4Packet(6, tcpSegment(50000, 443, 2, nil)))},
		{"padding", "TCP", "50000 → 443 [ACK] Seq=100 Ack=200 Win=1024 Len=0", "eth ip tcp", linkEther, append(ethFrame(0x800, ip4Packet(6, tcpSegment(50000, 443, 16, nil))), 0, 0, 0, 0, 0, 0)},
		{"hello", "TLS", "Client Hello (SNI=example.com)", "ip tcp tls", linkRaw, ip4Packet(6, tcpSegment(50000, 443, 24, clientHello(t)))},
		{"http", "HTTP", "GET /index.html HTTP/1.1", "ip tcp http", linkRaw, ip4Packet(6, tcpSegment(50000, 80, 24, []byte("GET /index.html HTTP/1.1\r\nHost: example.com\r\n\r\n")))},
		{"query", "DNS", "Standard query 0x1234 A example.com", "eth ip udp dns", linkEther, ethFrame(0x800, ip4Packet(17, udpDatagram(50000, 53, query)))},
		{"answer", "DNS", "Standard query response 0x1234 A example.com A 93.184.216.34", "ip udp dns", linkRaw, ip4Packet(17, udpDatagram(53, 50000, answer))},
		{"dhcp", "DHCP", "DHCP ACK - Transaction ID 0x99, IP 192.168.1.50", "ip udp dhcp", linkRaw, ip4Packet(17, udpDatagram(67, 68, dhcp))},
		{"ping", "ICMP", "Echo (ping) request id=0x0007, seq=1", "ip icmp", linkRaw, ip4Packet(1, []byte{8, 0, 0, 0, 0, 7, 0, 1})},
		{"arp", "ARP", "Who has 10.0.0.1? Tell 10.0.0.2", "eth arp", linkEther, ethFrame(0x806, arp)},
		{"ipv6", "TCP", "1 → 2 [RST] Seq=100 Win=1024 Len=8", "ipv6 tcp", linkRaw, join(ip6, tcpSegment(1, 2, 4, make([]byte, 8)))},
		{"quic", "QUIC", "Initial", "ip udp quic", linkRaw, ip4Packet(17, udpDatagram(50000, 443, []byte{0xc0, 0, 0, 0, 1}))},
		{"cut", "TCP", "[Malformed packet]", "ip malformed", linkRaw, ip4Packet(6, []byte{1, 2, 3})},
	}
}

func TestDissect(t *testing.T) {
	for _, s := range samples(t) {
		sum, nodes := dissect(s.link, s.data, true)
		if sum.Proto != s.proto || sum.Info != s.info || strings.TrimSpace(sum.Layers) != s.layers {
			t.Errorf("%s: got %q %q %q", s.name, sum.Proto, sum.Info, sum.Layers)
		}
		if short, none := dissect(s.link, s.data, false); short != sum || none != nil {
			t.Errorf("%s: the summary depends on the tree", s.name)
		}
		for _, n := range nodes {
			if name, ok := strings.CutPrefix(n.Text, "Server Name: "); ok && string(s.data[n.Off:n.Off+n.Len]) != name {
				t.Errorf("%s: the field points at wrong bytes", s.name)
			}
		}
	}
}

// Damaged packets must never crash the program or point outside of the data.
func TestDamagedPackets(t *testing.T) {
	check := func(link int, b []byte) {
		sum, nodes := dissect(link, b, true)
		for _, n := range nodes {
			if n.Len < 0 || n.Len > 0 && (n.Off < 0 || n.Off+n.Len > len(b)) {
				t.Fatalf("node %+v is outside of %d bytes", n, len(b))
			}
		}
		if strings.ContainsFunc(sum.Info, func(r rune) bool { return r < 32 || r == 127 }) {
			t.Fatalf("control characters in %q", sum.Info)
		}
	}
	rnd := rand.New(rand.NewSource(1))
	for _, s := range samples(t) {
		for n := range len(s.data) + 1 {
			check(s.link, s.data[:n])
		}
		for range 20000 {
			b := append([]byte(nil), s.data[:rnd.Intn(len(s.data)+1)]...)
			for range 1 + rnd.Intn(6) {
				if len(b) > 0 {
					b[rnd.Intn(min(len(b), 120))] = byte(rnd.Intn(256))
				}
			}
			check(s.link, b)
		}
	}
}

func testMonitor(t *testing.T) (*Monitor, map[string]*Row) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "eth0"}, {Interface: "Беспроводная сеть"}, {Interface: "usb0", Off: true}}
	m := NewMonitor(c)
	m.Dir = t.TempDir()
	m.log("SWITCH", "Беспроводная сеть", Snap{IP: "10.0.0.2", Mask: "/24", GW: "10.0.0.1", MAC: "02:00:00:00:00:02"}, "tobackup", "Беспроводная сеть", "@r.lost")
	rows := map[string]*Row{"event": m.Rows[0]}
	for _, s := range samples(t) {
		r := &Row{Time: time.Now(), Iface: "eth0", Link: s.link, Data: s.data, Size: len(s.data)}
		r.Sum, _ = dissect(s.link, s.data, false)
		m.addRow(r)
		rows[s.name] = r
	}
	return m, rows
}

func TestFilter(t *testing.T) {
	_, rows := testMonitor(t)
	for _, c := range []struct{ filter, yes, no string }{
		{"tcp", "syn hello http ipv6", "query arp event ping"},
		{"!tcp", "query arp event", "syn hello"},
		{"dns || arp", "query answer arp", "syn dhcp"},
		{"dns or arp", "query answer arp", "syn dhcp"},
		{"tcp && !tls && ip.addr == 1.1.1.1", "syn http", "hello ipv6 query"},
		{"tcp.port == 443", "syn hello", "http quic event"},
		{"port == 443", "syn quic", "http"},
		{"ip.src == 10.0.0.0/8", "syn", "ipv6 event"},
		{"ip.dst == 10.0.0.2", "", "syn query"},
		{"ip.addr != 1.1.1.1", "arp ipv6 event", "syn"},
		{"EXAMPLE.com", "hello query answer", "syn"},
		{"switcher", "event", "syn arp"},
	} {
		f, err := parseFilter(c.filter)
		if err != nil {
			t.Errorf("%s: %v", c.filter, err)
			continue
		}
		for _, n := range strings.Fields(c.yes) {
			if !f(rows[n]) {
				t.Errorf("%s must show %s", c.filter, n)
			}
		}
		for _, n := range strings.Fields(c.no) {
			if f(rows[n]) {
				t.Errorf("%s must hide %s", c.filter, n)
			}
		}
	}
	for _, s := range []string{"tcp &&", "ip.addr == ", "ip.addr == x", "tcp.port == a", "foo.bar == 1", "a = b", "!", "|| tcp"} {
		if _, err := parseFilter(s); err == nil {
			t.Errorf("%q must be rejected", s)
		}
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestScreenFitsWindow(t *testing.T) {
	m, _ := testMonitor(t)
	m.Links[0].Net.Interface = "bad\x1b[2Jname\n"
	bad := LinkState{Known: true, Healthy: true, Poor: true, RTT: time.Hour, Jitter: time.Hour, Loss: 100, Rx: 1 << 60, Tx: 1 << 60, Snap: Snap{IP: "192.168.100.100", GW: "192.168.100.101", Mask: "/24"}}
	all := append(m.Links, bad, bad, bad, bad, bad)
	for i, size := range [][2]int{{80, 24}, {100, 30}, {131, 43}, {220, 70}} {
		m.Links, m.Ports = all[:len(all)-i], all[len(all)-i:]
		if m.remote = nil; i%2 > 0 {
			m.remote = func(command) {}
		}
		for _, lang := range []string{"ru", "en"} {
			m.Cfg.Language = lang
			v := newView()
			for _, k := range []string{"", "\x1b[A", "\r", "\x1b[C", "\x1b[B", "\t", "\x1b[B", "\x1b", "f", "x", "=", "\x1b", "e", " "} {
				if k != "" {
					v.key(m, k)
				}
				s := strings.TrimPrefix(v.render(m, size[0], size[1]), "\x1b[H")
				lines := strings.Split(sgr.ReplaceAllString(s, ""), "\r\n")
				if len(lines) != size[1] {
					t.Fatalf("%v: %d lines", size, len(lines))
				}
				for i, l := range lines {
					if utf8.RuneCountInString(l) != size[0] || strings.ContainsAny(l, "\x1b\r\n") {
						t.Fatalf("%v line %d: %d wide: %q", size, i, utf8.RuneCountInString(l), l)
					}
				}
			}
		}
	}
}

func TestNpcapHint(t *testing.T) {
	m, _ := testMonitor(t)
	old := npcapMissing
	defer func() { npcapMissing = old }()
	for _, missing := range []bool{true, false} {
		npcapMissing = func() bool { return missing }
		if strings.Contains(newView().render(m, 80, 24), "npcap.com") != missing {
			t.Errorf("missing %v: wrong hint", missing)
		}
	}
}

func TestKeys(t *testing.T) {
	m, rows := testMonitor(t)
	v := newView()
	press := func(s string) string {
		v.render(m, 100, 40)
		for _, k := range splitKeys(s) {
			v.key(m, k)
			v.render(m, 100, 40)
		}
		return sgr.ReplaceAllString(v.render(m, 100, 40), "")
	}
	press("ftcp.port == 443\r")
	if len(v.rows) != 3 || v.typing {
		t.Fatalf("filter: %d rows", len(v.rows))
	}
	press("\x1b[H")
	if v.rows[v.idx] != rows["syn"] || v.follow {
		t.Fatal("Home must select the first packet")
	}
	// Details: open TCP, choose the destination port, and its two bytes are marked.
	if s := press("\r\x1b[B\x1b[B\x1b[B\x1b[C\x1b[B\x1b[B"); !strings.Contains(s, "[-] Transmission Control Protocol") || !strings.Contains(s, "Destination Port: 443") {
		t.Fatalf("details are not open:\n%s", s)
	}
	if n := v.nodes[v.node]; n.Len != 2 || binary.BigEndian.Uint16(rows["syn"].Data[n.Off:]) != 443 {
		t.Fatalf("wrong bytes for the port: %+v", n)
	}
	if !strings.Contains(v.render(m, 100, 40), selOn+"01 bb") {
		t.Fatal("the bytes are not highlighted")
	}
	// New packets must not move the selection.
	for range 3 * maxRows {
		m.addRow(&Row{Event: nil, Sum: Summary{Layers: " tcp "}})
	}
	if v.render(m, 100, 40); v.rows[v.idx] != rows["syn"] {
		t.Fatal("the selected packet is lost")
	}
	if m.Rows[0] != rows["event"] || m.Rows[1] != rows["syn"] || len(m.Rows) > maxRows {
		t.Fatalf("trimming must keep events; rows %d", len(m.Rows))
	}
	press("\x1b\x1b") // back to the list, then drop the filter
	if v.filter != "" || len(v.rows) != len(m.Rows) {
		t.Fatal("Esc must clear the filter")
	}
	if press("\x1b[F"); !v.follow || v.idx != len(v.rows)-1 {
		t.Fatal("End must follow new packets")
	}
	if v.key(m, "й") != true {
		t.Fatal("quit in the Russian layout")
	}
}
