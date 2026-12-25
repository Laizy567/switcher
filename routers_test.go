package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// air is an invented world: routers that can lose power or the internet, and one Wi-Fi
// card that needs time to connect. The clock is invented too.
type air struct {
	t        *testing.T
	m        *Monitor
	now      time.Time
	saved    []savedRouter
	power    map[string]bool // in range
	internet map[string]bool
	radio    bool
	on       string    // connected to
	going    string    // connecting to
	ready    time.Time // when it will be connected
	joins    []string
	blind    bool // the system does not tell what is in range
	spare    bool // the second network of the computer works
	load     uint64
	forgets  bool      // only a fresh scan shows more than the router in use
	scanned  time.Time // the last one
}

const joinDelay = 2 * time.Second

func newAir(t *testing.T, chosen []Router, names ...string) *air {
	c := defaultConfig()
	c.Networks, c.Routers = []Network{{Interface: "wifi"}, {Interface: "modem"}}, chosen
	a := &air{t: t, now: time.Unix(1e9, 0), power: map[string]bool{}, internet: map[string]bool{}, radio: true}
	for _, n := range names {
		a.saved = append(a.saved, savedRouter{name: n, auto: true})
		a.power[n], a.internet[n] = true, true
	}
	a.on = names[0]
	a.m = NewMonitor(c)
	a.m.Dir = t.TempDir()
	a.m.Active = 0
	a.m.kinds = map[string]string{"wifi": kindWifi, "modem": kindUSB}
	s, e, f, n, j := savedRouters, seenRouters, scanRouters, currentRouter, joinRouter
	t.Cleanup(func() { savedRouters, seenRouters, scanRouters, currentRouter, joinRouter = s, e, f, n, j })
	savedRouters = func(string) ([]savedRouter, error) { return a.saved, nil }
	seenRouters = func(string) (map[string]int, error) {
		if a.blind {
			return nil, errors.New("access denied")
		}
		seen := map[string]int{}
		for i, r := range a.saved {
			if a.forgets && r.name != a.on && a.now.Sub(a.scanned).Seconds() < 3 {
				continue // still looking
			}
			if a.forgets && r.name != a.on && a.now.Sub(a.scanned) > time.Minute {
				continue
			}
			if a.power[r.name] && !r.hidden {
				seen[r.name] = 90 - i
			}
		}
		return seen, nil
	}
	scanRouters = func(string) { a.scanned = a.now }
	currentRouter = func(string) (string, radioState) {
		switch {
		case !a.radio:
			return "", radioOff
		case a.going != "":
			return "", radioBusy
		case a.on == "":
			return "", radioIdle
		case a.blind:
			return "", radioOn
		}
		return a.on, radioOn
	}
	joinRouter = func(_, name string) error {
		a.joins = append(a.joins, name)
		a.on, a.going, a.ready = "", name, a.now.Add(joinDelay)
		return nil
	}
	return a
}

// run lets the time pass, one check a second.
func (a *air) run(d time.Duration) {
	for end := a.now.Add(d); a.now.Before(end); {
		a.now = a.now.Add(time.Second)
		if !a.radio || a.on != "" && !a.power[a.on] {
			a.on = ""
		}
		if a.going != "" && !a.now.Before(a.ready) {
			if a.power[a.going] {
				a.on = a.going
			}
			a.going = ""
		}
		var s Snap
		if a.on != "" {
			// All routers give the same address: that alone must not confuse the program.
			s = Snap{Up: true, Link: true, IP: "192.168.1.5", GW: "192.168.1.1", Index: 3}
		}
		l, spare := &a.m.Links[0], &a.m.Links[1]
		l.rx, l.counted = l.rx+a.load, a.now
		a.m.judge(l, s, checkup{a.internet[a.on], 10 * time.Millisecond, []bool{a.internet[a.on]}})
		a.m.judge(spare, Snap{Up: a.spare, Link: a.spare}, checkup{a.spare, time.Millisecond, []bool{a.spare}})
		if a.m.Active = 0; !l.Healthy && spare.Healthy {
			a.m.Active = 1
		}
		a.m.roam(a.now)
	}
}

func (a *air) expect(what, on string, joins ...string) {
	a.t.Helper()
	if a.on != on || !slices.Equal(a.joins, joins) || on != "" && a.internet[on] && !a.m.Links[0].Healthy {
		a.t.Fatalf("%s: on %q after %q, want %q after %q\n%s", what, a.on, a.joins, on, joins, a.log())
	}
	a.joins = nil
}

func (a *air) log() (text string) {
	for _, r := range a.m.Rows {
		text += eventInfo(r.Event, "en") + "\n"
	}
	return text
}

func TestRouterLosesInternet(t *testing.T) {
	a := newAir(t, nil, "one", "two", "three")
	a.run(20 * time.Second)
	a.expect("all is well", "one")
	a.internet["one"] = false
	a.run(8 * time.Second)
	a.expect("the second router", "two", "two")
	if l := a.m.Links[0]; l.Router != "two" || !l.Away {
		t.Errorf("shown: %q %v", l.Router, l.Away)
	}
	a.internet["two"] = false
	a.run(8 * time.Second)
	a.expect("the third router, not the first one that has just failed", "three", "three")
	if s := a.log(); strings.Count(s, "SWITCHED TO ANOTHER ROUTER: two") != 1 || strings.Count(s, "SWITCHED TO ANOTHER ROUTER: three") != 1 {
		t.Error(s)
	}
	a.internet["three"], a.internet["one"] = false, true
	a.run(25 * time.Second)
	if a.on != "one" || a.m.Links[0].Away || !a.m.Links[0].Healthy {
		t.Errorf("on %q after %q\n%s", a.on, a.joins, a.log())
	}
}

// Windows often remembers only the router in use, and hidden ones are never seen.
func TestRouterForgotten(t *testing.T) {
	a := newAir(t, nil, "one", "hidden", "two", "three")
	a.saved[1].hidden, a.power["hidden"], a.forgets = true, false, true
	a.run(5 * time.Minute)
	if !a.scanned.IsZero() {
		t.Error("no need to look around while all is well")
	}
	a.internet["one"] = false
	a.run(9 * time.Second)
	a.expect("the one in range, not the hidden one", "two", "two")
	a.run(2 * time.Minute)
	a.power["two"] = false
	a.run(10 * time.Second)
	a.expect("the next one in range", "three", "three")
}

func TestRouterLosesPower(t *testing.T) {
	a := newAir(t, nil, "one", "two")
	a.run(5 * time.Second)
	a.power["one"] = false
	a.run(9 * time.Second)
	a.expect("the second router", "two", "two")
	// Both have gone, then the first one comes back.
	a.power["two"] = false
	a.run(3 * time.Minute)
	if a.on != "" {
		t.Fatal(a.on)
	}
	a.power["one"] = true
	a.run(restMax + 10*time.Second)
	if a.on != "one" || !a.m.Links[0].Healthy || a.m.Links[0].Away {
		t.Fatalf("on %q\n%s", a.on, a.log())
	}
}

// The user's list decides about the order, and what has no tick is never used.
func TestRouterOrder(t *testing.T) {
	a := newAir(t, []Router{{Name: "one"}, {Name: "bad", Off: true}, {Name: "gone"}, {Name: "far"}, {Name: "last"}, {Name: "good"}}, "one", "good", "bad", "last", "far")
	a.power["far"] = false
	a.run(5 * time.Second)
	a.internet["one"], a.internet["last"] = false, false
	a.run(20 * time.Second)
	a.expect("the user's order", "good", "last", "good")

	saved := []savedRouter{{name: "a", auto: true}, {name: "cafe", auto: true, open: true}, {name: "manual"}, {name: "near", auto: true}, {name: "b", auto: true}}
	list := arrangeRouters([]Router{{Name: "b"}}, saved, map[string]int{"near": 50, "manual": 90})
	got := ""
	for _, r := range list {
		got += fmt.Sprint(r.Name, " ", !r.Off, " ", r.Auto, ";")
	}
	if want := "b true false;manual false true;near true true;a true true;cafe false true;"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The way back must not disturb anybody and must not repeat too often.
func TestRouterReturn(t *testing.T) {
	a := newAir(t, nil, "one", "two")
	a.run(5 * time.Second)
	a.internet["one"] = false
	a.run(10 * time.Second)
	a.expect("away", "two", "two")
	a.load = 100 << 10 // somebody watches a film
	a.run(30 * time.Minute)
	a.expect("not during a film", "two")
	a.load = 500
	a.run(3 * time.Minute)
	a.expect("still no internet there", "two", "one", "two")
	a.run(15 * time.Minute)
	a.expect("too early for another try", "two")
	a.internet["one"] = true
	a.run(10 * time.Minute)
	a.expect("home again", "one", "one")
	if s := a.log(); strings.Count(s, "Back on the previous router: one") != 1 || strings.Count(s, "staying on two") != 1 || a.m.Links[0].Away {
		t.Error(s)
	}
	a.run(3 * time.Hour)
	a.expect("no more moves", "one")

	a.power["one"] = false
	a.run(15 * time.Second)
	a.expect("away again", "two", "two")
	a.run(time.Hour)
	a.expect("no tries while it is not in range", "two")
	a.m.Cfg.RouterReturnMin = 0
	a.power["one"] = true
	a.run(3 * time.Hour)
	a.expect("the user does not want to return", "two")
}

// What the user does by hand must win.
func TestRouterByHand(t *testing.T) {
	a := newAir(t, nil, "one", "two", "three")
	a.run(5 * time.Second)
	a.on = ""
	a.run(2 * time.Second) // the user has clicked another network in Windows
	a.on = "three"
	a.run(3 * time.Hour)
	a.expect("the user's choice stays", "three")
	a.radio = false
	a.run(10 * time.Minute)
	a.expect("the radio is off", "")
	a.radio = true
	a.run(5 * time.Second)
	a.on = "one" // the system reconnects by itself
	a.run(time.Minute)
	a.expect("nothing to do", "one")
	a.on = ""
	a.now = a.now.Add(5 * time.Hour) // the computer has slept
	a.run(8 * time.Second)
	a.on = "one"
	a.run(time.Minute)
	a.expect("after sleep", "one")
	a.m.Cfg.RouterSwitch = false
	a.internet["one"] = false
	a.run(10 * time.Minute)
	a.expect("switched off in the settings", "one")
	if a.m.Links[0].Router != "" || a.m.roaming() {
		t.Error("the routers are still watched")
	}
}

func TestRouterUnknownRange(t *testing.T) {
	a := newAir(t, nil, "one", "two", "three")
	a.blind = true
	a.power["two"] = false
	a.run(5 * time.Second)
	a.internet["one"] = false
	a.run(40 * time.Second)
	if a.on != "three" || !a.m.Links[0].Healthy {
		t.Fatalf("on %q after %q\n%s", a.on, a.joins, a.log())
	}
	a.joins = nil
	a.run(5 * time.Minute)
	a.expect("no more moves", "three")
}

// With a better network in use the Wi-Fi is left alone, with a worse one it is not.
func TestRouterBesideOthers(t *testing.T) {
	a := newAir(t, nil, "one", "two")
	a.spare = true
	a.run(5 * time.Second)
	a.internet["one"] = false
	a.run(10 * time.Second)
	a.expect("the modem works meanwhile", "two", "two")

	a = newAir(t, nil, "one", "two")
	a.spare = true
	a.m.Links[0].Net.Interface, a.m.Links[1].Net.Interface = "modem", "wifi"
	a.run(10 * time.Second) // Links[0] is the one that a.on stands for: now it is the modem
	a.on = ""
	a.run(5 * time.Minute)
	a.expect("only the modem's trouble", "")
}

// One dead router and nowhere to go: no endless attempts.
func TestRouterAlone(t *testing.T) {
	a := newAir(t, nil, "one")
	a.run(5 * time.Second)
	a.internet["one"] = false
	a.run(time.Hour)
	a.expect("nowhere to go", "one")
	if n := len(a.m.Rows); n > 5 {
		t.Errorf("%d events\n%s", n, a.log())
	}
	a.saved = append(a.saved, savedRouter{name: "new", auto: true})
	a.power["new"], a.internet["new"] = true, true
	a.run(time.Minute)
	a.expect("a new one", "new", "new")

	a = newAir(t, nil, "one", "two", "three")
	a.run(5 * time.Second)
	for n := range a.internet {
		a.internet[n] = false
	}
	a.run(time.Hour)
	if n := len(a.joins); n < 30 || n > 130 {
		t.Errorf("%d attempts in an hour", n)
	}
	if a.on != "one" && a.going != "one" {
		t.Logf("waits on %q", a.on)
	}
	a.internet["two"] = true
	a.run(restMax + 30*time.Second)
	if a.on != "two" {
		t.Errorf("on %q\n%s", a.on, a.log())
	}
}

func TestRouterForm(t *testing.T) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "wifi"}}
	f := newForm(c, false, []card{wifi})
	saved := []savedRouter{{name: "a", auto: true}, {name: "wifi", auto: true}, {name: "open", auto: true, open: true}}
	if !f.meetRouters(saved, nil) || f.meetRouters(saved, map[string]int{"wifi": 9}) || !f.enough() {
		t.Fatal("meet")
	}
	before := f.clone()
	if got, err := f.finish(); err != nil || got.Routers != nil {
		t.Fatal("an untouched list must not get into the file:", got.Routers, err)
	}
	// A router may have the same name as the network card.
	list := f.lines(tabRouters)
	if len(list) != 3 || !list[1].router || list[1].key != "wifi" || !list[1].ticked || list[2].ticked {
		t.Fatalf("%+v", list)
	}
	f.tick(list[1], false)
	if !f.used(f.draft.Networks[0]) || f.enough() || !f.changed(before) {
		t.Error("the tick went to the wrong place")
	}
	f.tick(f.lines(tabRouters)[1], true)
	if f.moveRouter(1, -1) != 0 || f.moveRouter(0, -1) != 0 || f.moveRouter(2, 1) != 2 {
		t.Error("move")
	}
	got, err := f.finish()
	if err != nil || !slices.Equal(got.Routers, []Router{{Name: "wifi"}, {Name: "a"}, {Name: "open", Off: true}}) {
		t.Errorf("%+v %v", got.Routers, err)
	}
	f = newForm(got, false, []card{wifi})
	f.meetRouters(append(saved, savedRouter{name: "new", auto: true}), nil)
	if l := f.lines(tabRouters); len(l) != 4 || l[0].key != "wifi" || l[3].key != "new" || !l[3].ticked {
		t.Errorf("%+v", l)
	}
	f.reset(tabRouters)
	if got, _ := f.finish(); got.Routers != nil {
		t.Errorf("reset: %+v", got.Routers)
	}
	got.Routers = append(got.Routers, Router{Name: "a"})
	if got.validate() == nil {
		t.Error("a router listed twice must be rejected")
	}
}
