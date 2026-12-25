package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Snap is the addressing state of one interface.
type Snap struct {
	Up                bool // connected and has an address
	Link              bool // something is plugged in, perhaps still without an address
	IP, Mask, MAC, GW string
	Index             int
}

type Event struct {
	Kind  string // INFO ADDR FAIL SWITCH OK ERROR
	Iface string
	Key   string
	Args  []string
	Snap  Snap
}

func eventRow(e *Event, at time.Time) *Row {
	return &Row{Time: at, Iface: e.Iface, Event: e, Sum: Summary{Src: e.Iface, Dst: e.Snap.GW, Proto: "SWITCHER", Layers: " switcher "}}
}

// LinkState is everything known about one network in use.
type LinkState struct {
	Net     Network
	Snap    Snap
	Known   bool   // checked at least once
	Healthy bool   // has internet
	Poor    bool   // has internet, but worse than the user allows
	Router  string // Wi-Fi: the name of its network
	Away    bool   // Wi-Fi: moved to another router because of a failure
	RTT     time.Duration
	Jitter  time.Duration
	Loss    int    // percent
	Rx, Tx  uint64 // bytes per second

	fails, oks int
	fresh      bool // a new router: its first answer is enough
	last       []checkup
	checked    time.Time
	rx, tx     uint64
	counted    time.Time
}

type command struct {
	Do  string // pin | auto | lang | settings
	Arg string
}

type Monitor struct {
	mu       sync.Mutex
	Cfg      Config
	Links    []LinkState // in order of priority; changed only by Run
	Ports    []LinkState // Ethernet and USB without a network now, only to be shown
	Active   int         // the one in use, -1 while unknown
	Pinned   string      // interface chosen by hand, empty = automatic
	Dir      string      // the log goes here unless its path is full
	Echo     bool
	Rows     []*Row
	count    int
	Packets  int               // captured in total
	CapState map[string]string // interface -> what stops the capture, empty if nothing
	Paused   atomic.Bool
	Selected int // row being studied on the screen, 0 if none

	remote   func(command) // set in the separate window: the main program does the work
	commands chan command
	reload   chan Config
	wake     chan struct{} // something was plugged in or out
	watchMu  sync.Mutex
	watchers []chan struct{}

	pace     func() int // a phone checks less often to save its battery: this many times
	probe    *prober
	routed   string // interface that our routes lead to, empty if there are none
	routedAt Snap
	switched time.Time
	hooked   bool // on_failover ran and on_restore has not yet
	lastErr  string

	kinds   map[string]string  // network card -> ethernet, wifi, usb
	roamers map[string]*roamer // by Wi-Fi card
	roamed  time.Time
}

func NewMonitor(c Config) *Monitor {
	m := &Monitor{Active: -1, CapState: map[string]string{}, roamers: map[string]*roamer{}, commands: make(chan command, 8), reload: make(chan Config, 1), wake: make(chan struct{}, 1)}
	m.configure(c)
	return m
}

func (m *Monitor) configure(c Config) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.Links
	m.Cfg, m.Links, m.Active, m.probe = c, nil, -1, newProber(c)
	for _, n := range c.enabled() {
		l := LinkState{Net: n}
		if i := slices.IndexFunc(old, func(o LinkState) bool { return o.Net == n }); i >= 0 {
			l = old[i]
			l.last, l.Poor = nil, false // the targets or the limits may have changed
		}
		m.Links = append(m.Links, l)
	}
}

// Watch returns a channel that gets a signal after every change.
func (m *Monitor) Watch() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	m.watchMu.Lock()
	m.watchers = append(m.watchers, ch)
	m.watchMu.Unlock()
	return ch, func() {
		m.watchMu.Lock()
		m.watchers = slices.DeleteFunc(m.watchers, func(c chan struct{}) bool { return c == ch })
		m.watchMu.Unlock()
	}
}

func (m *Monitor) notify() {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	for _, ch := range m.watchers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Do passes a command of the user on: to the main program or to Run.
func (m *Monitor) Do(c command) {
	if m.remote != nil {
		m.remote(c)
		return
	}
	if c.Do == "lang" {
		m.mu.Lock()
		m.Cfg.Language = c.Arg
		m.mu.Unlock()
		m.notify()
		return
	}
	select {
	case m.commands <- c:
	default:
	}
}

// Reload applies new settings without a restart.
func (m *Monitor) Reload(c Config) {
	select {
	case <-m.reload: // not applied yet and already outdated
	default:
	}
	m.reload <- c
}

func (m *Monitor) log(kind, iface string, s Snap, key string, args ...string) {
	now := time.Now()
	e := &Event{kind, iface, key, args, s}
	m.mu.Lock()
	m.addRow(eventRow(e, now))
	c := m.Cfg
	m.mu.Unlock()
	if c.LogLevel != "error" || kind == "ERROR" || kind == "FAIL" || kind == "SWITCH" {
		m.write(c, now, e, T(c.Language, key, args...))
	}
	m.notify()
}

func (m *Monitor) write(c Config, now time.Time, e *Event, text string) {
	s := e.Snap
	line := fmt.Sprintf("%s\t%s\t%s\tip=%s%s\tmac=%s\tgw=%s\t%s\n",
		now.Format("2006-01-02 15:04:05"), e.Kind, e.Iface, s.IP, s.Mask, s.MAC, s.GW, text)
	if c.LogFormat == "json" {
		b, _ := json.Marshal(struct {
			Time      string `json:"time"`
			Kind      string `json:"kind"`
			Interface string `json:"interface"`
			IP        string `json:"ip"`
			MAC       string `json:"mac"`
			Gateway   string `json:"gateway"`
			Text      string `json:"text"`
		}{now.Format(time.RFC3339), e.Kind, e.Iface, s.IP + s.Mask, s.MAC, s.GW, text})
		line = string(b) + "\n"
	}
	if m.Echo {
		fmt.Print(line)
	}
	path := c.LogFile
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.Dir, path)
	}
	if max := int64(c.LogMaxKB) * 1024; max > 0 {
		if st, err := os.Stat(path); err == nil && st.Size() > max {
			os.Remove(path + ".1")
			os.Rename(path, path+".1")
		}
	}
	if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.WriteString(line)
		f.Close()
	}
}

// addressing returns the snapshot of a network together with its gateway.
func addressing(n Network) Snap {
	s := snapshot(n.Interface)
	s.GW = n.Gateway
	if s.GW == "" && s.Up {
		s.GW = gateway(n.Interface, s.Index)
	}
	return s
}

// checkAll checks all networks at the same time.
func (m *Monitor) checkAll() {
	snaps, results := make([]Snap, len(m.Links)), make([]*checkup, len(m.Links))
	a, idle := m.Active, time.Duration(m.Cfg.IdleSec)*time.Second
	calm := a >= 0 && m.Links[a].Healthy && !m.Links[a].Poor && m.Links[a].fails == 0
	var wg sync.WaitGroup
	for i := range m.Links {
		l := &m.Links[i]
		name := l.Net.Interface
		snaps[i] = addressing(l.Net)
		// While all is well, spare networks are checked rarely: their traffic may cost money.
		if calm && i > a && snaps[i] == l.Snap && time.Since(l.checked) < idle {
			continue
		}
		loosen(name)
		l.checked = time.Now()
		wg.Go(func() {
			r := m.probe.check(name, snaps[i])
			results[i] = &r
		})
	}
	wg.Wait()
	for i := range m.Links {
		m.measure(&m.Links[i], snaps[i])
		if results[i] != nil {
			m.judge(&m.Links[i], snaps[i], *results[i])
		}
	}
	m.notify()
}

// measure finds out how much traffic a network carries now.
func (m *Monitor) measure(l *LinkState, s Snap) {
	now := time.Now()
	rx, tx, ok := traffic(l.Net.Interface, s.Index)
	m.mu.Lock()
	defer m.mu.Unlock()
	l.Rx, l.Tx = 0, 0
	if sec := now.Sub(l.counted).Seconds(); ok && !l.counted.IsZero() && sec > 0 && rx >= l.rx && tx >= l.tx {
		l.Rx, l.Tx = uint64(float64(rx-l.rx)/sec), uint64(float64(tx-l.tx)/sec)
	}
	l.rx, l.tx, l.counted = rx, tx, now
	if !ok {
		l.counted = time.Time{}
	}
}

func (m *Monitor) judge(l *LinkState, s Snap, r checkup) {
	name := l.Net.Interface
	m.mu.Lock()
	c := m.Cfg
	old := *l
	// Keep the last gateway while the link is down: it is needed to remove routes.
	if s.GW == "" && !s.Up {
		s.GW = old.Snap.GW
	}
	l.Snap, l.Known = s, true
	if r.ok {
		l.oks++
		l.fails = 0
		if !old.Known || l.fresh || l.oks >= c.RestoreCount {
			l.Healthy, l.fresh = true, false
		}
	} else {
		l.fails++
		l.oks = 0
		// A dropped link needs no confirmation.
		if !old.Known || !s.Up || l.fails >= c.FailCount {
			l.Healthy = false
		}
	}
	l.last = append(l.last, r)
	if n := len(l.last) - c.QualityWindow; n > 0 {
		l.last = l.last[n:]
	}
	if l.Healthy && !old.Healthy {
		// The failure itself must not count against the restored network.
		l.last = l.last[max(0, len(l.last)-l.oks):]
	}
	l.RTT, l.Jitter, l.Loss = quality(l.last)
	l.Poor = l.Healthy && poor(c, l, old.Poor)

	cur := *l
	m.mu.Unlock()

	if p := old.Snap; !old.Known || p.Up != s.Up || p.IP != s.IP || p.Mask != s.Mask || p.MAC != s.MAC || p.GW != s.GW {
		state := "down"
		if s.Up {
			state = "up"
		}
		m.log("ADDR", name, s, "addr", state)
	}
	switch {
	case cur.Healthy && !old.Healthy && old.Known:
		m.log("OK", name, s, "linkok")
	case !cur.Healthy && (old.Healthy || !old.Known):
		m.log("FAIL", name, s, "linkfail")
	case cur.Poor && !old.Poor:
		m.log("FAIL", name, s, "linkpoor", figures(&cur)...)
	case cur.Healthy && old.Healthy && old.Poor && !cur.Poor:
		m.log("OK", name, s, "linkgood", figures(&cur)...)
	}
	if c.LogLevel == "debug" {
		text := fmt.Sprintf("ok=%v rtt=%.1fms jitter=%.1fms loss=%d%% rx=%dB/s tx=%dB/s", r.ok, ms(cur.RTT), ms(cur.Jitter), cur.Loss, cur.Rx, cur.Tx)
		m.write(c, time.Now(), &Event{Kind: "CHECK", Iface: name, Snap: s}, text)
	}
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func figures(l *LinkState) []string {
	return []string{fmt.Sprintf("%.0f", ms(l.RTT)), fmt.Sprintf("%.0f", ms(l.Jitter)), fmt.Sprint(l.Loss)}
}

// poor compares the network with the user's limits. Getting out of the state takes
// a clear improvement, or a network near the limit would go back and forth.
func poor(c Config, l *LinkState, was bool) bool {
	if len(l.last) < min(5, c.QualityWindow) {
		return was
	}
	over := func(value float64, limit int) bool {
		x := float64(limit)
		if was {
			x *= .8
		}
		return limit > 0 && value > x
	}
	return over(ms(l.RTT), c.MaxLatencyMs) || over(ms(l.Jitter), c.MaxJitterMs) || over(float64(l.Loss), c.MaxLossPct)
}

// choose picks the network to use. hold means that the last switch was a moment ago.
func choose(links []LinkState, active, pinned int, autoReturn, hold bool) int {
	if pinned >= 0 && links[pinned].Snap.Up {
		return pinned
	}
	usable := func(l LinkState) bool { return l.Healthy && !l.Poor }
	best := slices.IndexFunc(links, usable)
	if active >= 0 && links[active].Healthy {
		// The current network works. Is there a reason to leave it?
		if best < 0 || hold || usable(links[active]) && !autoReturn {
			return active
		}
		return best
	}
	for _, ok := range []func(l LinkState) bool{
		usable,
		func(l LinkState) bool { return l.Healthy },
		func(l LinkState) bool { return l.oks > 0 }, // just appeared, but answers
		func(l LinkState) bool { return l.Snap.Up },
	} {
		if active >= 0 && ok(links[active]) {
			return active // the others are no better, and a switch breaks connections
		}
		if i := slices.IndexFunc(links, ok); i >= 0 {
			return i
		}
	}
	return max(active, 0)
}

func (m *Monitor) fail(iface string, s Snap, err error) {
	// Do not repeat the same error every second.
	if err.Error() != m.lastErr {
		m.lastErr = err.Error()
		m.log("ERROR", iface, s, "error", err.Error())
	}
}

// decide switches the networks when it is time to.
func (m *Monitor) decide() {
	m.mu.Lock()
	c, top := m.Cfg, m.Links[0]
	m.mu.Unlock()
	pinned := slices.IndexFunc(m.Links, func(l LinkState) bool { return l.Net.Interface == m.Pinned })
	leave := pinned > 0 || pinned < 0 && (!top.Healthy || top.Poor)
	if leave && !m.hooked {
		m.hooked = true
		m.hook(c.OnFailover)
	}
	hold := time.Since(m.switched) < time.Duration(c.HoldSec)*time.Second
	next := choose(m.Links, m.Active, pinned, c.AutoReturn, hold)
	if err := m.route(next); err != nil {
		m.fail(m.Links[next].Net.Interface, m.Links[next].Snap, err)
		return
	}
	m.lastErr = ""
	if next != m.Active {
		reason := "@r.lost"
		switch {
		case next == pinned:
			reason = "@r.manual"
		case m.Active >= 0 && m.Links[m.Active].Healthy && m.Links[m.Active].Poor:
			reason = "@r.poor"
		}
		first := m.Active < 0
		m.mu.Lock()
		m.Active = next
		m.mu.Unlock()
		l := m.Links[next]
		if next > 0 {
			m.log("SWITCH", l.Net.Interface, l.Snap, "tobackup", l.Net.Interface, reason)
		} else if !first {
			m.log("SWITCH", l.Net.Interface, l.Snap, "toprimary", l.Net.Interface)
		}
		if !first || next > 0 {
			m.switched = time.Now()
		}
	}
	if !leave && next == 0 && m.hooked {
		m.hooked = false
		m.hook(c.OnRestore)
	}
}

// route leads the traffic to network i. The first network needs no routes of ours,
// unless the system itself prefers another one from the list. A connection that is not
// in the list, such as a VPN, is left alone.
func (m *Monitor) route(i int) error {
	l := m.Links[i]
	want := i > 0
	if i == 0 {
		def := defaultInterface()
		want = def != l.Net.Interface && slices.ContainsFunc(m.Links, func(o LinkState) bool { return o.Net.Interface == def })
	}
	want = want && l.Snap.Up
	at := m.routedAt
	if want && m.routed == l.Net.Interface && at.GW == l.Snap.GW && at.IP == l.Snap.IP && at.Index == l.Snap.Index && hasRoutes(m.routed, at) {
		return nil
	}
	err := m.unroute()
	if !want || err != nil {
		return err
	}
	if err := addRoutes(l.Net.Interface, l.Snap); err != nil {
		return err
	}
	m.routed, m.routedAt = l.Net.Interface, l.Snap
	return nil
}

func (m *Monitor) unroute() error {
	if m.routed == "" {
		return nil
	}
	name := m.routed
	m.routed = ""
	return delRoutes(name, m.routedAt)
}

func (m *Monitor) begin() {
	m.discover()
	m.mu.Lock()
	if !slices.ContainsFunc(m.Links, func(l LinkState) bool { return l.Net.Interface == m.Pinned }) {
		m.Pinned = ""
	}
	m.mu.Unlock()
	var names []string
	for _, l := range m.Links {
		// Remove routes left over after a crash.
		delRoutes(l.Net.Interface, snapshot(l.Net.Interface))
		names = append(names, l.Net.Interface)
	}
	m.log("INFO", names[0], snapshot(names[0]), "start", strings.Join(names, ", "))
}

func (m *Monitor) end() {
	if err := m.unroute(); err != nil {
		m.fail(m.Links[0].Net.Interface, m.Links[0].Snap, err)
	}
	if m.hooked {
		m.hooked = false
		m.hook(m.Cfg.OnRestore)
	}
	restoreFilter()
}

func (m *Monitor) Run(stop <-chan struct{}) {
	m.begin()
	for {
		wait := time.Duration(m.Cfg.IntervalSec) * time.Second
		began := time.Now()
		m.checkAll()
		m.decide()
		m.roam(time.Now())
		if m.roaming() {
			wait = min(wait, time.Second)
		}
		if m.pace != nil {
			wait *= time.Duration(m.pace())
		}
		select {
		case <-stop:
			m.end()
			m.log("INFO", m.Links[0].Net.Interface, m.Links[0].Snap, "stop")
			return
		case c := <-m.reload:
			m.end()
			m.configure(c)
			m.begin()
		case c := <-m.commands:
			m.obey(c)
		case <-m.wake:
			for _, r := range m.roamers {
				r.look = true
			}
			time.Sleep(settle)
		case <-time.After(time.Until(began.Add(wait))):
		}
		m.welcome(m.discover())
	}
}

func (m *Monitor) obey(c command) {
	pin := ""
	if c.Do == "pin" {
		pin = c.Arg
	}
	i := slices.IndexFunc(m.Links, func(l LinkState) bool { return l.Net.Interface == pin })
	if c.Do != "auto" && i < 0 {
		return
	}
	m.mu.Lock()
	m.Pinned = pin
	m.mu.Unlock()
	if i >= 0 {
		m.log("INFO", pin, m.Links[i].Snap, "forced", pin)
	} else {
		m.log("INFO", m.Links[0].Net.Interface, m.Links[0].Snap, "auto")
	}
}

func (m *Monitor) hook(cmd string) {
	if cmd == "" {
		return
	}
	l := m.Links[0]
	m.log("INFO", l.Net.Interface, l.Snap, "hook", cmd)
	if err := shell(cmd); err != nil {
		m.log("ERROR", l.Net.Interface, l.Snap, "error", err.Error())
	}
}
