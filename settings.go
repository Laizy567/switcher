package main

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// The settings as the window shows them. Everything here works without Windows, so it
// can be tested; settings_windows.go only draws it.

const (
	tabNetworks = iota
	tabRouters
	tabChecks
	tabSwitching
	tabProgram
	tabCount
)

// option is one setting. Its name, help and choices are in texts under "o.", "h.", "c.".
type option struct {
	key  string
	tab  int
	flag func(*Config) *bool
	num  func(*Config) *int
	text func(*Config) *string
	list func(*Config) *[]string

	min, max int
	unit     string // text key
	off      bool   // may be switched off with a tick: stored as 0 or an empty text
	choice   []string
	usual    string // offered when it is switched on for the first time
}

// autostart is not in the file: Windows itself keeps it.
const autostartKey = "autostart"

const autoWiredKey = "auto_wired"

var options = []option{
	{key: "targets", tab: tabChecks, list: func(c *Config) *[]string { return &c.Targets }},
	{key: "interval_sec", tab: tabChecks, num: func(c *Config) *int { return &c.IntervalSec }, min: 1, max: 3600, unit: "u.sec"},
	{key: "idle_interval_sec", tab: tabChecks, num: func(c *Config) *int { return &c.IdleSec }, min: 1, max: 3600, unit: "u.sec"},
	{key: "timeout_ms", tab: tabChecks, num: func(c *Config) *int { return &c.TimeoutMs }, min: 100, max: 60000, unit: "u.ms"},
	{key: "fail_count", tab: tabChecks, num: func(c *Config) *int { return &c.FailCount }, min: 1, max: 1000, unit: "u.times"},
	{key: "restore_count", tab: tabChecks, num: func(c *Config) *int { return &c.RestoreCount }, min: 1, max: 1000, unit: "u.times"},
	{key: "dns_servers", tab: tabChecks, list: func(c *Config) *[]string { return &c.DNSServers }},
	{key: "dns_cache_sec", tab: tabChecks, num: func(c *Config) *int { return &c.DNSCacheSec }, max: 86400, unit: "u.sec", off: true, usual: "300"},
	{key: "tls_min", tab: tabChecks, text: func(c *Config) *string { return &c.TLSMin }, choice: []string{"1.2", "1.3"}},

	{key: autoWiredKey, tab: tabSwitching, flag: func(c *Config) *bool { return &c.AutoWired }},
	{key: "auto_return", tab: tabSwitching, flag: func(c *Config) *bool { return &c.AutoReturn }},
	{key: "router_switch", tab: tabSwitching, flag: func(c *Config) *bool { return &c.RouterSwitch }},
	{key: "router_return_min", tab: tabSwitching, num: func(c *Config) *int { return &c.RouterReturnMin }, max: 1440, unit: "u.min", off: true, usual: "10"},
	{key: "max_latency_ms", tab: tabSwitching, num: func(c *Config) *int { return &c.MaxLatencyMs }, max: 60000, unit: "u.ms", off: true, usual: "300"},
	{key: "max_jitter_ms", tab: tabSwitching, num: func(c *Config) *int { return &c.MaxJitterMs }, max: 60000, unit: "u.ms", off: true, usual: "100"},
	{key: "max_loss_percent", tab: tabSwitching, num: func(c *Config) *int { return &c.MaxLossPct }, max: 99, unit: "u.pct", off: true, usual: "20"},
	{key: "quality_window", tab: tabSwitching, num: func(c *Config) *int { return &c.QualityWindow }, min: 2, max: 600, unit: "u.checks"},
	{key: "hold_sec", tab: tabSwitching, num: func(c *Config) *int { return &c.HoldSec }, max: 86400, unit: "u.sec", off: true, usual: "60"},
	{key: "on_failover", tab: tabSwitching, text: func(c *Config) *string { return &c.OnFailover }, off: true},
	{key: "on_restore", tab: tabSwitching, text: func(c *Config) *string { return &c.OnRestore }, off: true},

	{key: "open_monitor", tab: tabProgram, flag: func(c *Config) *bool { return &c.OpenMonitor }},
	{key: "notify", tab: tabProgram, flag: func(c *Config) *bool { return &c.Notify }},
	{key: "capture", tab: tabProgram, flag: func(c *Config) *bool { return &c.Capture }},
	{key: "language", tab: tabProgram, text: func(c *Config) *string { return &c.Language }, choice: []string{"ru", "en"}},
	{key: "log_level", tab: tabProgram, text: func(c *Config) *string { return &c.LogLevel }, choice: []string{"error", "info", "debug"}},
	{key: "log_format", tab: tabProgram, text: func(c *Config) *string { return &c.LogFormat }, choice: []string{"text", "json"}},
	{key: "log_file", tab: tabProgram, text: func(c *Config) *string { return &c.LogFile }},
	{key: "log_max_kb", tab: tabProgram, num: func(c *Config) *int { return &c.LogMaxKB }, max: 1 << 20, unit: "u.kb", off: true, usual: "512"},
}

// get returns the value as the user types it.
func (o *option) get(c *Config) string {
	switch {
	case o.num != nil:
		return strconv.Itoa(*o.num(c))
	case o.list != nil:
		return strings.Join(*o.list(c), ", ")
	case o.text != nil:
		return *o.text(c)
	}
	return ""
}

func (o *option) set(c *Config, s string) error {
	s = strings.TrimSpace(s)
	switch {
	case o.num != nil:
		n, err := strconv.Atoi(s)
		if err != nil {
			return &problem{o.key, T(c.Language, "badnumber", T(c.Language, "o."+o.key))}
		}
		*o.num(c) = n
	case o.list != nil:
		*o.list(c) = strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r <= ' ' })
	case o.text != nil:
		*o.text(c) = s
	}
	return nil
}

func (o *option) check(c *Config) error {
	name := T(c.Language, "o."+o.key)
	if o.num != nil {
		if n := *o.num(c); n < o.min || n > o.max {
			return &problem{o.key, T(c.Language, "badrange", name, strconv.Itoa(o.min), strconv.Itoa(o.max))}
		}
	}
	if o.text != nil {
		s := *o.text(c)
		if len(o.choice) > 0 && !slices.Contains(o.choice, s) || s == "" && !o.off {
			return &problem{o.key, T(c.Language, "badvalue", name)}
		}
	}
	return nil
}

// form is what the user has changed in the window but not saved yet.
type form struct {
	draft     Config
	autostart bool
	typed     map[string]string // values as typed, by key of the option
	on        map[string]bool   // ticks of options with "off"
	models    map[string]string // network card -> its model
	kinds     map[string]string // network card -> ethernet, wifi, usb
	saved     []savedRouter     // the system has passwords for them
	seen      map[string]int    // signal of those in range
}

// line is one row of the list on the left.
type line struct {
	key    string // of the option, or the name of the network, empty for the empty USB ports
	router bool   // the name is that of a router
	opt    *option
	ticked bool
	tick   bool // has a tick at all
}

func newForm(c Config, autostart bool, all []card) *form {
	f := &form{autostart: autostart, models: map[string]string{}, kinds: map[string]string{}}
	c.Networks, c.Routers = slices.Clone(c.Networks), slices.Clone(c.Routers)
	f.load(c, options)
	f.meet(all)
	return f
}

// meet adds the cards that are not in the list yet, such as a phone plugged in a moment ago.
func (f *form) meet(all []card) (found bool) {
	// Virtual cards do not lead to the internet by themselves: they are shown if there are no others.
	physical, usb := slices.ContainsFunc(all, func(k card) bool { return k.physical }), f.usb()
	for _, k := range all {
		f.models[k.name], f.kinds[k.name] = k.model, k.kind
		if k.physical == physical && f.network(k.name) == nil {
			f.draft.Networks = append(f.draft.Networks, Network{Interface: k.name, Off: !k.wired(), Auto: k.wired()})
			found = true
		}
	}
	if found {
		f.arrange()
	}
	return found || usb != f.usb()
}

// meetRouters adds the networks that the system has got passwords for.
func (f *form) meetRouters(saved []savedRouter, seen map[string]int) (found bool) {
	n := len(f.draft.Routers)
	f.saved, f.seen = saved, seen
	f.draft.Routers = arrangeRouters(f.draft.Routers, saved, seen)
	return len(f.draft.Routers) != n
}

// router returns a line of the list of routers and its place.
func (f *form) router(name string) (*Router, int) {
	i := slices.IndexFunc(f.draft.Routers, func(x Router) bool { return x.Name == name })
	if i < 0 {
		return nil, i
	}
	return &f.draft.Routers[i], i
}

// decidedRouters keeps the whole list in the file: its order is now the user's.
func (f *form) decidedRouters() {
	for i := range f.draft.Routers {
		f.draft.Routers[i].Auto = false
	}
}

// enough tells whether there is something to switch between.
func (f *form) enough() bool {
	if f.count() > 1 {
		return true
	}
	n := 0
	for _, x := range f.draft.Routers {
		if !x.Off {
			n++
		}
	}
	wireless := slices.ContainsFunc(f.draft.Networks, func(n Network) bool { return f.used(n) && f.kinds[n.Interface] == kindWifi })
	return wireless && f.draft.RouterSwitch && n > 1
}

// usb tells whether there is a USB network in the list. If not, the ports get a line of their own.
func (f *form) usb() bool {
	return slices.ContainsFunc(f.draft.Networks, func(n Network) bool { return f.kinds[n.Interface] == kindUSB })
}

// arrange puts the networks that join by themselves where the monitor will put them.
func (f *form) arrange() {
	var list, auto []Network
	for _, n := range f.draft.Networks {
		if n.Auto {
			auto = append(auto, n)
		} else {
			list = append(list, n)
		}
	}
	for _, n := range auto {
		i := len(list)
		if f.draft.AutoWired {
			i = placeFor(f.kinds[n.Interface], list, f.kinds)
		}
		list = slices.Insert(list, i, n)
	}
	f.draft.Networks = list
}

// used tells whether a network has a tick.
func (f *form) used(n Network) bool {
	if n.Auto {
		return f.draft.AutoWired
	}
	return !n.Off
}

// count tells how many networks have a tick.
func (f *form) count() (n int) {
	for _, l := range f.draft.Networks {
		if f.used(l) {
			n++
		}
	}
	return n
}

// decided marks that the user has changed something about a network: from now on it is
// kept in the file like any other.
func (f *form) decided(n *Network) {
	n.Off, n.Auto = !f.used(*n), false
}

func (f *form) setGateway(name, text string) {
	n := f.network(name)
	if n.Gateway = text; strings.TrimSpace(text) != "" {
		f.decided(n)
	}
}

func (f *form) load(c Config, list []option) {
	if f.typed == nil {
		f.draft, f.typed, f.on = c, map[string]string{}, map[string]bool{}
	}
	for i := range list {
		o := &list[i]
		v := o.get(&c)
		if o.off {
			f.on[o.key] = v != "" && v != "0"
			if !f.on[o.key] {
				v = o.usual
			}
		}
		if o.flag != nil {
			*o.flag(&f.draft) = *o.flag(&c)
		}
		f.typed[o.key] = v
	}
}

// reset puts the usual values back on one tab.
func (f *form) reset(tab int) {
	if tab == tabRouters {
		f.draft.Routers = arrangeRouters(nil, f.saved, f.seen)
		return
	}
	var list []option
	for _, o := range options {
		if o.tab == tab && o.key != "language" {
			list = append(list, o)
		}
	}
	f.load(defaultConfig(), list)
	f.arrange()
}

func (f *form) lines(tab int) (list []line) {
	if tab == tabNetworks {
		for _, n := range f.draft.Networks {
			list = append(list, line{key: n.Interface, ticked: f.used(n), tick: true})
		}
		if !f.usb() {
			list = append(list, line{})
		}
		return list
	}
	if tab == tabRouters {
		for _, x := range f.draft.Routers {
			list = append(list, line{key: x.Name, router: true, ticked: !x.Off, tick: true})
		}
		return list
	}
	if tab == tabProgram && hasAutostart {
		list = append(list, line{key: autostartKey, ticked: f.autostart, tick: true})
	}
	for i := range options {
		o := &options[i]
		if o.tab != tab {
			continue
		}
		l := line{key: o.key, opt: o, tick: o.off || o.flag != nil, ticked: f.on[o.key]}
		if o.flag != nil {
			l.ticked = *o.flag(&f.draft)
		}
		list = append(list, l)
	}
	return list
}

func (f *form) tick(l line, on bool) {
	switch {
	case l.router:
		if x, _ := f.router(l.key); x != nil {
			f.decidedRouters()
			x.Off = !on
		}
	case l.opt == nil && l.key == autostartKey:
		f.autostart = on
	case l.opt == nil:
		if n := f.network(l.key); n != nil {
			n.Off, n.Auto = !on, false
		}
	case l.opt.flag != nil:
		*l.opt.flag(&f.draft) = on
		if l.key == autoWiredKey {
			f.arrange()
		}
	default:
		f.on[l.key] = on
	}
}

func (f *form) network(name string) *Network {
	for i := range f.draft.Networks {
		if f.draft.Networks[i].Interface == name {
			return &f.draft.Networks[i]
		}
	}
	return nil
}

// value returns the text of the second column.
func (f *form) value(l line, lang string) string {
	if l.opt == nil || l.opt.flag != nil {
		return ""
	}
	if l.opt.off && !f.on[l.key] {
		return T(lang, "off")
	}
	v := f.typed[l.key]
	if len(l.opt.choice) > 0 {
		return T(lang, "c."+l.key+"."+v)
	}
	if l.opt.unit != "" {
		v += " " + T(lang, l.opt.unit)
	}
	return v
}

// move shifts a network up or down and returns its new place.
func (f *form) move(i, by int) int {
	n, to := f.draft.Networks, i+by
	if i < 0 || i >= len(n) || to < 0 || to >= len(n) {
		return i
	}
	f.decided(&n[i])
	f.decided(&n[to])
	n[i], n[to] = n[to], n[i]
	return to
}

// moveRouter shifts a router up or down and returns its new place.
func (f *form) moveRouter(i, by int) int {
	x, to := f.draft.Routers, i+by
	if i < 0 || i >= len(x) || to < 0 || to >= len(x) {
		return i
	}
	f.decidedRouters()
	x[i], x[to] = x[to], x[i]
	return to
}

// finish turns the form into settings, or says what is wrong with them.
func (f *form) finish() (Config, error) {
	c := f.draft
	c.Language = f.typed["language"]
	c.Networks = nil
	chosen := slices.ContainsFunc(f.draft.Networks, func(n Network) bool { return !n.Auto && !n.Off })
	for _, n := range f.draft.Networks {
		n.Gateway = strings.TrimSpace(n.Gateway)
		switch {
		case n.Auto && (chosen || !c.AutoWired):
			continue // it joins by itself or is not used at all
		case n.Auto:
			n.Auto = false // there must be at least one network in the file
		case n.Off && n.Gateway == "" && !(card{kind: f.kinds[n.Interface]}).wired():
			continue // the tick of a wired one is remembered, or it would join again
		}
		c.Networks = append(c.Networks, n)
	}
	if c.Routers = nil; slices.ContainsFunc(f.draft.Routers, func(x Router) bool { return !x.Auto }) {
		c.Routers = slices.Clone(f.draft.Routers)
		for i := range c.Routers {
			c.Routers[i].Auto = false // the new ones get their place in the list too
		}
	}
	for i := range options {
		o := &options[i]
		v := f.typed[o.key]
		if o.off && !f.on[o.key] {
			v = ""
			if o.num != nil {
				v = "0"
			}
		}
		if err := o.set(&c, v); err != nil {
			return c, err
		}
		if o.off && f.on[o.key] && (v == "" || v == "0") {
			return c, &problem{o.key, T(c.Language, "badvalue", T(c.Language, "o."+o.key))}
		}
	}
	err := c.validate()
	if err == errNoNetworks {
		err = &problem{"", T(c.Language, "nonets")}
	}
	return c, err
}

// changed reports whether there is something to save.
func (f *form) changed(saved *form) bool {
	return f.autostart != saved.autostart || !reflect.DeepEqual(f.draft, saved.draft) ||
		!reflect.DeepEqual(f.typed, saved.typed) || !reflect.DeepEqual(f.on, saved.on)
}

func (f *form) clone() *form {
	c := *f
	c.draft.Networks, c.draft.Routers = slices.Clone(f.draft.Networks), slices.Clone(f.draft.Routers)
	c.typed, c.on = map[string]string{}, map[string]bool{}
	for k, v := range f.typed {
		c.typed[k] = v
	}
	for k, v := range f.on {
		c.on[k] = v
	}
	return &c
}

// speed shows bytes per second in short.
func speed(n uint64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fM", float64(n)/(1<<20))
	case n >= 1000:
		return fmt.Sprintf("%.0fK", float64(n)/1024)
	}
	return fmt.Sprintf("%dB", n)
}

// tryNetworks checks every chosen network once with the settings from the window and
// tells how each address answered.
func tryNetworks(c Config) string {
	var out []string
	p := newProber(c)
	for _, n := range c.enabled() {
		out = append(out, n.Interface)
		s := addressing(n)
		if !s.Up {
			out = append(out, "   "+status(&LinkState{Snap: s, Known: true}, c.Language), "")
			continue
		}
		answers := make([]string, len(p.targets))
		done := make(chan int)
		for i, t := range p.targets {
			go func() {
				rtt, err := p.ask(t, n.Interface, s)
				answers[i] = "   " + c.Targets[i] + " - "
				if err == nil {
					answers[i] += T(c.Language, "answered", fmt.Sprintf("%.0f", ms(rtt)))
				} else {
					answers[i] += T(c.Language, "silent")
				}
				done <- i
			}()
		}
		for range p.targets {
			<-done
		}
		out = append(append(out, answers...), "")
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
