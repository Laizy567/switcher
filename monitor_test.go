package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChoose(t *testing.T) {
	up := Snap{Up: true}
	good := LinkState{Snap: up, Healthy: true, oks: 1}
	weak := LinkState{Snap: up, Healthy: true, Poor: true, oks: 1}
	fresh := LinkState{Snap: up, oks: 1} // answers, but is not trusted yet
	dead := LinkState{Snap: up}
	off := LinkState{}
	for i, c := range []struct {
		links          []LinkState
		active, pinned int
		ret, hold      bool
		want           int
	}{
		{[]LinkState{good, good}, -1, -1, true, false, 0},
		{[]LinkState{dead, good}, -1, -1, true, false, 1},
		{[]LinkState{off, off}, -1, -1, true, false, 0},
		{[]LinkState{dead, off, good}, 0, -1, true, false, 2},
		{[]LinkState{dead, fresh}, 0, -1, true, false, 1},
		{[]LinkState{dead, dead}, 0, -1, true, false, 0},  // nowhere to go
		{[]LinkState{off, dead}, 0, -1, true, false, 1},   // at least the cable is in
		{[]LinkState{good, good}, 1, -1, true, false, 0},  // return
		{[]LinkState{good, good}, 1, -1, false, false, 1}, // the user does not want to return
		{[]LinkState{good, dead}, 1, -1, false, false, 0}, // but the backup has died
		{[]LinkState{good, good}, 1, -1, true, true, 1},   // too soon
		{[]LinkState{good, dead}, 1, -1, true, true, 0},   // a loss does not wait
		{[]LinkState{fresh, good}, 1, -1, true, false, 1}, // not trusted yet
		{[]LinkState{weak, good}, 0, -1, true, false, 1},
		{[]LinkState{weak, good}, 0, -1, true, true, 0},
		{[]LinkState{weak, weak}, 0, -1, true, false, 0}, // no better
		{[]LinkState{weak, weak}, 1, -1, true, false, 1},
		{[]LinkState{weak, dead}, 1, -1, true, false, 0},
		{[]LinkState{good, dead}, 0, 1, true, false, 1}, // by hand
		{[]LinkState{good, off}, 0, 1, true, false, 0},  // by hand, but unplugged
	} {
		if got := choose(c.links, c.active, c.pinned, c.ret, c.hold); got != c.want {
			t.Errorf("case %d: got %d, want %d", i, got, c.want)
		}
	}
}

func TestQuality(t *testing.T) {
	ms := time.Millisecond
	list := []checkup{
		{true, 10 * ms, []bool{true, true, false}},
		{true, 30 * ms, []bool{true, false, false}},
		{false, 0, []bool{false, false, false}},
		{true, 20 * ms, []bool{true, true, false}},
	}
	// The third target never answered, so 3 of 8 are lost.
	if l, j, loss := quality(list); l != 20*ms || j != 15*ms || loss != 38 {
		t.Fatal(l, j, loss)
	}
	if l, j, loss := quality(nil); l != 0 || j != 0 || loss != 0 {
		t.Fatal(l, j, loss)
	}
}

// A network over the limit becomes poor, and leaves this state only when clearly better.
func TestPoor(t *testing.T) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "a"}, {Interface: "b"}}
	c.MaxLatencyMs, c.QualityWindow = 100, 5
	m := NewMonitor(c)
	m.Dir = t.TempDir()
	l := &m.Links[0]
	feed := func(rtt time.Duration) bool {
		for range 5 {
			m.judge(l, Snap{Up: true, IP: "10.0.0.2", GW: "10.0.0.1"}, checkup{true, rtt * time.Millisecond, []bool{true}})
		}
		return l.Poor
	}
	for i, c := range []struct {
		rtt  time.Duration
		poor bool
	}{{50, false}, {101, true}, {90, true}, {79, false}, {99, false}} {
		if feed(c.rtt) != c.poor {
			t.Errorf("step %d: %d ms, poor %v", i, c.rtt, l.Poor)
		}
	}
	text := ""
	for _, r := range m.Rows {
		text += eventInfo(r.Event, "en") + "\n"
	}
	if strings.Count(text, "Poor connection: latency 101 ms") != 1 || strings.Count(text, "Good connection again") != 1 {
		t.Error(text)
	}
}

func TestTargets(t *testing.T) {
	for s, want := range map[string]target{
		"1.1.1.1:443":           {"tcp", "1.1.1.1", "443", "/"},
		"ping://ya.ru":          {"ping", "ya.ru", "", "/"},
		"dns://8.8.8.8":         {"dns", "8.8.8.8", "53", "example.com"},
		"dns://8.8.8.8/ya.ru":   {"dns", "8.8.8.8", "53", "ya.ru"},
		"http://a.b/c/d?e=1":    {"http", "a.b", "80", "/c/d?e=1"},
		"HTTPS://a.b:8443":      {"https", "a.b", "8443", "/"},
		" http://1.2.3.4:81/x ": {"http", "1.2.3.4", "81", "/x"},
	} {
		if got, err := parseTarget(s); err != nil || got != want {
			t.Errorf("%q: %+v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "1.1.1.1", "1.1.1.1:99999", "ftp://a", "ping://", "http:///x", "http://a b/", "http://u@a/", "http://a/\r\nX: 1", ":53"} {
		if g, err := parseTarget(s); err == nil {
			t.Errorf("%q must be rejected, got %+v", s, g)
		}
	}
}

// The sign-in page of a public Wi-Fi must not count as the internet.
func TestSignInPage(t *testing.T) {
	for _, c := range []struct {
		path, answer string
		ok           bool
	}{
		{"/", "HTTP/1.1 200 OK", true}, {"/", "HTTP/1.0 301 Moved", true}, {"/", "HTTP/1.1 302 Found", false},
		{"/generate_204", "HTTP/1.1 204 No Content", true}, {"/generate_204", "HTTP/1.1 200 OK", false},
		{"/", "HTTP/1.1 511 Login", false}, {"/", "hello", false},
	} {
		a, b := net.Pipe()
		go func() {
			bufio.NewReader(b).ReadString('\n')
			go io.Copy(io.Discard, b)
			b.Write([]byte(c.answer + "\r\n\r\n"))
			b.Close()
		}()
		if err := get(a, target{host: "x", path: c.path}); (err == nil) != c.ok {
			t.Errorf("%s %s: %v", c.path, c.answer, err)
		}
		a.Close()
	}
}

func TestDNSAnswer(t *testing.T) {
	good := join([]byte{0, 1, 0x81, 0x80, 0, 1, 0, 2, 0, 0, 0, 0}, []byte("\x01a\x02bc\x00"), be16(1), be16(1),
		[]byte{0xc0, 12, 0, 5, 0, 1, 0, 0, 0, 60, 0, 2, 0xc0, 14}, []byte{0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 9, 8, 7, 6})
	if ip, err := dnsAnswer(good); ip != "9.8.7.6" || err != nil {
		t.Fatal(ip, err)
	}
	for n := 12; n < len(good); n++ {
		if ip, _ := dnsAnswer(good[:n]); ip != "" {
			t.Errorf("cut at %d gives %q", n, ip)
		}
	}
}

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "switcher.json")
	load := func(s string) (Config, error) {
		os.WriteFile(path, []byte(s), 0o600)
		return loadConfig(path)
	}
	// The file of version 1, saved by Notepad.
	c, err := load("\ufeff" + `{"primary":{"interface":"Беспроводная сеть"},"backup":{"interface":"Ethernet","gateway":"10.0.0.1"},"fail_count":5}`)
	if err != nil || len(c.Networks) != 2 || c.Networks[0].Interface != "Беспроводная сеть" || c.Networks[1].Gateway != "10.0.0.1" || c.FailCount != 5 || !c.Notify {
		t.Fatalf("%+v %v", c, err)
	}
	if err := saveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "primary") || strings.Contains(string(b), "backup") {
		t.Errorf("old names are left:\n%s", b)
	}
	if again, err := loadConfig(path); err != nil || again.Networks[1] != c.Networks[1] || again.FailCount != 5 {
		t.Fatalf("%+v %v", again, err)
	}
	if _, err := load(`{}`); err != errNoNetworks {
		t.Error(err)
	}
	for _, s := range []string{`"targets":["x"]`, `"targets":[]`, `"fail_count":0`, `"log_level":"all"`, `"dns_servers":["a"]`, `"log_file":""`,
		`"networks":[{"interface":"a"},{"interface":"a"}]`, `"networks":[{"interface":"a","gateway":"b"}]`} {
		if _, err := load(`{"networks":[{"interface":"a"}],` + s + `}`); err == nil {
			t.Errorf("%s must be rejected", s)
		}
	}
	// The example that goes with the program must work.
	if _, err := loadConfig("config.example.json"); err != nil {
		t.Error(err)
	}
}

func TestForm(t *testing.T) {
	c := defaultConfig()
	c.Networks = []Network{{Interface: "wifi"}, {Interface: "gone"}}
	f := newForm(c, false, []card{{name: "cable", physical: true}, {name: "wifi", kind: kindWifi, physical: true}, {name: "virtual"}})
	saved := f.clone()
	if f.changed(saved) || len(f.lines(tabNetworks)) != 4 { // the last one is for the USB ports
		t.Fatal("a new form is not clean")
	}
	same, err := f.finish()
	if err != nil {
		t.Fatal(err)
	}
	if a, b := asJSON(same), asJSON(c); a != b {
		t.Fatalf("saving without changes changes the settings:\n%s\n%s", a, b)
	}
	find := func(tab int, key string) line {
		for _, l := range f.lines(tab) {
			if l.key == key {
				return l
			}
		}
		t.Fatalf("no line %s", key)
		return line{}
	}
	f.tick(find(tabNetworks, "cable"), true)
	f.tick(find(tabNetworks, "gone"), false)
	if f.move(2, -1) != 1 || f.move(1, -1) != 0 || f.move(0, -1) != 0 || f.move(2, 1) != 2 {
		t.Error("move")
	}
	l := find(tabSwitching, "max_latency_ms")
	if l.ticked || !l.tick || f.value(l, "en") != "off" {
		t.Error("a limit must be off at first")
	}
	f.tick(l, true)
	if f.value(find(tabSwitching, "max_latency_ms"), "en") != "300 ms" {
		t.Error("a limit must offer a value when switched on")
	}
	f.typed["targets"] = "ping://1.1.1.1,  8.8.8.8:53 "
	f.typed["log_format"] = "json"
	f.tick(find(tabProgram, "notify"), false)
	f.tick(find(tabProgram, "log_max_kb"), false)
	if !f.changed(saved) {
		t.Error("the changes are not noticed")
	}
	got, err := f.finish()
	if err != nil {
		t.Fatal(err)
	}
	if got.Networks[0].Interface != "cable" || len(got.Networks) != 2 || got.MaxLatencyMs != 300 || got.Notify || got.LogMaxKB != 0 ||
		strings.Join(got.Targets, "|") != "ping://1.1.1.1|8.8.8.8:53" || got.LogFormat != "json" {
		t.Errorf("%+v", got)
	}
	for key, v := range map[string]string{"interval_sec": "abc", "timeout_ms": "5", "targets": "nothing", "max_latency_ms": "0", "log_file": " "} {
		old := f.typed[key]
		f.typed[key] = v
		if _, err := f.finish(); err == nil || err.(*problem).key != key {
			t.Errorf("%s = %q: %v", key, v, err)
		}
		f.typed[key] = old
	}
	f.reset(tabChecks)
	if got, _ := f.finish(); len(got.Targets) != 3 || got.LogFormat != "json" {
		t.Errorf("reset: %+v", got)
	}
	for _, l := range f.lines(tabNetworks) {
		f.tick(l, false)
	}
	if _, err := f.finish(); err == nil {
		t.Error("no networks must be an error")
	}
}

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// Every setting must have its texts in both languages, and every text the same places
// for values.
func TestTexts(t *testing.T) {
	for i := range options {
		for _, key := range []string{"o." + options[i].key, "h." + options[i].key} {
			if texts[key][0] == "" {
				t.Errorf("no text %s", key)
			}
		}
		for _, c := range options[i].choice {
			if texts["c."+options[i].key+"."+c][0] == "" {
				t.Errorf("no text for %s %s", options[i].key, c)
			}
		}
	}
	for key, s := range texts {
		if s[0] == "" || s[1] == "" || strings.Count(s[0], "%s") != strings.Count(s[1], "%s") {
			t.Errorf("%s: %q", key, s)
		}
	}
	if s := T("ru", "tobackup", "eth1", "@r.lost"); s != "ПЕРЕКЛЮЧЕНО НА РЕЗЕРВНУЮ СЕТЬ: eth1 (нет интернета)" {
		t.Error(s)
	}
}

// The monitor window is another process: what it shows and sends must survive the way.
func TestWindowLink(t *testing.T) {
	m, _ := testMonitor(t)
	m.Active, m.Links[0].Healthy, m.Links[0].RTT = 0, true, 5*time.Millisecond
	m.Ports = []LinkState{{Net: Network{Interface: usbPort}, Known: true}}
	toWindow, fromProgram := io.Pipe()
	toProgram, fromWindow := io.Pipe()
	got, show, shown := make(chan command, 4), make(chan struct{}, 1), make(chan bool, 1)
	served := make(chan bool)
	go func() {
		serveWindow(m, toProgram, fromProgram, show, func(c command) { got <- c })
		fromProgram.Close()
		served <- true
	}()
	w, gone, err := connectWindow(toWindow, fromWindow, func() { shown <- true })
	if err != nil {
		t.Fatal(err)
	}
	wait := func(what string, ch <-chan bool) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}
	screen := func() string { return sgr.ReplaceAllString(newView().render(w, 131, 40), "") }
	if s := screen(); !strings.Contains(s, "eth0") || !strings.Contains(s, "5ms") || !strings.Contains(s, "  - USB               inactive") || !strings.Contains(s, "ПЕРЕКЛЮЧЕНО НА РЕЗЕРВНУЮ СЕТЬ: Беспроводная сеть (нет интернета)") || !strings.Contains(s, "S Настройки") {
		t.Fatalf("the window shows something else:\n%s", s)
	}
	m.log("INFO", "eth0", Snap{}, "forced", "eth0")
	for range 100 {
		if strings.Contains(screen(), "Ручной режим: eth0") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(w.Rows) != 2 || w.Rows[1].Event.Key != "forced" || !w.Rows[0].Time.Equal(m.Rows[0].Time) {
		t.Fatalf("the events came wrong:\n%s", screen())
	}
	newView().key(w, "b")
	newView().key(w, "s")
	if a, b := <-got, <-got; a != (command{"pin", "Беспроводная сеть"}) || b.Do != "settings" {
		t.Errorf("%v %v", a, b)
	}
	show <- struct{}{}
	wait("the window is not asked to show itself", shown)
	fromWindow.Close() // the user closes the window
	wait("the program does not notice the closed window", served)
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Error("the window does not notice the end of the program")
	}
}
