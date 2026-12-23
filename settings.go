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

	{key: "auto_return", tab: tabSwitching, flag: func(c *Config) *bool { return &c.AutoReturn }},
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
}

// line is one row of the list on the left.
type line struct {
	key    string // of the option, or the name of the network
	opt    *option
	ticked bool
	tick   bool // has a tick at all
}

func newForm(c Config, autostart bool, cards []string, models map[string]string) *form {
	f := &form{autostart: autostart, models: models}
	c.Networks = slices.Clone(c.Networks)
	for _, name := range cards {
		if !slices.ContainsFunc(c.Networks, func(n Network) bool { return n.Interface == name }) {
			c.Networks = append(c.Networks, Network{Interface: name, Off: true})
		}
	}
	f.load(c, options)
	return f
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
	var list []option
	for _, o := range options {
		if o.tab == tab && o.key != "language" {
			list = append(list, o)
		}
	}
	f.load(defaultConfig(), list)
}

func (f *form) lines(tab int) (list []line) {
	if tab == tabNetworks {
		for _, n := range f.draft.Networks {
			list = append(list, line{key: n.Interface, ticked: !n.Off, tick: true})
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
	case l.opt == nil && l.key == autostartKey:
		f.autostart = on
	case l.opt == nil:
		if n := f.network(l.key); n != nil {
			n.Off = !on
		}
	case l.opt.flag != nil:
		*l.opt.flag(&f.draft) = on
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
	n[i], n[to] = n[to], n[i]
	return to
}

// finish turns the form into settings, or says what is wrong with them.
func (f *form) finish() (Config, error) {
	c := f.draft
	c.Language = f.typed["language"]
	c.Networks = nil
	for _, n := range f.draft.Networks {
		if n.Gateway = strings.TrimSpace(n.Gateway); !n.Off || n.Gateway != "" {
			c.Networks = append(c.Networks, n)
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
	c.draft.Networks = slices.Clone(f.draft.Networks)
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
			out = append(out, "   "+T(c.Language, "unplugged"), "")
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
