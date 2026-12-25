package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// One Wi-Fi card uses one router at a time. When that router loses the internet or
// disappears, the card is moved to the second one, the third one and so on. Only networks
// that the system already has a password for are used.

const (
	patience   = 4 * time.Second  // the system or the user may be reconnecting right now
	busyTime   = 8 * time.Second  // the same, while the card is visibly connecting
	joinTime   = 15 * time.Second // to connect and to get an address
	wakeTime   = 15 * time.Second // the computer has just woken up or the radio was switched on
	scanTime   = 4 * time.Second  // to look around
	scanAge    = 20 * time.Second
	restMin    = 30 * time.Second // after all routers have been tried in vain
	restMax    = 2 * time.Minute
	quietTime  = time.Minute // of little traffic before the way back
	quietSpeed = 4 << 10     // bytes per second
	homeMax    = time.Hour
	badTime    = 5 * time.Minute // a router that has just failed is tried after the others
	blindTries = 8               // when it is not known which routers are in range
)

// Router is one line of the user's list of routers. The order is the priority.
type Router struct {
	Name string `json:"name"`
	Off  bool   `json:"off,omitempty"`
	Auto bool   `json:"-"` // the user has not decided about it
}

// savedRouter is a network that the system has a password for.
type savedRouter struct {
	name   string
	auto   bool // the system connects to it by itself
	open   bool // without a password: anyone can set up one with the same name
	hidden bool // does not show itself, so it is unknown whether it is in range
}

type radioState int

const (
	radioOff radioState = iota
	radioIdle
	radioBusy
	radioOn
)

// Variables, so tests can invent routers.
var (
	savedRouters  = wifiSaved
	seenRouters   = wifiSeen
	scanRouters   = wifiScan
	currentRouter = wifiNow
	joinRouter    = wifiJoin
)

// arrangeRouters puts the saved networks that the user has not decided about after the
// chosen ones: those in range first, the strongest at the top.
func arrangeRouters(chosen []Router, saved []savedRouter, seen map[string]int) []Router {
	var more []Router
	for _, s := range saved {
		if !slices.ContainsFunc(chosen, func(r Router) bool { return r.Name == s.name }) {
			more = append(more, Router{Name: s.name, Off: !s.auto || s.open, Auto: true})
		}
	}
	slices.SortStableFunc(more, func(a, b Router) int { return cmp.Compare(seen[b.Name], seen[a.Name]) })
	return append(slices.Clone(chosen), more...)
}

// roamer moves one Wi-Fi card between the routers.
type roamer struct {
	name  string // the router in use, as far as known
	state radioState
	mark  string // address and gateway: when they change, the router may be another one
	look  bool   // ask for the router again

	bad     time.Time // no internet since then, zero if there is
	calm    time.Time // the system reconnects by itself, leave it alone until then
	scanned time.Time

	hunting bool     // a round through the routers is on
	left    []string // not tried yet in this round
	asked   string   // the card is on its way there
	askedAt time.Time
	arrived bool // connected there, the internet is being checked
	rest    time.Duration
	restEnd time.Time
	failed  map[string]time.Time // when a router was last found without internet

	home     string // where the card was before the failure
	back     bool   // this round is a try to return there
	homeWait time.Duration
	homeAt   time.Time
	quiet    bool // almost no traffic in the last minute
	since    time.Time
	bytes    uint64
}

// roam is called after every check of the networks.
func (m *Monitor) roam(now time.Time) {
	late := !m.roamed.IsZero() && now.Sub(m.roamed) > time.Duration(m.Cfg.IntervalSec)*time.Second+wakeTime
	m.roamed = now
	for i := range m.Links {
		l := &m.Links[i]
		if m.kinds[l.Net.Interface] != kindWifi {
			continue
		}
		if !m.Cfg.RouterSwitch {
			delete(m.roamers, l.Net.Interface)
			m.showRouter(l, "", false)
			continue
		}
		r := m.roamers[l.Net.Interface]
		if r == nil {
			r = &roamer{look: true, state: radioIdle, calm: now.Add(wakeTime), failed: map[string]time.Time{}}
			m.roamers[l.Net.Interface] = r
		}
		if late {
			r.calm, r.look = now.Add(wakeTime), true
		}
		m.follow(i, l, r, now)
		name := r.name
		if !l.Snap.Link {
			name = ""
		}
		m.showRouter(l, name, r.home != "" && r.home != r.name)
	}
}

// roaming tells whether the routers need attention more often than the settings say.
func (m *Monitor) roaming() bool {
	for _, r := range m.roamers {
		if r.hunting || r.asked != "" || !r.bad.IsZero() {
			return true
		}
	}
	return false
}

func (m *Monitor) showRouter(l *LinkState, name string, away bool) {
	m.mu.Lock()
	l.Router, l.Away = name, away
	m.mu.Unlock()
}

// afresh forgets the checks of the previous router. The first answer through the new one
// is enough to trust it.
func (m *Monitor) afresh(l *LinkState, healthy bool) {
	m.mu.Lock()
	l.fails, l.oks, l.last, l.Poor, l.fresh, l.Healthy = 0, 0, nil, false, true, healthy
	m.mu.Unlock()
}

func (m *Monitor) follow(i int, l *LinkState, r *roamer, now time.Time) {
	if !l.Known {
		return
	}
	if mark := fmt.Sprint(l.Snap.Link, l.Snap.IP, l.Snap.GW); mark != r.mark {
		r.mark, r.look = mark, true
	}
	// While a better network works, this one is not needed.
	spare := r.asked == "" && slices.ContainsFunc(m.Links[:i], func(o LinkState) bool { return o.Healthy })
	if r.look || r.asked != "" || !l.Healthy && !spare {
		m.recognize(l, r, now)
	}
	// The system may know only the router in use. Look around at the first failed check, so
	// that the others are known when they are needed.
	if l.fails > 0 && r.asked == "" && !r.hunting && !spare && r.state != radioOff && now.Sub(r.scanned) > scanAge {
		r.scan(l.Net.Interface, now)
	}
	if l.Healthy && (r.asked == "" || r.there(now)) {
		m.settled(i, l, r, now)
		return
	}
	if spare || r.state == radioOff { // nothing can be done until the user switches the radio on
		r.stop()
		r.bad = time.Time{}
		return
	}
	if r.bad.IsZero() {
		r.bad = now
	}
	if r.asked == "" && !r.hunting {
		since := now.Sub(r.bad)
		switch {
		case !l.Snap.Up && now.Before(r.calm):
			return
		case !l.Snap.Up && r.state != radioIdle && since < busyTime, !l.Snap.Up && since < patience:
			return
		case l.Snap.Up && l.fails < m.Cfg.FailCount:
			return
		}
	}
	if r.asked != "" && !m.failed(l, r, now) {
		return
	}
	m.tryNext(l, r, now)
}

// recognize finds out what the card is doing and which router it uses.
func (m *Monitor) recognize(l *LinkState, r *roamer, now time.Time) {
	name, state := currentRouter(l.Net.Interface)
	if r.state == radioOff && state != radioOff {
		r.calm = now.Add(wakeTime)
	}
	r.look, r.state = false, state
	if name == "" || name == r.name {
		return
	}
	first := r.name == ""
	r.name = name
	switch {
	case name == r.asked:
	case r.hunting: // the system was faster than we
		r.asked, r.askedAt, r.arrived = name, now, false
	default: // the user or the system has chosen it: that is where the card belongs now
		r.home, r.asked = "", ""
	}
	if !first {
		m.afresh(l, l.Healthy && r.asked == "")
	}
}

// there tells whether the card has come where it was sent.
func (r *roamer) there(now time.Time) bool {
	if r.state != radioOn {
		return false
	}
	return r.name == r.asked || r.name == "" && now.Sub(r.askedAt) > 2*time.Second
}

func (r *roamer) stop() { r.hunting, r.back, r.left, r.asked, r.rest = false, false, nil, "", 0 }

// settled is called while there is internet.
func (m *Monitor) settled(i int, l *LinkState, r *roamer, now time.Time) {
	card := l.Net.Interface
	wait := time.Duration(m.Cfg.RouterReturnMin) * time.Minute
	if r.hunting {
		name := cmp.Or(r.name, r.asked)
		switch {
		case name == r.home && r.back:
			m.log("SWITCH", card, l.Snap, "router.back", name)
			r.home = ""
		case name == r.home:
			r.home = "" // it has recovered during the round
		case r.back:
			r.homeWait = min(max(r.homeWait, wait)*2, max(homeMax, wait))
			m.log("INFO", card, l.Snap, "router.stay", name)
		default:
			r.homeWait = wait
			m.log("SWITCH", card, l.Snap, "torouter", name)
		}
		r.homeAt = now.Add(r.homeWait)
	}
	r.stop()
	r.bad, r.restEnd, r.calm = time.Time{}, time.Time{}, time.Time{}
	delete(r.failed, r.name)
	idle := r.listen(l, now)
	if r.home == r.name || slices.Contains(m.Cfg.Routers, Router{Name: r.home, Off: true}) {
		r.home = ""
	}
	if r.home == "" || r.name == "" || !m.Cfg.AutoReturn || wait == 0 || now.Before(r.homeAt) || i == m.Active && !idle {
		return
	}
	// The way back breaks the connection for a moment, so first make sure that there is
	// somewhere to return.
	if age := now.Sub(r.scanned); age > scanAge {
		r.scan(card, now)
		return
	} else if age < scanTime {
		return
	}
	if seen, err := seenRouters(card); err == nil && seen[r.home] == 0 {
		r.homeAt = now.Add(time.Minute)
		return
	}
	r.hunting, r.back, r.left = true, true, []string{r.name}
	m.sendTo(l, r, r.home, now)
}

// listen tells whether the network is almost unused: then a short break bothers nobody.
func (r *roamer) listen(l *LinkState, now time.Time) bool {
	total, sec := l.rx+l.tx, now.Sub(r.since).Seconds()
	if l.counted.IsZero() || r.since.IsZero() || total < r.bytes {
		r.quiet, r.since, r.bytes = false, now, total
		return false
	}
	little := float64(total-r.bytes) < quietSpeed*max(sec, 5)
	if sec >= quietTime.Seconds() {
		r.quiet, r.since, r.bytes = little, now, total
	}
	return r.quiet && little
}

func (r *roamer) scan(card string, now time.Time) {
	scanRouters(card)
	r.scanned = now
}

// failed tells whether the router that the card was sent to does not help. While it is
// not clear yet, the answer is no.
func (m *Monitor) failed(l *LinkState, r *roamer, now time.Time) bool {
	took, why := now.Sub(r.askedAt), "@r.nojoin"
	switch {
	case r.there(now) && l.Snap.Up:
		if !r.arrived { // the checks before that say nothing about this router
			r.arrived = true
			m.afresh(l, false)
			return false
		}
		if l.fails < min(2, m.Cfg.FailCount) {
			return false
		}
		why = "@r.lost"
	case r.there(now), r.state == radioBusy:
		if took < joinTime {
			return false
		}
	case took < patience:
		return false
	}
	if r.hunting {
		m.log("INFO", l.Net.Interface, l.Snap, "router.no", r.asked, why)
	}
	r.failed[r.asked] = now
	r.asked = ""
	return true
}

// tryNext sends the card to the next router, or begins a new round.
func (m *Monitor) tryNext(l *LinkState, r *roamer, now time.Time) {
	card := l.Net.Interface
	if !r.hunting {
		if now.Before(r.restEnd) {
			return
		}
		if now.Sub(r.scanned) > scanAge {
			r.scan(card, now)
		}
		if _, blind := seenRouters(card); blind == nil && now.Sub(r.scanned) < scanTime {
			return
		}
		if r.name != "" {
			r.failed[r.name] = now
		}
		if r.left = m.others(l, r, now); len(r.left) == 0 {
			r.restEnd = now.Add(restMin)
			return
		}
		r.hunting = true
		if r.home == "" {
			r.home = r.name
		}
	}
	if len(r.left) > 0 {
		next := r.left[0]
		r.left = r.left[1:]
		m.sendTo(l, r, next, now)
		return
	}
	back, rest := r.back, min(max(r.rest*2, restMin), restMax)
	r.stop()
	if back {
		return // neither the old nor the new one works any more: now try all of them
	}
	r.rest, r.restEnd = rest, now.Add(rest)
	m.log("INFO", card, l.Snap, "router.none", fmt.Sprint(int(rest.Seconds())))
	// Wait where the internet is the most likely to come back.
	if seen, err := seenRouters(card); r.home != "" && r.home != r.name && (err != nil || seen[r.home] > 0) {
		m.sendTo(l, r, r.home, now)
	}
}

// others lists the routers worth trying now.
func (m *Monitor) others(l *LinkState, r *roamer, now time.Time) (list []string) {
	card := l.Net.Interface
	saved, _ := savedRouters(card)
	seen, blind := seenRouters(card)
	for _, x := range arrangeRouters(m.Cfg.Routers, saved, seen) {
		i := slices.IndexFunc(saved, func(s savedRouter) bool { return s.name == x.Name })
		switch {
		case x.Off, i < 0, x.Name == r.name:
		case blind == nil && seen[x.Name] == 0 && !saved[i].hidden:
		case slices.ContainsFunc(m.Links, func(o LinkState) bool { return o.Net.Interface != card && o.Router == x.Name }):
		default:
			list = append(list, x.Name)
		}
	}
	late := func(name string) int {
		if at, ok := r.failed[name]; ok && now.Sub(at) < badTime {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b string) int { return late(a) - late(b) })
	if blind != nil {
		list = list[:min(len(list), blindTries)]
	}
	if len(list) > 0 && !l.Snap.Link && r.name != "" {
		list = append(list, r.name) // it has disappeared, but may be back by then
	}
	return list
}

func (m *Monitor) sendTo(l *LinkState, r *roamer, name string, now time.Time) {
	card := l.Net.Interface
	if r.hunting {
		m.log("INFO", card, l.Snap, "router.try", name)
	}
	r.asked, r.askedAt, r.arrived = name, now, false
	m.afresh(l, false)
	if err := joinRouter(card, name); err != nil {
		r.askedAt = now.Add(-joinTime) // no need to wait
		if m.Cfg.LogLevel == "debug" {
			m.write(m.Cfg, now, &Event{Kind: "CHECK", Iface: card, Snap: l.Snap}, "router "+name+": "+err.Error())
		}
	}
}
