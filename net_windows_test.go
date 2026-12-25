package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These tests never change the system's routes: they only read the real table,
// and everything that writes goes to a fake one.

type fakeTable struct {
	rows   []windows.MibIpForwardRow2
	failAt int // number of the create call that fails, 0 = never
	calls  int
}

func useFake(t *testing.T) *fakeTable {
	f := &fakeTable{}
	c, d, l := createRoute, deleteRoute, listRoutes
	t.Cleanup(func() { createRoute, deleteRoute, listRoutes = c, d, l })
	createRoute = func(r *windows.MibIpForwardRow2) error {
		f.calls++
		if f.calls == f.failAt {
			return windows.ERROR_ACCESS_DENIED
		}
		f.rows = append(f.rows, *r)
		return nil
	}
	deleteRoute = func(r *windows.MibIpForwardRow2) error {
		for i := range f.rows {
			if f.rows[i].DestinationPrefix == r.DestinationPrefix && f.rows[i].InterfaceIndex == r.InterfaceIndex {
				f.rows = append(f.rows[:i], f.rows[i+1:]...)
				return nil
			}
		}
		return windows.ERROR_NOT_FOUND
	}
	listRoutes = func() ([]windows.MibIpForwardRow2, error) {
		return append([]windows.MibIpForwardRow2(nil), f.rows...), nil
	}
	return f
}

// online returns a connected interface that has a gateway.
func online(t *testing.T) (string, Snap) {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if s := snapshot(i.Name); s.Up {
			if s.GW = gateway(i.Name, s.Index); s.GW != "" {
				return i.Name, s
			}
		}
	}
	t.Skip("no connected network")
	return "", Snap{}
}

// Windows must find its own default route by the row we build, which proves that the
// structure is laid out correctly.
func TestRowMatchesSystemTable(t *testing.T) {
	_, s := online(t)
	r, err := routeRow([4]byte{}, 0, s.GW, s.Index)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.GetIpForwardEntry2(r); err != nil {
		t.Fatalf("default route via %s not found: %v", s.GW, err)
	}
	rows, err := systemRoutes()
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		if rows[i].InterfaceIndex == uint32(s.Index) && rows[i].DestinationPrefix.PrefixLength == 0 &&
			net.IP(ptr(addr4(&rows[i].NextHop))).String() == s.GW {
			return
		}
	}
	t.Fatal("default route is missing in the table")
}

func ptr(a [4]byte) []byte { return a[:] }

func TestAddDelete(t *testing.T) {
	f := useFake(t)
	other, _ := routeRow([4]byte{10}, 8, "192.0.2.1", 7)
	f.rows = append(f.rows, *other)
	s := Snap{Index: 7, GW: "192.0.2.1"}
	if err := addRoutes("", s); err != nil || len(f.rows) != 3 {
		t.Fatalf("add: %v, rows %d", err, len(f.rows))
	}
	if err := delRoutes("", s); err != nil || len(f.rows) != 1 {
		t.Fatalf("delete: %v, rows %d", err, len(f.rows))
	}
	if err := delRoutes("", s); err != nil {
		t.Fatalf("deleting nothing must not fail: %v", err)
	}
}

func TestFailedAddIsReportedAndRolledBack(t *testing.T) {
	f := useFake(t)
	f.failAt = 2
	err := addRoutes("", Snap{Index: 7, GW: "192.0.2.1"})
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) || len(f.rows) != 0 {
		t.Fatalf("err %v, rows left %d", err, len(f.rows))
	}
}

func TestShell(t *testing.T) {
	// A name in quotes and a path with a space must reach the command unchanged.
	out := filepath.Join(t.TempDir(), "my file.txt")
	if err := shell(`echo name="My Wifi"> "` + out + `"`); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); strings.TrimSpace(string(b)) != `name="My Wifi"` {
		t.Fatalf("got %q", b)
	}
	if shell("exit 3") == nil {
		t.Fatal("failure not reported")
	}
}

// The whole cycle on this computer: real adapter, real check, fake route table.
func TestFailoverCycle(t *testing.T) {
	name, _ := online(t)
	f := useFake(t)
	c := defaultConfig()
	c.Networks, c.AutoWired = []Network{{Interface: "no such adapter"}, {Interface: name}}, false
	m := NewMonitor(c)
	m.Dir = t.TempDir()
	finish := m.Start()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 80 {
			m.mu.Lock()
			done := ok()
			m.mu.Unlock()
			if done {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Errorf("%s: active %d, links %+v", what, m.Active, m.Links)
	}
	wait("on backup", func() bool { return m.Active == 1 && m.Links[1].Healthy })
	// New settings without a restart: the working network becomes the main one.
	c.Networks = []Network{{Interface: name}, {Interface: "no such adapter"}}
	m.Reload(c)
	wait("reload", func() bool { return m.Active == 0 && m.Links[0].Net.Interface == name && m.Links[0].Healthy })
	m.Do(command{"pin", name})
	wait("pinned", func() bool { return m.Pinned == name })
	m.Do(command{Do: "auto"})
	wait("automatic", func() bool { return m.Pinned == "" })
	finish()
	if f.calls != 2 || len(f.rows) != 0 {
		t.Errorf("routes added %d, left %d", f.calls, len(f.rows))
	}
	b, _ := os.ReadFile(filepath.Join(m.Dir, c.LogFile))
	t.Logf("\n%s", b)
}

func TestSystemInformation(t *testing.T) {
	name, s := online(t)
	if d := defaultInterface(); d == "" {
		t.Error("the default network is not found")
	}
	all := cards()
	if !slices.ContainsFunc(all, func(c card) bool { return c.name == name && c.ready && c.model != "" }) {
		t.Errorf("%q is missing in %+v", name, all)
	}
	if rx, _, ok := traffic(name, s.Index); !ok || rx == 0 {
		t.Error("no traffic counters")
	}
	for _, c := range all {
		t.Logf("%+v", c)
	}
	t.Logf("default %q", defaultInterface())
}

// Every kind of check through the real network.
func TestRealTargets(t *testing.T) {
	name, s := online(t)
	p := newProber(defaultConfig())
	for _, a := range []string{"1.1.1.1:443", "ping://1.1.1.1", "ping://one.one.one.one", "dns://8.8.8.8", "dns://1.1.1.1/one.one.one.one",
		"http://connectivitycheck.gstatic.com/generate_204", "https://one.one.one.one/"} {
		g, err := parseTarget(a)
		if err != nil {
			t.Fatal(a, err)
		}
		rtt, err := p.ask(g, name, s)
		if err != nil || rtt <= 0 {
			t.Errorf("%s: %v, %v", a, rtt, err)
		}
		t.Log(a, rtt)
	}
}

// Windows itself checks the task for mistakes; nothing is registered.
func TestTaskIsValid(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "task.xml")
	x := taskXML(`C:\Program Files\A & B\switcher.exe`, `C:\Program Files\A & B\switcher.json`, user.User.Sid.String())
	os.WriteFile(path, []byte(x), 0o600)
	const script = `$s = New-Object -ComObject Schedule.Service; $s.Connect(); $t = $s.NewTask(0)
$t.XmlText = [IO.File]::ReadAllText($env:TASK); $a = $t.Actions.Item(1)
$a.Path + '|' + $a.Arguments + '|' + $t.Triggers.Item(1).Type + '|' + $t.Principal.RunLevel + '|' + $t.Settings.ExecutionTimeLimit`
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; "+script)
	c.Env = append(os.Environ(), "TASK="+path)
	out, err := c.CombinedOutput()
	want := `C:\Program Files\A & B\switcher.exe|-tray -config "C:\Program Files\A & B\switcher.json"|9|1|PT0S`
	if got := strings.TrimSpace(string(out)); err != nil || got != want {
		t.Fatalf("%v\n got %s\nwant %s", err, got, want)
	}
}

// The installer's work with Windows, in a temporary folder and a key of its own.
func TestInstallAndRemove(t *testing.T) {
	dir := t.TempDir()
	p := place{dir: dir, menu: filepath.Join(dir, "menu.lnk"), desktop: filepath.Join(dir, "desktop.lnk"), root: windows.HKEY_CURRENT_USER, key: `Software\SwitcherTest`}
	exe := filepath.Join(dir, "switcher.exe")
	for name, text := range map[string]string{"switcher.exe": "old", readmeFile: "text", "foreign.txt": "text"} {
		if err := putFile(filepath.Join(dir, name), []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := putFile(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Errorf("the file was not replaced: %q", b)
	}
	if err := makeShortcut(p.menu, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.menu); len(b) < 100 || b[0] != 'L' {
		t.Error("not a shortcut")
	}
	if err := p.register(1 << 20); err != nil {
		t.Fatal(err)
	}
	if got := p.installed(); got != dir {
		t.Errorf("installed in %q, want %q", got, dir)
	}
	// No desktop shortcut and no licences: what is missing must not stop the removal.
	if err := p.remove(exe, []string{readmeFile, licencesFile}); err != nil {
		t.Error(err)
	}
	if got := p.installed(); got != "" {
		t.Errorf("still installed in %q", got)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 2 || left[0].Name() != "foreign.txt" || left[1].Name() != "switcher.exe" {
		t.Errorf("left: %v", left)
	}
}

func TestStructures(t *testing.T) {
	// Sizes from the Windows headers for 64 bits.
	for name, s := range map[string][2]uintptr{
		"NOTIFYICONDATAW": {unsafe.Sizeof(notifyIcon{}), 976}, "WNDCLASSEXW": {unsafe.Sizeof(windowClass{}), 80},
		"MSG": {unsafe.Sizeof(windowMessage{}), 48}, "LVITEMW": {unsafe.Sizeof(listItem{}), 88},
		"LVCOLUMNW": {unsafe.Sizeof(listColumn{}), 56}, "DRAWITEMSTRUCT": {unsafe.Sizeof(drawItem{}), 64},
	} {
		if s[0] != s[1] {
			t.Errorf("%s: %d bytes, must be %d", name, s[0], s[1])
		}
	}
}

// An error inside the function of a window must reach explainCrash with its place.
func TestCrashIsExplained(t *testing.T) {
	const class, trouble = "SwitcherCrashTest", wmApp + 7
	registerClass(class, func(w uintptr, msg uint32, wp, lp uintptr) uintptr {
		if msg == trouble {
			var s *settingsWindow
			return s.w
		}
		return call(procDefWindowProc, w, uintptr(msg), wp, lp)
	})
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := createWindow(0, class, "", 0, 0, 0, 0, 0, 0, 0)
	defer call(user32.NewProc("DestroyWindow"), w)
	var text string
	func() {
		defer func() { text = crashText(recover()) }()
		send(w, trouble, 0, 0)
	}()
	for _, want := range []string{"nil pointer", appVersion, "net_windows_test.go:"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
}

// Asks the real Windows about Wi-Fi without changing anything. Names are not printed.
func TestSystemWifi(t *testing.T) {
	for _, c := range cards() {
		if c.kind != kindWifi {
			continue
		}
		saved, err := wifiSaved(c.name)
		if err != nil {
			t.Fatal(err)
		}
		auto, open, hidden := 0, 0, 0
		for _, s := range saved {
			if s.name == "" {
				t.Error("a network without a name")
			}
			if s.auto {
				auto++
			}
			if s.open {
				open++
			}
			if s.hidden {
				hidden++
			}
		}
		seen, blind := wifiSeen(c.name)
		name, state := wifiNow(c.name)
		known := slices.ContainsFunc(saved, func(s savedRouter) bool { return s.name == name })
		t.Logf("saved %d (auto %d, open %d, hidden %d), in range %d (%v), state %d, the current one is known: %v, its signal %d",
			len(saved), auto, open, hidden, len(seen), blind, state, known, seen[name])
		if blind == nil && state == radioOn && (!known || seen[name] == 0) {
			t.Error("the current router is not in the lists")
		}
	}
	if s := profileOf(`<?xml version="1.0"?><WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1"><name>x</name><SSIDConfig><SSID><name>x</name></SSID><nonBroadcast>true</nonBroadcast></SSIDConfig><connectionMode>manual</connectionMode><MSM><security><authEncryption><authentication>WPA2PSK</authentication></authEncryption></security></MSM></WLANProfile>`); s != (savedRouter{hidden: true}) {
		t.Errorf("%+v", s)
	}
}
