package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"time"
)

// target is an address that shows whether the internet works:
// 1.1.1.1:443, http://host/path, https://host/path, dns://server/name or ping://host.
type target struct{ proto, host, port, path string }

func parseTarget(s string) (target, error) {
	s = strings.TrimSpace(s)
	proto, rest, ok := strings.Cut(s, "://")
	if !ok {
		proto, rest = "tcp", s
	}
	t := target{proto: strings.ToLower(proto)}
	addr, path, _ := strings.Cut(rest, "/")
	t.path = "/" + path
	switch t.proto {
	case "tcp", "ping":
		addr = rest
	case "http":
		t.port = "80"
	case "https":
		t.port = "443"
	case "dns":
		t.port, t.path = "53", path
		if path == "" {
			t.path = "example.com"
		}
	default:
		return t, errors.New("unknown protocol")
	}
	t.host = addr
	if h, p, err := net.SplitHostPort(addr); err == nil {
		t.host, t.port = h, p
	}
	if _, err := net.LookupPort("tcp", t.port); t.proto != "ping" && (err != nil || t.port == "") {
		return t, errors.New("bad port")
	}
	if t.host == "" || strings.ContainsAny(t.host, " :/?#@") || strings.ContainsFunc(t.path, func(r rune) bool { return r <= ' ' || r == 127 }) {
		return t, errors.New("bad address")
	}
	return t, nil
}

type cachedName struct {
	ip string
	at time.Time
}

// prober sends the checks. Every one goes through the network it is asked about.
type prober struct {
	cfg     Config
	targets []target
	mu      sync.Mutex
	names   map[string]cachedName
}

func newProber(c Config) *prober {
	p := &prober{cfg: c, names: map[string]cachedName{}}
	for _, s := range c.Targets {
		if t, err := parseTarget(s); err == nil {
			p.targets = append(p.targets, t)
		}
	}
	return p
}

func (p *prober) timeout() time.Duration { return time.Duration(p.cfg.TimeoutMs) * time.Millisecond }

// checkup is the result of one check of a network.
type checkup struct {
	ok   bool
	rtt  time.Duration // of the fastest target
	hits []bool        // which targets answered
}

// check asks all targets at once. One answer is enough: the internet works.
func (p *prober) check(iface string, s Snap) checkup {
	c := checkup{hits: make([]bool, len(p.targets))}
	if !s.Up {
		return c
	}
	type answer struct {
		i   int
		rtt time.Duration
		err error
	}
	ch := make(chan answer, len(p.targets))
	for i, t := range p.targets {
		go func() {
			rtt, err := p.ask(t, iface, s)
			ch <- answer{i, rtt, err}
		}()
	}
	// The others get a little more time, or one dead address would slow down every check.
	var enough <-chan time.Time
	for range p.targets {
		select {
		case a := <-ch:
			if a.err != nil {
				continue
			}
			c.hits[a.i] = true
			if !c.ok {
				enough = time.After(max(300*time.Millisecond, 3*a.rtt))
			}
			if !c.ok || a.rtt < c.rtt {
				c.ok, c.rtt = true, a.rtt
			}
		case <-enough:
			return c
		}
	}
	return c
}

// ask returns how long the answer of one target took.
func (p *prober) ask(t target, iface string, s Snap) (time.Duration, error) {
	host := t.host
	if net.ParseIP(host) == nil {
		var err error
		if host, err = p.resolve(host, iface, s); err != nil {
			return 0, err
		}
	}
	start := time.Now()
	switch t.proto {
	case "ping":
		err := ping(net.ParseIP(host), iface, s, p.timeout())
		return time.Since(start), err
	case "dns":
		_, err := p.query(net.JoinHostPort(host, t.port), t.path, iface, s)
		return time.Since(start), err
	}
	d := net.Dialer{Timeout: p.timeout()}
	bindDialer(&d, "tcp", iface, s.IP)
	c, err := d.Dial("tcp4", net.JoinHostPort(host, t.port))
	if err != nil {
		return 0, err
	}
	defer c.Close()
	rtt := time.Since(start)
	c.SetDeadline(start.Add(p.timeout()))
	if t.proto == "https" {
		if c, err = secure(c, t.host, p.cfg.TLSMin); err != nil {
			return 0, err
		}
	}
	if t.proto != "tcp" {
		err = get(c, t)
	}
	return rtt, err
}

// get asks for a page. The sign-in page of a public Wi-Fi must not pass for the internet:
// it answers with a temporary redirect, or with a page where an empty answer is due.
func get(c io.ReadWriter, t target) error {
	if _, err := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: switcher\r\nConnection: close\r\n\r\n", t.path, t.host); err != nil {
		return err
	}
	line, err := bufio.NewReader(io.LimitReader(c, 4096)).ReadString('\n')
	if err != nil {
		return err
	}
	code := 0
	if _, err := fmt.Sscanf(line, "HTTP/1.%d %d", new(int), &code); err != nil {
		return errors.New("not HTTP")
	}
	if strings.HasSuffix(t.path, "/generate_204") && code != 204 || code != 301 && code != 308 && code/100 != 2 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

// resolve finds the address of a name through the same network. A known address is
// kept when DNS fails, so a DNS failure alone does not count as a lost connection.
func (p *prober) resolve(name, iface string, s Snap) (string, error) {
	key := iface + "|" + name
	p.mu.Lock()
	old, known := p.names[key]
	p.mu.Unlock()
	if known && time.Since(old.at) < time.Duration(p.cfg.DNSCacheSec)*time.Second {
		return old.ip, nil
	}
	var last error
	for _, server := range p.cfg.DNSServers {
		ip, err := p.query(net.JoinHostPort(server, "53"), name, iface, s)
		if err == nil && ip == "" {
			err = fmt.Errorf("DNS: %s has no IPv4 address", name)
		}
		if err == nil {
			p.mu.Lock()
			p.names[key] = cachedName{ip, time.Now()}
			p.mu.Unlock()
			return ip, nil
		}
		last = err
	}
	if known {
		return old.ip, nil
	}
	return "", last
}

// query asks a DNS server for the IPv4 address of a name; ip is empty if there is none.
func (p *prober) query(server, name, iface string, s Snap) (ip string, err error) {
	id := uint16(rand.Uint32())
	q := binary.BigEndian.AppendUint16(nil, id)
	q = append(q, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0)
	for _, l := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if l == "" || len(l) > 63 {
			return "", errors.New("DNS: bad name")
		}
		q = append(append(q, byte(len(l))), l...)
	}
	q = append(q, 0, 0, 1, 0, 1)

	d := net.Dialer{Timeout: p.timeout()}
	bindDialer(&d, "udp", iface, s.IP)
	c, err := d.Dial("udp4", server)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(p.timeout()))
	if _, err := c.Write(q); err != nil {
		return "", err
	}
	buf := make([]byte, 1500)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return "", err
		}
		if n >= 12 && binary.BigEndian.Uint16(buf) == id && buf[2]&0x80 != 0 {
			return dnsAnswer(buf[:n])
		}
	}
}

func dnsAnswer(b []byte) (string, error) {
	damaged := errors.New("DNS: damaged answer")
	if code := b[3] & 15; code != 0 && code != 3 { // 3: no such name, but the server works
		return "", fmt.Errorf("DNS: error %d", code)
	}
	off := 12
	skipName := func() bool {
		for off < len(b) {
			n := int(b[off])
			switch {
			case n == 0:
				off++
				return true
			case n >= 0xc0:
				off += 2
				return true
			}
			off += n + 1
		}
		return false
	}
	for range binary.BigEndian.Uint16(b[4:]) {
		if !skipName() {
			return "", damaged
		}
		off += 4
	}
	for range binary.BigEndian.Uint16(b[6:]) {
		if !skipName() || off+10 > len(b) {
			return "", damaged
		}
		kind, size := binary.BigEndian.Uint16(b[off:]), int(binary.BigEndian.Uint16(b[off+8:]))
		off += 10
		if off+size > len(b) {
			return "", damaged
		}
		if kind == 1 && size == 4 {
			return net.IP(b[off : off+4]).String(), nil
		}
		off += size
	}
	return "", nil
}

// quality sums up the last checks. A target that never answered is left out: it is
// blocked or wrong, which says nothing about the network.
func quality(list []checkup) (latency, jitter time.Duration, loss int) {
	var last time.Duration
	answers, pairs, sent, lost := 0, 0, 0, 0
	for _, c := range list {
		if !c.ok {
			continue
		}
		if answers > 0 {
			jitter += (c.rtt - last).Abs()
			pairs++
		}
		latency += c.rtt
		last = c.rtt
		answers++
	}
	if answers > 0 {
		latency /= time.Duration(answers)
	}
	if pairs > 0 {
		jitter /= time.Duration(pairs)
	}
	if len(list) > 0 {
		for t := range list[0].hits {
			hits := 0
			for _, c := range list {
				if c.hits[t] {
					hits++
				}
			}
			if hits > 0 {
				sent += len(list)
				lost += len(list) - hits
			}
		}
	}
	if sent > 0 {
		loss = (lost*100 + sent/2) / sent
	}
	return latency, jitter, loss
}
