package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func plug(t *testing.T, list ...card) {
	old := listCards
	t.Cleanup(func() { listCards = old })
	listCards = func() []card { return list }
}

func names(m *Monitor) string {
	var list []string
	for _, l := range m.Links {
		list = append(list, l.Net.Interface)
	}
	return strings.Join(list, " ")
}

var (
	wifi  = card{name: "wifi", kind: kindWifi, physical: true, ready: true}
	cable = card{name: "cable", kind: kindEthernet, physical: true, ready: true}
	phone = card{name: "phone", kind: kindUSB, physical: true, ready: true}
	vpn   = card{name: "vpn", physical: true, ready: true}
	empty = card{name: "socket", kind: kindEthernet, physical: true} // nothing is plugged in
)

// Networks come and go while another one is in use.
func TestDiscover(t *testing.T) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "wifi"}}
	m := NewMonitor(c)
	step := func(what, want string, active int, plugged ...card) {
		t.Helper()
		plug(t, plugged...)
		m.discover()
		if got := names(m); got != want || m.Active != active {
			t.Fatalf("%s: %s, active %d; want %s, active %d", what, got, m.Active, want, active)
		}
	}
	step("nothing new", "wifi", -1, wifi, vpn, empty)
	m.Active = 0
	step("a phone", "wifi phone", 0, wifi, phone)
	step("a cable goes first", "cable wifi phone", 1, wifi, phone, cable)
	step("the same again", "cable wifi phone", 1, wifi, phone, cable)
	for i := range m.Links {
		m.Links[i].Known, m.Links[i].Snap.Up = true, true
	}
	step("still connected", "cable wifi phone", 1, wifi)
	m.Links[2].Snap.Up = false
	m.hooked = true
	step("not while the main network is down", "cable wifi phone", 1, wifi)
	m.hooked = false
	m.Pinned = "phone"
	step("not while chosen by hand", "cable wifi phone", 1, wifi)
	m.Pinned = ""
	step("the phone has gone", "cable wifi", 1, wifi)
	m.Links[0].Snap.Up = false
	step("the cable has gone", "wifi", 0, wifi)
	m.Links[0].Snap.Up = false
	step("the user's own network stays", "wifi", 0)

	c.Networks = append(c.Networks, Network{Interface: "cable", Off: true})
	m.configure(c)
	step("the user does not want the cable", "wifi phone", -1, cable, phone)
	c.AutoWired = false
	m.configure(c)
	step("switched off", "wifi", -1, cable, phone)
	c.AutoWired, c.Networks = true, []Network{{Interface: "lan1"}, {Interface: "wifi"}}
	m.configure(c)
	step("the chosen cable stays the main one", "lan1 cable wifi", -1, wifi, cable, card{name: "lan1", kind: kindEthernet})
}

// The ports are shown even when nothing is plugged in.
func TestPorts(t *testing.T) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "wifi"}}
	m := NewMonitor(c)
	step := func(what, want string, plugged ...card) {
		t.Helper()
		plug(t, plugged...)
		m.discover()
		got := ""
		for i := range m.Ports {
			got += m.Ports[i].Net.Interface + " " + status(&m.Ports[i], "en") + ";"
		}
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	step("nothing is plugged in", "socket inactive;USB inactive;", wifi, vpn, empty)
	step("a phone", "socket inactive;", wifi, phone, empty)
	step("a cable and a phone", "", wifi, phone, cable)
	m.Cfg.Networks = append(m.Cfg.Networks, Network{Interface: "socket", Off: true})
	step("the user does not want this port", "USB inactive;", wifi, empty)
	m.Cfg.AutoWired = false
	step("switched off", "", wifi, empty)
}

func TestStatus(t *testing.T) {
	up := Snap{Up: true, Link: true}
	for want, l := range map[string]LinkState{
		"checking...":                {},
		"inactive":                   {Known: true},
		"active (no address)":        {Known: true, Snap: Snap{Link: true}},
		"active (no internet)":       {Known: true, Snap: up},
		"active (ping 10 ms)":        {Known: true, Snap: up, Healthy: true, RTT: 10 * time.Millisecond},
		"active (ping 400 ms, poor)": {Known: true, Snap: up, Healthy: true, Poor: true, RTT: 400 * time.Millisecond},
	} {
		if got := status(&l, "en"); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestFirstNetworks(t *testing.T) {
	for want, all := range map[string][]card{
		"wifi":  {cable, vpn, wifi, phone},
		"cable": {phone, cable, vpn, empty},
		"phone": {phone, empty},
		"":      {vpn, empty},
	} {
		got := ""
		for _, n := range firstNetworks(all) {
			got += n.Interface
		}
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestWiredInForm(t *testing.T) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "wifi"}}
	open := func() *form { return newForm(c, false, []card{phone, wifi, cable}) }
	show := func(f *form) string {
		s := ""
		for _, l := range f.lines(tabNetworks) {
			if l.ticked {
				s += "+"
			}
			s += l.key + " "
		}
		return strings.TrimSpace(s)
	}
	saved := func(f *form) string {
		got, err := f.finish()
		if err != nil {
			return err.Error()
		}
		s := ""
		for _, n := range got.Networks {
			if !n.Off {
				s += "+"
			}
			s += n.Interface + " "
		}
		return strings.TrimSpace(s)
	}
	expect := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	find := func(f *form, tab int, key string) line {
		list := f.lines(tab)
		return list[slices.IndexFunc(list, func(l line) bool { return l.key == key })]
	}

	f := open()
	expect("shown", show(f), "+cable +wifi +phone")
	expect("nothing extra is saved", saved(f), "+wifi")
	f.tick(find(f, tabNetworks, "cable"), false)
	expect("the removed tick is remembered", saved(f), "cable +wifi")
	if got, _ := f.finish(); !slices.Contains(got.Networks, Network{Interface: "cable", Off: true}) {
		t.Errorf("%+v", got.Networks)
	}

	f = newForm(c, false, []card{wifi, cable})
	before := f.clone()
	if list := f.lines(tabNetworks); len(list) != 3 || list[2] != (line{}) || f.move(2, -1) != 2 || f.changed(before) {
		t.Errorf("the line of the empty USB ports: %+v", list)
	}
	if !f.meet([]card{wifi, cable, phone}) || f.meet([]card{wifi, cable, phone}) || !before.meet([]card{phone}) || f.changed(before) {
		t.Error("a phone plugged in while the window is open")
	}
	expect("the phone appears", show(f), "+cable +wifi +phone")

	f = open()
	f.move(1, -1)
	expect("the user's order", show(f), "+wifi +cable +phone")
	expect("the order is saved", saved(f), "+wifi +cable")

	f = open()
	f.setGateway("phone", " ")
	expect("no gateway", saved(f), "+wifi")
	f.setGateway("phone", "10.0.0.1")
	expect("a gateway is saved", saved(f), "+wifi +phone")

	f = open()
	f.tick(find(f, tabSwitching, autoWiredKey), false)
	expect("switched off", show(f), "+wifi cable phone")
	expect("switched off, saved", saved(f), "+wifi")
	f.tick(find(f, tabNetworks, "cable"), true)
	f.tick(find(f, tabSwitching, autoWiredKey), true)
	expect("a chosen one keeps its place", show(f), "+wifi +cable +phone")

	f = open()
	f.tick(find(f, tabNetworks, "wifi"), false)
	expect("the file is never empty", saved(f), "+cable +phone")
	f.tick(find(f, tabSwitching, autoWiredKey), false)
	expect("nothing is left", saved(f), T("ru", "nonets"))
}
