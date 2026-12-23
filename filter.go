package main

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

type matcher func(*Row) bool

const protocols = " eth vlan arp ip ipv6 icmp icmpv6 igmp tcp udp tls http dns mdns dhcp quic ntp ssdp switcher "

// parseFilter understands the simple part of Wireshark's display filters:
//
//	tcp    !arp    ip.addr == 10.0.0.0/8    tcp.port == 443 && !tls    dns || icmp
//
// Any other word is searched for in the addresses and the description.
func parseFilter(s string) (matcher, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	s = strings.NewReplacer(" and ", "&&", " or ", "||", "not ", "!").Replace(strings.ToLower(s))
	var any []matcher
	for _, part := range strings.Split(s, "||") {
		var all []matcher
		for _, t := range strings.Split(part, "&&") {
			f, err := parseTerm(strings.TrimSpace(t))
			if err != nil {
				return nil, err
			}
			all = append(all, f)
		}
		any = append(any, func(r *Row) bool {
			for _, f := range all {
				if !f(r) {
					return false
				}
			}
			return true
		})
	}
	return func(r *Row) bool {
		for _, f := range any {
			if f(r) {
				return true
			}
		}
		return false
	}, nil
}

func parseTerm(t string) (matcher, error) {
	if rest, ok := strings.CutPrefix(t, "!"); ok && !strings.HasPrefix(rest, "=") {
		f, err := parseTerm(strings.TrimSpace(rest))
		return func(r *Row) bool { return !f(r) }, err
	}
	if field, value, ok := strings.Cut(t, "!="); ok {
		f, err := parseField(strings.TrimSpace(field), strings.TrimSpace(value))
		return func(r *Row) bool { return !f(r) }, err
	}
	if field, value, ok := strings.Cut(t, "=="); ok {
		return parseField(strings.TrimSpace(field), strings.TrimSpace(value))
	}
	if t == "" || strings.ContainsAny(t, "=()<>&|") {
		return nil, fmt.Errorf("bad filter: %q", t)
	}
	if strings.Contains(protocols, " "+t+" ") {
		return func(r *Row) bool { return strings.Contains(r.Sum.Layers, " "+t+" ") }, nil
	}
	return func(r *Row) bool {
		for _, s := range []string{r.Sum.Src, r.Sum.Dst, r.Sum.Info, r.Iface} {
			if strings.Contains(strings.ToLower(s), t) {
				return true
			}
		}
		return false
	}, nil
}

func parseField(field, value string) (matcher, error) {
	switch field {
	case "ip.addr", "ip.src", "ip.dst", "ipv6.addr", "ipv6.src", "ipv6.dst":
		p, err := netip.ParsePrefix(value)
		if err != nil {
			a, err := netip.ParseAddr(value)
			if err != nil {
				return nil, err
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		in := func(s string) bool { a, err := netip.ParseAddr(s); return err == nil && p.Contains(a) }
		_, side, _ := strings.Cut(field, ".")
		return func(r *Row) bool {
			return side != "dst" && in(r.Sum.Src) || side != "src" && in(r.Sum.Dst)
		}, nil
	case "tcp.port", "udp.port", "port":
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, err
		}
		layer, _, _ := strings.Cut(field, ".")
		return func(r *Row) bool {
			return (r.Sum.SrcPort == n || r.Sum.DstPort == n) && (layer == "port" || strings.Contains(r.Sum.Layers, " "+layer+" "))
		}, nil
	}
	return nil, fmt.Errorf("unknown field: %q", field)
}
