//go:build !phone

package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Wi-Fi through NetworkManager, which most desktop systems use. The passwords stay there.
// Without it (OpenWrt, servers) the list of routers is empty and nothing is changed.

// nmcli returns the lines of the answer.
func nmcli(args ...string) (lines []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "nmcli", append([]string{"-t"}, args...)...)
	c.Env = append(os.Environ(), "LC_ALL=C") // the states are translated otherwise
	out, err := c.Output()
	if err != nil {
		var e *exec.ExitError
		if errors.As(err, &e) && len(e.Stderr) > 0 {
			err = errors.New(strings.TrimSpace(string(e.Stderr)))
		}
		return nil, err
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' }), nil
}

// nmTable returns a table, each line split into its fields.
func nmTable(args ...string) (table [][]string, err error) {
	lines, err := nmcli(args...)
	for _, l := range lines {
		table = append(table, terseFields(l))
	}
	return table, err
}

// terseFields splits a line at the colons. Those inside a name have a backslash before them.
func terseFields(l string) (list []string) {
	var b strings.Builder
	for i := 0; i < len(l); i++ {
		switch {
		case l[i] == '\\' && i+1 < len(l):
			i++
			b.WriteByte(l[i])
		case l[i] == ':':
			list = append(list, b.String())
			b.Reset()
		default:
			b.WriteByte(l[i])
		}
	}
	return append(list, b.String())
}

// linuxRouter is a saved connection. Its name may differ from the name of the network.
type linuxRouter struct {
	savedRouter
	ssid           string
	priority, used int
}

func linuxRouters(iface string) (list []linuxRouter, err error) {
	all, err := nmTable("-f", "NAME,UUID,TYPE,AUTOCONNECT,AUTOCONNECT-PRIORITY,TIMESTAMP", "connection", "show")
	if err != nil {
		return nil, err
	}
	for _, f := range all {
		if len(f) != 6 || f[2] != "802-11-wireless" {
			continue
		}
		r := linuxRouter{savedRouter: savedRouter{name: f[0], auto: f[3] == "yes", open: true}}
		r.priority, _ = strconv.Atoi(f[4])
		r.used, _ = strconv.Atoi(f[5])
		more, err := nmcli("-f", "connection.interface-name,802-11-wireless.ssid,802-11-wireless.mode,802-11-wireless.hidden,802-11-wireless-security.key-mgmt", "connection", "show", "uuid", f[1])
		if err != nil {
			continue
		}
		other := false
		for _, l := range more {
			key, v, _ := strings.Cut(l, ":") // here the values come as they are
			if v == "" {
				continue
			}
			switch key {
			case "connection.interface-name":
				other = v != iface
			case "802-11-wireless.ssid":
				r.ssid = v
			case "802-11-wireless.mode":
				other = other || v != "infrastructure" // the computer's own access point
			case "802-11-wireless.hidden":
				r.hidden = v == "yes"
			case "802-11-wireless-security.key-mgmt":
				r.open = v == "none" || v == "owe"
			}
		}
		if !other && r.ssid != "" {
			list = append(list, r)
		}
	}
	slices.SortStableFunc(list, func(a, b linuxRouter) int {
		return cmp.Or(cmp.Compare(b.priority, a.priority), cmp.Compare(b.used, a.used))
	})
	return list, nil
}

func wifiSaved(iface string) (list []savedRouter, err error) {
	all, err := linuxRouters(iface)
	for _, r := range all {
		list = append(list, r.savedRouter)
	}
	return list, err
}

func wifiSeen(iface string) (map[string]int, error) {
	air, err := nmTable("-f", "SIGNAL,SSID", "device", "wifi", "list", "ifname", iface, "--rescan", "no")
	if err != nil {
		return nil, err
	}
	signal := map[string]int{}
	for _, f := range air {
		if n, err := strconv.Atoi(f[0]); err == nil && len(f) == 2 {
			signal[f[1]] = max(signal[f[1]], n, 1)
		}
	}
	all, err := linuxRouters(iface)
	if err != nil {
		return nil, err
	}
	seen := map[string]int{}
	for _, r := range all {
		if n := signal[r.ssid]; n > 0 {
			seen[r.name] = n
		}
	}
	return seen, nil
}

func wifiScan(iface string) { nmcli("device", "wifi", "rescan", "ifname", iface) }

func wifiNow(iface string) (name string, state radioState) {
	all, _ := nmTable("-f", "DEVICE,STATE,CONNECTION", "device")
	for _, f := range all {
		if len(f) != 3 || f[0] != iface {
			continue
		}
		switch {
		case f[1] == "connected":
			return f[2], radioOn
		case strings.HasPrefix(f[1], "connecting"), f[1] == "deactivating":
			return "", radioBusy
		case f[1] == "disconnected":
			return "", radioIdle
		}
	}
	return "", radioOff
}

func wifiJoin(iface, name string) error {
	_, err := nmcli("--wait", "0", "connection", "up", "id", name, "ifname", iface)
	return err
}
