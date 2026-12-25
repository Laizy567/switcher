//go:build !phone

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An imitation of nmcli that answers in the same format and writes down what it is asked.
const fakeNmcli = `#!/bin/sh
echo "$LC_ALL $*" >> "$0.log"
case "$*" in
*"NAME,UUID,TYPE"*) cat <<'E'
Home:u1:802-11-wireless:yes:0:100
Work\: 2nd floor:u2:802-11-wireless:yes:5:50
Cafe \\ Bar:u3:802-11-wireless:yes:0:900
Hotspot:u4:802-11-wireless:no:0:0
Other card:u5:802-11-wireless:yes:0:0
Wired connection 1:u6:802-3-ethernet:yes:-999:7
E
;;
*"show uuid u1") printf 'connection.interface-name:\n802-11-wireless.ssid:Home_5G\n802-11-wireless.mode:infrastructure\n802-11-wireless.hidden:no\n802-11-wireless-security.key-mgmt:wpa-psk\n' ;;
*"show uuid u2") printf 'connection.interface-name:wlan0\n802-11-wireless.ssid:a:b\\c\n802-11-wireless.mode:infrastructure\n802-11-wireless.hidden:yes\n802-11-wireless-security.key-mgmt:sae\n' ;;
*"show uuid u3") printf 'connection.interface-name:\n802-11-wireless.ssid:Cafe\n802-11-wireless.mode:infrastructure\n802-11-wireless.hidden:no\n' ;;
*"show uuid u4") printf 'connection.interface-name:\n802-11-wireless.ssid:Mine\n802-11-wireless.mode:ap\n802-11-wireless-security.key-mgmt:wpa-psk\n' ;;
*"show uuid u5") printf 'connection.interface-name:wlan1\n802-11-wireless.ssid:Other\n802-11-wireless.mode:infrastructure\n' ;;
*"wifi list"*) printf '40:Home_5G\n70:Home_5G\n55:a\\:b\\\\c\n99:Neighbour\n88:\n' ;;
*"DEVICE,STATE"*) cat "$0.state" ;;
*"connection up id Broken"*) echo "Error: unknown connection" >&2; exit 10 ;;
esac
`

func TestNetworkManager(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "nmcli")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if _, state := wifiNow("wlan0"); state != radioOff && !hasNmcli() {
		t.Error("without NetworkManager there must be nothing to do")
	}
	if err := os.WriteFile(exe, []byte(fakeNmcli), 0o755); err != nil {
		t.Fatal(err)
	}
	saved, err := wifiSaved("wlan0")
	if want := `[{Work: 2nd floor true false true} {Cafe \ Bar true true false} {Home true false false}]`; err != nil || fmt.Sprint(saved) != want {
		t.Errorf("saved %v %v, want %s", saved, err, want)
	}
	seen, err := wifiSeen("wlan0")
	if err != nil || len(seen) != 2 || seen["Home"] != 70 || seen["Work: 2nd floor"] != 55 {
		t.Errorf("seen %v %v", seen, err)
	}
	for text, want := range map[string]string{
		`wlan1:connected:x` + "\n" + `wlan0:connected:Work\: 2nd floor`: "Work: 2nd floor 3",
		`wlan0:connecting (getting IP configuration):Home`:              " 2",
		`wlan0:disconnected:`: " 1",
		`wlan0:unavailable:`:  " 0",
		`eth0:connected:x`:    " 0",
	} {
		os.WriteFile(exe+".state", []byte(text+"\n"), 0o600)
		if name, state := wifiNow("wlan0"); fmt.Sprint(name, " ", int(state)) != want {
			t.Errorf("%q: %q %d, want %q", text, name, state, want)
		}
	}
	if err := wifiJoin("wlan0", "Work: 2nd floor"); err != nil {
		t.Error(err)
	}
	if err := wifiJoin("wlan0", "Broken"); err == nil || !strings.Contains(err.Error(), "unknown connection") {
		t.Error(err)
	}
	wifiScan("wlan0")
	log, _ := os.ReadFile(exe + ".log")
	for _, want := range []string{"C -t --wait 0 connection up id Work: 2nd floor ifname wlan0\n", "C -t device wifi rescan ifname wlan0\n"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("no %q in\n%s", want, log)
		}
	}
}

func hasNmcli() bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(dir, "nmcli")); err == nil {
			return true
		}
	}
	return false
}
