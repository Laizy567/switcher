package main

import (
	"encoding/xml"
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Wi-Fi through the Windows API. The passwords stay in Windows: Switcher only names the
// saved network to connect to.

var wlanapi = windows.NewLazySystemDLL("wlanapi.dll")

type wlanProfiles struct {
	Count, Index uint32
	List         [1 << 16]struct {
		Name  [256]uint16
		Flags uint32
	}
}

type wlanNetworks struct {
	Count, Index uint32
	List         [1 << 16]struct {
		Profile     [256]uint16
		SSIDLen     uint32
		SSID        [32]byte
		Kind, BSSs  uint32
		Connectable uint32
		Reason      uint32
		PhyCount    uint32
		Phy         [8]uint32
		MorePhy     uint32
		Signal      uint32
		Secure      uint32
		Auth        uint32
		Cipher      uint32
		Flags       uint32
		Reserved    uint32
	}
}

type wlanConnection struct {
	State, Mode uint32
	Profile     [256]uint16
}

type wlanParameters struct {
	Mode        uint32 // 0 = a saved profile
	Profile     *uint16
	SSID, BSSID uintptr
	Kind, Flags uint32
}

// wlanCall calls a function of the Windows Wi-Fi service.
//
//go:uintptrescapes
func wlanCall(name string, args ...uintptr) error {
	if code, _, _ := wlanapi.NewProc(name).Call(args...); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// withWifi calls f with a connection to the service and the identifier of the card.
func withWifi(iface string, f func(h uintptr, id *windows.GUID) error) error {
	if err := wlanapi.Load(); err != nil {
		return err // some editions of Windows have no Wi-Fi at all
	}
	id, err := windows.GUID{}, errors.New("no such card / нет такой карты: "+iface)
	eachAdapter(func(a *windows.IpAdapterAddresses) {
		if windows.UTF16PtrToString(a.FriendlyName) == iface {
			id, err = windows.GUIDFromString(windows.BytePtrToString(a.AdapterName))
		}
	})
	if err != nil {
		return err
	}
	var version uint32
	var h uintptr
	if err := wlanCall("WlanOpenHandle", 2, 0, uintptr(unsafe.Pointer(&version)), uintptr(unsafe.Pointer(&h))); err != nil {
		return err
	}
	defer wlanCall("WlanCloseHandle", h, 0)
	return f(h, &id)
}

func wlanFree(p unsafe.Pointer) { wlanapi.NewProc("WlanFreeMemory").Call(uintptr(p)) }

// wifiSaved lists the networks that Windows has passwords for, in its own order.
func wifiSaved(iface string) (list []savedRouter, err error) {
	err = withWifi(iface, func(h uintptr, id *windows.GUID) error {
		var p *wlanProfiles
		if err := wlanCall("WlanGetProfileList", h, uintptr(unsafe.Pointer(id)), 0, uintptr(unsafe.Pointer(&p))); err != nil {
			return err
		}
		defer wlanFree(unsafe.Pointer(p))
		for i := range p.Count {
			name := windows.UTF16ToString(p.List[i].Name[:])
			var text *uint16
			var flags uint32
			if wlanCall("WlanGetProfile", h, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(wide(name))), 0, uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&flags)), 0) != nil {
				continue
			}
			s := profileOf(windows.UTF16PtrToString(text))
			wlanFree(unsafe.Pointer(text))
			s.name = name
			list = append(list, s)
		}
		return nil
	})
	return list, err
}

// profileOf reads what matters from the description of a saved network.
func profileOf(text string) (s savedRouter) {
	var p struct {
		Hidden bool   `xml:"SSIDConfig>nonBroadcast"`
		Mode   string `xml:"connectionMode"`
		Auth   string `xml:"MSM>security>authEncryption>authentication"`
	}
	xml.Unmarshal([]byte(text), &p)
	return savedRouter{hidden: p.Hidden, auto: p.Mode == "auto", open: p.Auth == "" || p.Auth == "open" || p.Auth == "OWE"}
}

// wifiSeen lists the saved networks in range with their signal in percent. Windows 11
// tells that only to programs that may know the location: otherwise there is an error.
func wifiSeen(iface string) (seen map[string]int, err error) {
	err = withWifi(iface, func(h uintptr, id *windows.GUID) error {
		var p *wlanNetworks
		if err := wlanCall("WlanGetAvailableNetworkList", h, uintptr(unsafe.Pointer(id)), 0, 0, uintptr(unsafe.Pointer(&p))); err != nil {
			return err
		}
		defer wlanFree(unsafe.Pointer(p))
		seen = map[string]int{}
		for i := range p.Count {
			n := &p.List[i]
			if name := windows.UTF16ToString(n.Profile[:]); name != "" {
				seen[name] = max(seen[name], int(n.Signal), 1)
			}
		}
		return nil
	})
	return seen, err
}

// wifiScan asks the card to look around. The answer is ready in about four seconds.
func wifiScan(iface string) {
	withWifi(iface, func(h uintptr, id *windows.GUID) error {
		return wlanCall("WlanScan", h, uintptr(unsafe.Pointer(id)), 0, 0, 0)
	})
}

// wifiNow tells what the card is doing and, if Windows allows to know it, the router.
func wifiNow(iface string) (name string, state radioState) {
	withWifi(iface, func(h uintptr, id *windows.GUID) error {
		query := func(what uintptr, out unsafe.Pointer) error {
			var size uint32
			return wlanCall("WlanQueryInterface", h, uintptr(unsafe.Pointer(id)), what, 0, uintptr(unsafe.Pointer(&size)), uintptr(out), 0)
		}
		const stateNow, connectionNow = 6, 7
		const notReady, connected, disconnected = 0, 1, 4
		var s *uint32
		if err := query(stateNow, unsafe.Pointer(&s)); err != nil {
			return err
		}
		switch *s {
		case notReady:
			state = radioOff
		case connected:
			state = radioOn
		case disconnected:
			state = radioIdle
		default:
			state = radioBusy
		}
		wlanFree(unsafe.Pointer(s))
		if state != radioOn {
			return nil
		}
		var c *wlanConnection
		if err := query(connectionNow, unsafe.Pointer(&c)); err != nil {
			return err
		}
		name = windows.UTF16ToString(c.Profile[:])
		wlanFree(unsafe.Pointer(c))
		return nil
	})
	return name, state
}

// wifiJoin begins to connect to a saved network. It does not wait for the result.
func wifiJoin(iface, name string) error {
	return withWifi(iface, func(h uintptr, id *windows.GUID) error {
		const anyKind = 3
		p := wlanParameters{Profile: wide(name), Kind: anyKind}
		return wlanCall("WlanConnect", h, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&p)), 0)
	})
}
