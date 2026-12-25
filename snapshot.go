//go:build !phone

package main

import (
	"fmt"
	"net"
)

func snapshot(name string) Snap {
	var s Snap
	i, err := net.InterfaceByName(name)
	if err != nil {
		return s
	}
	s.Index, s.MAC = i.Index, i.HardwareAddr.String()
	addrs, _ := i.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
			s.IP = n.IP.String()
			ones, _ := n.Mask.Size()
			s.Mask = fmt.Sprintf("/%d", ones)
			break
		}
	}
	s.Link = i.Flags&net.FlagUp != 0 && i.Flags&net.FlagRunning != 0
	s.Up = s.Link && s.IP != ""
	return s
}
