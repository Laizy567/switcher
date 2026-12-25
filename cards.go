package main

import (
	"slices"
	"time"
)

// Ethernet and USB networks are taken into use by themselves as soon as they are connected.

const (
	kindEthernet = "ethernet"
	kindWifi     = "wifi"
	kindUSB      = "usb"    // a modem, a phone, a cable adapter
	kindMobile   = "mobile" // the SIM card of a phone
)

// card is one network adapter of the computer.
type card struct {
	name, model string
	kind        string // empty for VPN, virtual and unknown ones
	physical    bool
	ready       bool // connected, with an address and a gateway
}

func (c card) wired() bool { return c.kind == kindEthernet || c.kind == kindUSB }

// listCards is a variable, so tests can plug and unplug invented cards.
var listCards = cards

func kindsOf(all []card) map[string]string {
	kinds := map[string]string{}
	for _, c := range all {
		kinds[c.name] = c.kind
	}
	return kinds
}

// placeFor finds the place in the list for a network that joins by itself. A cable goes
// before Wi-Fi and USB, as in Windows. USB goes last: its traffic may cost money.
func placeFor(kind string, list []Network, kinds map[string]string) int {
	if kind == kindEthernet {
		if i := slices.IndexFunc(list, func(n Network) bool {
			return slices.Contains([]string{kindWifi, kindUSB, kindMobile}, kinds[n.Interface])
		}); i >= 0 {
			return i
		}
	}
	return len(list)
}

// firstNetworks chooses for a user who has not chosen yet: what is connected now.
// Ethernet and USB join by themselves, so they are listed only when there is no Wi-Fi.
func firstNetworks(all []card) (list []Network) {
	for _, kind := range []string{kindWifi, kindEthernet, kindUSB} {
		for _, c := range all {
			if c.kind == kind && c.ready {
				list = append(list, Network{Interface: c.name})
			}
		}
		if len(list) > 0 {
			break
		}
	}
	return list
}

// usbPort stands for all USB ports while there is no modem or phone in any of them:
// only then do they become a network with a name of its own.
const usbPort = "USB"

// discover looks at the Ethernet and USB ports. It returns the networks that have joined.
func (m *Monitor) discover() (joined []card) {
	var ports []LinkState
	all := listCards()
	m.kinds = kindsOf(all)
	if m.Cfg.AutoWired {
		joined, ports = m.join(all), m.emptyPorts(all)
	}
	m.mu.Lock()
	m.Ports = ports
	m.mu.Unlock()
	return joined
}

// emptyPorts lists the ports that give no network now.
func (m *Monitor) emptyPorts(all []card) (list []LinkState) {
	usb := false
	for _, c := range all {
		usb = usb || c.kind == kindUSB
		same := func(n Network) bool { return n.Interface == c.name }
		if c.wired() && !c.ready && !slices.ContainsFunc(m.Cfg.Networks, same) && !slices.ContainsFunc(m.Links, func(l LinkState) bool { return same(l.Net) }) {
			list = append(list, LinkState{Net: Network{Interface: c.name}, Snap: snapshot(c.name), Known: true})
		}
	}
	if !usb {
		list = append(list, LinkState{Net: Network{Interface: usbPort}, Known: true})
	}
	return list
}

// join adds the Ethernet and USB networks that have been connected and forgets the ones
// that have gone. It returns the new ones.
func (m *Monitor) join(all []card) (joined []card) {
	kinds := kindsOf(all)
	m.mu.Lock()
	defer m.mu.Unlock()
	links := slices.Clone(m.Links)
	for i := len(links) - 1; i >= 0; i-- {
		l := &links[i]
		// While the main network is down nothing is forgotten, or its replacement would
		// look like the main one and the command on return would run too early.
		if l.Net.Auto && l.Known && !l.Snap.Up && i != m.Active && l.Net.Interface != m.Pinned && !m.hooked {
			links = slices.Delete(links, i, i+1)
			if m.Active > i {
				m.Active--
			}
		}
	}
	for _, c := range all {
		same := func(n Network) bool { return n.Interface == c.name }
		if !c.wired() || !c.ready || slices.ContainsFunc(m.Cfg.Networks, same) || slices.ContainsFunc(links, func(l LinkState) bool { return same(l.Net) }) {
			continue
		}
		var list []Network
		for _, l := range links {
			list = append(list, l.Net)
		}
		i := placeFor(c.kind, list, kinds)
		links = slices.Insert(links, i, LinkState{Net: Network{Interface: c.name, Auto: true}})
		if m.Active >= i {
			m.Active++
		}
		joined = append(joined, c)
	}
	m.Links = links
	return joined
}

// welcome reports the networks that have just joined.
func (m *Monitor) welcome(joined []card) {
	for _, c := range joined {
		s := snapshot(c.name)
		delRoutes(c.name, s) // left over after a crash
		m.log("INFO", c.name, s, "joined."+c.kind, c.name)
	}
}

// settle is how long a network gets to finish connecting after the system reports a change.
const settle = 300 * time.Millisecond

// wakeUp makes Run check everything now instead of waiting for the next time.
func (m *Monitor) wakeUp() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
