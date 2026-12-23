package main

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// What a captured packet starts with.
const (
	linkEther = 1
	linkRaw   = 101 // an IP header
)

// Summary is what the packet list and the filter need.
type Summary struct {
	Src, Dst, Proto, Info string
	Layers                string // " eth ip tcp tls "
	SrcPort, DstPort      int
	Flags                 byte // TCP flags
}

// Node is one line of the details tree. Off and Len say which bytes it describes.
type Node struct {
	Off, Len int
	Layer    string // set for top-level lines only
	Text     string
}

// dissector parses packets. Everything in them comes from the network and may be
// malformed, so every length is checked before use.
type dissector struct {
	b     []byte
	full  bool // build the details tree too
	sum   Summary
	nodes []Node
}

func dissect(link int, b []byte, full bool) (Summary, []Node) {
	d := &dissector{b: b, full: full}
	d.sum.Layers = " "
	switch {
	case link == linkEther:
		d.ether()
	case len(b) > 0 && b[0]>>4 == 6:
		d.ipv6(0)
	default:
		d.ipv4(0)
	}
	return d.sum, d.nodes
}

func (d *dissector) u16(off int) int { return int(d.b[off])<<8 | int(d.b[off+1]) }
func (d *dissector) u32(off int) uint32 {
	return uint32(d.u16(off))<<16 | uint32(d.u16(off+2))
}

func (d *dissector) layer(name, proto string, off, n int, format string, args ...any) {
	d.sum.Layers += name + " "
	d.sum.Proto = proto
	d.add(off, n, name, format, args)
}

func (d *dissector) field(off, n int, format string, args ...any) {
	d.add(off, n, "", format, args)
}

func (d *dissector) add(off, n int, layer, format string, args []any) {
	if d.full {
		n = max(0, min(n, len(d.b)-off))
		d.nodes = append(d.nodes, Node{off, n, layer, fmt.Sprintf(format, args...)})
	}
}

func (d *dissector) short(off int, proto string) {
	off = min(off, len(d.b))
	d.layer("malformed", proto, off, len(d.b)-off, "[Truncated or malformed packet: %s]", proto)
	d.sum.Info = "[Malformed packet]"
}

// safe keeps printable ASCII only, so a packet cannot draw on the screen.
func safe(b []byte) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return '?'
		}
		return r
	}, string(b))
}

func mac(b []byte) string { return net.HardwareAddr(b[:6]).String() }
func ip4(b []byte) string { return net.IP(b[:4]).String() }
func ip6(b []byte) string { return netip.AddrFrom16([16]byte(b[:16])).String() }

func (d *dissector) ether() {
	if len(d.b) < 14 {
		d.short(0, "ETH")
		return
	}
	dst, src := mac(d.b), mac(d.b[6:])
	d.sum.Src, d.sum.Dst = src, dst
	d.layer("eth", "ETH", 0, 14, "Ethernet II, Src: %s, Dst: %s", src, dst)
	d.field(0, 6, "Destination: %s", dst)
	d.field(6, 6, "Source: %s", src)
	d.field(12, 2, "Type: 0x%04x", d.u16(12))
	typ, off := d.u16(12), 14
	for typ == 0x8100 && len(d.b) >= off+4 {
		d.layer("vlan", "VLAN", off, 4, "802.1Q Virtual LAN, ID: %d", d.u16(off)&0xfff)
		typ = d.u16(off + 2)
		off += 4
	}
	switch typ {
	case 0x0800:
		d.ipv4(off)
	case 0x86dd:
		d.ipv6(off)
	case 0x0806:
		d.arp(off)
	default:
		d.sum.Info = fmt.Sprintf("Ethertype 0x%04x", typ)
	}
}

func (d *dissector) arp(off int) {
	if len(d.b) < off+28 {
		d.short(off, "ARP")
		return
	}
	b := d.b[off:]
	op, sMAC, sIP, tMAC, tIP := d.u16(off+6), mac(b[8:]), ip4(b[14:]), mac(b[18:]), ip4(b[24:])
	name := "request"
	d.sum.Info = fmt.Sprintf("Who has %s? Tell %s", tIP, sIP)
	if op == 2 {
		name = "reply"
		d.sum.Info = fmt.Sprintf("%s is at %s", sIP, sMAC)
	}
	d.layer("arp", "ARP", off, 28, "Address Resolution Protocol (%s)", name)
	d.field(off+6, 2, "Opcode: %s (%d)", name, op)
	d.field(off+8, 6, "Sender MAC address: %s", sMAC)
	d.field(off+14, 4, "Sender IP address: %s", sIP)
	d.field(off+18, 6, "Target MAC address: %s", tMAC)
	d.field(off+24, 4, "Target IP address: %s", tIP)
}

func (d *dissector) ipv4(off int) {
	if len(d.b) < off+20 || d.b[off]>>4 != 4 {
		d.short(off, "IPv4")
		return
	}
	b := d.b[off:]
	h, total := int(b[0]&15)*4, d.u16(off+2)
	if h < 20 || len(b) < h {
		d.short(off, "IPv4")
		return
	}
	end, size := len(d.b), len(b)-h
	// The length is zero when the network card splits a big block itself.
	if total >= h {
		end, size = min(end, off+total), total-h
	}
	src, dst := ip4(b[12:]), ip4(b[16:])
	d.sum.Src, d.sum.Dst = src, dst
	frag := d.u16(off + 6)
	d.layer("ip", "IPv4", off, h, "Internet Protocol Version 4, Src: %s, Dst: %s", src, dst)
	d.field(off, 1, "Version: 4, Header Length: %d bytes", h)
	d.field(off+1, 1, "Differentiated Services Field: 0x%02x", b[1])
	d.field(off+2, 2, "Total Length: %d", total)
	d.field(off+4, 2, "Identification: 0x%04x", d.u16(off+4))
	d.field(off+6, 2, "Flags: DF=%d MF=%d, Fragment Offset: %d", frag>>14&1, frag>>13&1, frag&0x1fff*8)
	d.field(off+8, 1, "Time to Live: %d", b[8])
	d.field(off+9, 1, "Protocol: %d", b[9])
	d.field(off+10, 2, "Header Checksum: 0x%04x", d.u16(off+10))
	d.field(off+12, 4, "Source Address: %s", src)
	d.field(off+16, 4, "Destination Address: %s", dst)
	if frag&0x1fff != 0 {
		d.sum.Info = fmt.Sprintf("Fragmented IP protocol (proto=%d, off=%d)", b[9], frag&0x1fff*8)
		return
	}
	d.transport(b[9], off+h, end, size)
}

func (d *dissector) ipv6(off int) {
	if len(d.b) < off+40 {
		d.short(off, "IPv6")
		return
	}
	b := d.b[off:]
	src, dst, size, next := ip6(b[8:]), ip6(b[24:]), d.u16(off+4), b[6]
	d.sum.Src, d.sum.Dst = src, dst
	d.layer("ipv6", "IPv6", off, 40, "Internet Protocol Version 6, Src: %s, Dst: %s", src, dst)
	d.field(off+4, 2, "Payload Length: %d", size)
	d.field(off+6, 1, "Next Header: %d", next)
	d.field(off+7, 1, "Hop Limit: %d", b[7])
	d.field(off+8, 16, "Source Address: %s", src)
	d.field(off+24, 16, "Destination Address: %s", dst)
	end := len(d.b)
	if size > 0 {
		end = min(end, off+40+size)
	} else {
		size = end - off - 40
	}
	off += 40
	for next == 0 || next == 43 || next == 60 { // extension headers
		if off+8 > end {
			d.short(off, "IPv6")
			return
		}
		n := (int(d.b[off+1]) + 1) * 8
		next = d.b[off]
		off += n
		size -= n
	}
	d.transport(next, off, end, size)
}

func (d *dissector) transport(proto byte, off, end, size int) {
	need := map[byte]int{1: 8, 6: 20, 17: 8, 58: 4}[proto]
	name := map[byte]string{1: "ICMP", 2: "IGMP", 6: "TCP", 17: "UDP", 58: "ICMPv6"}[proto]
	if end-off < need {
		d.short(off, name)
		return
	}
	switch proto {
	case 1:
		d.icmp(off, end)
	case 2:
		d.layer("igmp", "IGMP", off, end-off, "Internet Group Management Protocol")
		d.sum.Info = "Membership"
	case 6:
		d.tcp(off, end, size)
	case 17:
		d.udp(off, end)
	case 58:
		d.icmp6(off, end)
	default:
		d.sum.Info = fmt.Sprintf("IP protocol %d", proto)
	}
}

func (d *dissector) icmp(off, end int) {
	typ, code := d.b[off], d.b[off+1]
	name := map[byte]string{0: "Echo (ping) reply", 3: "Destination unreachable", 5: "Redirect", 8: "Echo (ping) request", 11: "Time-to-live exceeded"}[typ]
	if name == "" {
		name = fmt.Sprintf("Type %d", typ)
	}
	d.layer("icmp", "ICMP", off, end-off, "Internet Control Message Protocol")
	d.field(off, 1, "Type: %d (%s)", typ, name)
	d.field(off+1, 1, "Code: %d", code)
	d.field(off+2, 2, "Checksum: 0x%04x", d.u16(off+2))
	d.sum.Info = name
	if typ == 0 || typ == 8 {
		d.field(off+4, 2, "Identifier: 0x%04x", d.u16(off+4))
		d.field(off+6, 2, "Sequence Number: %d", d.u16(off+6))
		d.sum.Info += fmt.Sprintf(" id=0x%04x, seq=%d", d.u16(off+4), d.u16(off+6))
	}
}

func (d *dissector) icmp6(off, end int) {
	typ := d.b[off]
	name := map[byte]string{1: "Destination Unreachable", 3: "Time Exceeded", 128: "Echo (ping) request", 129: "Echo (ping) reply",
		133: "Router Solicitation", 134: "Router Advertisement", 135: "Neighbor Solicitation", 136: "Neighbor Advertisement", 143: "Multicast Listener Report"}[typ]
	if name == "" {
		name = fmt.Sprintf("Type %d", typ)
	}
	d.layer("icmpv6", "ICMPv6", off, end-off, "Internet Control Message Protocol v6")
	d.field(off, 1, "Type: %d (%s)", typ, name)
	d.field(off+1, 1, "Code: %d", d.b[off+1])
	d.sum.Info = name
}

const (
	tcpFIN = 1
	tcpSYN = 2
	tcpRST = 4
	tcpACK = 16
)

func (d *dissector) tcp(off, end, size int) {
	b := d.b[off:end]
	h := int(b[12]>>4) * 4
	if h < 20 || h > len(b) {
		d.short(off, "TCP")
		return
	}
	sp, dp, seq, ack, win := d.u16(off), d.u16(off+2), d.u32(off+4), d.u32(off+8), d.u16(off+14)
	var on []string
	for i, n := range []string{"FIN", "SYN", "RST", "PSH", "ACK", "URG", "ECE", "CWR"} {
		if b[13]>>i&1 == 1 {
			on = append(on, n)
		}
	}
	flags, n := strings.Join(on, ", "), max(0, size-h)
	d.sum.SrcPort, d.sum.DstPort, d.sum.Flags = sp, dp, b[13]
	d.sum.Info = fmt.Sprintf("%d → %d [%s] Seq=%d", sp, dp, flags, seq)
	if b[13]&tcpACK != 0 {
		d.sum.Info += fmt.Sprintf(" Ack=%d", ack)
	}
	d.sum.Info += fmt.Sprintf(" Win=%d Len=%d", win, n)
	d.layer("tcp", "TCP", off, h, "Transmission Control Protocol, Src Port: %d, Dst Port: %d, Len: %d", sp, dp, n)
	d.field(off, 2, "Source Port: %d", sp)
	d.field(off+2, 2, "Destination Port: %d", dp)
	d.field(off+4, 4, "Sequence Number: %d", seq)
	d.field(off+8, 4, "Acknowledgment Number: %d", ack)
	d.field(off+12, 1, "Header Length: %d bytes", h)
	d.field(off+13, 1, "Flags: 0x%02x (%s)", b[13], flags)
	d.field(off+14, 2, "Window: %d", win)
	d.field(off+16, 2, "Checksum: 0x%04x", d.u16(off+16))
	d.field(off+18, 2, "Urgent Pointer: %d", d.u16(off+18))
	if h > 20 {
		d.field(off+20, h-20, "Options: (%d bytes)", h-20)
	}
	if off+h == end || d.tls(off+h, end) || d.http(off+h, end) {
		return
	}
	d.data(off+h, end)
}

func (d *dissector) data(off, end int) {
	if off < end && d.full {
		d.nodes = append(d.nodes, Node{off, end - off, "data", fmt.Sprintf("Data (%d bytes)", end-off)})
	}
}

func (d *dissector) tls(off, end int) bool {
	b := d.b[off:end]
	if len(b) < 5 || b[0] < 20 || b[0] > 23 || b[1] != 3 || b[2] > 4 {
		return false
	}
	info := []string{"Change Cipher Spec", "Alert", "Handshake", "Application Data"}[b[0]-20]
	d.layer("tls", "TLS", off, end-off, "Transport Layer Security: %s", info)
	d.field(off, 1, "Content Type: %s (%d)", info, b[0])
	d.field(off+1, 2, "Version: 0x%04x", d.u16(off+1))
	d.field(off+3, 2, "Length: %d", d.u16(off+3))
	if b[0] == 22 && len(b) > 5 {
		if s := map[byte]string{1: "Client Hello", 2: "Server Hello", 11: "Certificate"}[b[5]]; s != "" {
			info = s
			d.field(off+5, 1, "Handshake Type: %s (%d)", s, b[5])
		}
		if b[5] == 1 {
			if name, at := serverName(b); name != "" {
				d.field(off+at, len(name), "Server Name: %s", name)
				info += " (SNI=" + name + ")"
			}
		}
	}
	d.sum.Info = info
	return true
}

// serverName finds the site name in a TLS Client Hello.
func serverName(b []byte) (string, int) {
	be := func(p int) int { return int(b[p])<<8 | int(b[p+1]) }
	p := 5 + 4 + 2 + 32
	skip := func(size int) bool { // skips a block that starts with its own length
		if p+size > len(b) {
			return false
		}
		n := 0
		for _, c := range b[p : p+size] {
			n = n<<8 | int(c)
		}
		p += size + n
		return p <= len(b)
	}
	if !skip(1) || !skip(2) || !skip(1) {
		return "", 0
	}
	for p += 2; p+4 <= len(b); {
		typ, n := be(p), be(p+2)
		if typ == 0 && n > 5 && p+4+n <= len(b) {
			if l := be(p + 7); l <= n-5 {
				return safe(b[p+9 : p+9+l]), p + 9
			}
		}
		p += 4 + n
	}
	return "", 0
}

func (d *dissector) http(off, end int) bool {
	text := string(d.b[off:end])
	ok := false
	for _, s := range []string{"GET ", "POST ", "HEAD ", "PUT ", "DELETE ", "OPTIONS ", "PATCH ", "CONNECT ", "HTTP/1."} {
		ok = ok || strings.HasPrefix(text, s)
	}
	if !ok {
		return false
	}
	d.layer("http", "HTTP", off, end-off, "Hypertext Transfer Protocol")
	for i := range 30 {
		line, rest, found := strings.Cut(text, "\r\n")
		if line == "" {
			break
		}
		if i == 0 {
			d.sum.Info = safe([]byte(line[:min(len(line), 200)]))
		}
		d.field(off, len(line), "%s", safe([]byte(line)))
		if !found {
			break
		}
		off += len(line) + 2
		text = rest
	}
	return true
}

func (d *dissector) udp(off, end int) {
	sp, dp, n := d.u16(off), d.u16(off+2), d.u16(off+4)
	d.sum.SrcPort, d.sum.DstPort = sp, dp
	d.sum.Info = fmt.Sprintf("%d → %d Len=%d", sp, dp, max(0, n-8))
	d.layer("udp", "UDP", off, 8, "User Datagram Protocol, Src Port: %d, Dst Port: %d", sp, dp)
	d.field(off, 2, "Source Port: %d", sp)
	d.field(off+2, 2, "Destination Port: %d", dp)
	d.field(off+4, 2, "Length: %d", n)
	d.field(off+6, 2, "Checksum: 0x%04x", d.u16(off+6))
	off += 8
	port := func(p int) bool { return sp == p || dp == p }
	switch {
	case off == end:
	case port(53) && d.dns("dns", "DNS", off, end):
	case port(5353) && d.dns("mdns", "MDNS", off, end):
	case (port(67) || port(68)) && d.dhcp(off, end):
	case port(443) && d.b[off]&0x40 != 0:
		info := "Protected Payload"
		if d.b[off]&0x80 != 0 {
			info = []string{"Initial", "0-RTT", "Handshake", "Retry"}[d.b[off]>>4&3]
		}
		d.layer("quic", "QUIC", off, end-off, "QUIC IETF: %s", info)
		d.sum.Info = info
	case port(123):
		d.layer("ntp", "NTP", off, end-off, "Network Time Protocol")
	case port(1900):
		d.layer("ssdp", "SSDP", off, end-off, "Simple Service Discovery Protocol")
	default:
		d.data(off, end)
	}
}

var dnsTypes = map[int]string{1: "A", 2: "NS", 5: "CNAME", 6: "SOA", 12: "PTR", 15: "MX", 16: "TXT", 28: "AAAA", 33: "SRV", 64: "SVCB", 65: "HTTPS"}

func dnsType(n int) string {
	if s := dnsTypes[n]; s != "" {
		return s
	}
	return fmt.Sprintf("TYPE%d", n)
}

func (d *dissector) dns(layer, proto string, off, end int) bool {
	if end-off < 12 {
		return false
	}
	msg, id, flags, qn, an := off, d.u16(off), d.u16(off+2), d.u16(off+4), d.u16(off+6)
	kind := "Standard query"
	if flags&0x8000 != 0 {
		kind = "Standard query response"
	}
	d.layer(layer, proto, off, end-off, "Domain Name System (%s)", strings.TrimPrefix(kind, "Standard "))
	d.field(off, 2, "Transaction ID: 0x%04x", id)
	d.field(off+2, 2, "Flags: 0x%04x", flags)
	d.field(off+4, 2, "Questions: %d", qn)
	d.field(off+6, 2, "Answer RRs: %d", an)
	d.sum.Info = fmt.Sprintf("%s 0x%04x", kind, id)
	if flags&15 == 3 {
		d.sum.Info += " No such name"
	}
	off += 12
	for range min(qn, 8) {
		name, next, ok := d.dnsName(msg, off, end)
		if !ok || next+4 > end {
			return true
		}
		typ := dnsType(d.u16(next))
		d.field(off, next+4-off, "Query: %s, type %s", name, typ)
		d.sum.Info += " " + typ + " " + name
		off = next + 4
	}
	for range min(an, 16) {
		name, next, ok := d.dnsName(msg, off, end)
		if !ok || next+10 > end {
			return true
		}
		typ, n := d.u16(next), d.u16(next+8)
		data := next + 10
		if data+n > end {
			return true
		}
		value := fmt.Sprintf("%d bytes", n)
		switch {
		case typ == 1 && n == 4:
			value = ip4(d.b[data:])
		case typ == 28 && n == 16:
			value = ip6(d.b[data:])
		case typ == 5 || typ == 12 || typ == 2:
			value, _, _ = d.dnsName(msg, data, end)
		}
		d.field(off, data+n-off, "Answer: %s, type %s, %s", name, dnsType(typ), value)
		if len(d.sum.Info) < 300 {
			d.sum.Info += " " + dnsType(typ) + " " + value
		}
		off = data + n
	}
	return true
}

// dnsName reads a name, which may continue elsewhere in the message, and returns the
// position after it.
func (d *dissector) dnsName(msg, off, end int) (string, int, bool) {
	var name []string
	next, jumps, total := -1, 0, 0
	for off < end {
		n := int(d.b[off])
		switch {
		case n == 0:
			if next < 0 {
				next = off + 1
			}
			if name == nil {
				return "<Root>", next, true
			}
			return strings.Join(name, "."), next, true
		case n >= 0xc0:
			if jumps++; off+2 > end || jumps > 10 {
				return "?", end, false
			}
			if next < 0 {
				next = off + 2
			}
			off = msg + d.u16(off)&0x3fff
		default:
			if total += n + 1; n > 63 || off+1+n > end || total > 255 {
				return "?", end, false
			}
			name = append(name, safe(d.b[off+1:off+1+n]))
			off += 1 + n
		}
	}
	return "?", end, false
}

func (d *dissector) dhcp(off, end int) bool {
	if end-off < 240 {
		return false
	}
	b := d.b[off:end]
	d.layer("dhcp", "DHCP", off, end-off, "Dynamic Host Configuration Protocol")
	d.field(off+4, 4, "Transaction ID: 0x%08x", d.u32(off+4))
	d.field(off+12, 4, "Client IP address: %s", ip4(b[12:]))
	d.field(off+16, 4, "Your (client) IP address: %s", ip4(b[16:]))
	d.field(off+28, 6, "Client MAC address: %s", mac(b[28:]))
	info := "BOOTP"
	for p := 240; p+2 <= len(b) && b[p] != 255; {
		if b[p] == 0 {
			p++
			continue
		}
		code, n := b[p], int(b[p+1])
		if p+2+n > len(b) {
			break
		}
		v := b[p+2 : p+2+n]
		switch name := map[byte]string{1: "Subnet Mask", 3: "Router", 6: "Domain Name Server", 50: "Requested IP Address", 54: "DHCP Server"}[code]; {
		case code == 53 && n == 1:
			info = map[byte]string{1: "Discover", 2: "Offer", 3: "Request", 4: "Decline", 5: "ACK", 6: "NAK", 7: "Release", 8: "Inform"}[v[0]]
			d.field(off+p, n+2, "DHCP Message Type: %s", info)
		case name != "" && n >= 4:
			d.field(off+p, n+2, "%s: %s", name, ip4(v))
		}
		p += 2 + n
	}
	d.sum.Info = fmt.Sprintf("DHCP %s - Transaction ID 0x%x", info, d.u32(off+4))
	if yours := ip4(b[16:]); yours != "0.0.0.0" {
		d.sum.Info += ", IP " + yours
	}
	return true
}
