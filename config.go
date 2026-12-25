package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"slices"
	"strings"
)

// Network is one line of the user's list. The order is the priority.
type Network struct {
	Interface string `json:"interface"`
	Gateway   string `json:"gateway,omitempty"` // empty = auto
	Off       bool   `json:"off,omitempty"`
	Auto      bool   `json:"-"` // joined by itself, the user has not decided about it
}

type Config struct {
	Language string    `json:"language"`
	Networks []Network `json:"networks"`
	Primary  Network   `json:"primary,omitzero"` // version 1 knew only these two
	Backup   Network   `json:"backup,omitzero"`

	Targets      []string `json:"targets"`
	IntervalSec  int      `json:"interval_sec"`
	IdleSec      int      `json:"idle_interval_sec"` // for spare networks
	TimeoutMs    int      `json:"timeout_ms"`
	FailCount    int      `json:"fail_count"`
	RestoreCount int      `json:"restore_count"`
	DNSServers   []string `json:"dns_servers"`
	DNSCacheSec  int      `json:"dns_cache_sec"`
	TLSMin       string   `json:"tls_min"`

	AutoWired     bool   `json:"auto_wired"` // take connected Ethernet and USB into use
	AutoReturn    bool   `json:"auto_return"`
	HoldSec       int    `json:"hold_sec"`
	QualityWindow int    `json:"quality_window"` // checks
	MaxLatencyMs  int    `json:"max_latency_ms"` // 0 = off, same for the next two
	MaxJitterMs   int    `json:"max_jitter_ms"`
	MaxLossPct    int    `json:"max_loss_percent"`
	OnFailover    string `json:"on_failover"`
	OnRestore     string `json:"on_restore"`

	RouterSwitch    bool     `json:"router_switch"` // move the Wi-Fi card to another router
	RouterReturnMin int      `json:"router_return_min"`
	Routers         []Router `json:"routers,omitempty"` // empty = all saved ones, the strongest first

	OpenMonitor bool   `json:"open_monitor"` // Windows: show the packets at a manual start
	Notify      bool   `json:"notify"`       // Windows: messages near the clock
	Capture     bool   `json:"capture"`      // show packets on the screen
	LogLevel    string `json:"log_level"`    // error | info | debug
	LogFormat   string `json:"log_format"`   // text | json
	LogFile     string `json:"log_file"`
	LogMaxKB    int    `json:"log_max_kb"`
}

func defaultConfig() Config {
	return Config{
		Language:    "ru",
		Networks:    []Network{},
		Targets:     []string{"1.1.1.1:443", "8.8.8.8:53", "9.9.9.9:53"},
		IntervalSec: 1, IdleSec: 10, TimeoutMs: 1500, FailCount: 3, RestoreCount: 10,
		DNSServers: []string{"1.1.1.1", "8.8.8.8"}, DNSCacheSec: 300, TLSMin: "1.2",
		AutoWired: true, AutoReturn: true, QualityWindow: 20,
		RouterSwitch: true, RouterReturnMin: 10,
		OpenMonitor: true, Notify: true, Capture: true,
		LogLevel: "info", LogFormat: "text", LogFile: "switcher.log", LogMaxKB: 512,
	}
}

// problem says which setting is wrong, so the window can show it.
type problem struct{ key, text string }

func (p *problem) Error() string { return p.text }

var errNoNetworks = errors.New("no networks are chosen / не выбраны сети")

func loadConfig(path string) (Config, error) {
	c := defaultConfig()
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	// Notepad on Windows may add a BOM.
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if len(c.Networks) == 0 {
		for _, n := range []Network{c.Primary, c.Backup} {
			if n.Interface != "" {
				c.Networks = append(c.Networks, n)
			}
		}
	}
	c.Primary, c.Backup = Network{}, Network{}
	return c, c.validate()
}

// saveConfig replaces the file in one step: a power cut must not leave half of it.
func saveConfig(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// enabled returns the networks in use, the most important one first.
func (c *Config) enabled() (list []Network) {
	for _, n := range c.Networks {
		if !n.Off {
			list = append(list, n)
		}
	}
	return list
}

func (c *Config) validate() error {
	if c.Language != "en" {
		c.Language = "ru"
	}
	for _, o := range options {
		if err := o.check(c); err != nil {
			return err
		}
	}
	for _, s := range c.Targets {
		if _, err := parseTarget(s); err != nil {
			return &problem{"targets", T(c.Language, "badtarget", s)}
		}
	}
	if len(c.Targets) == 0 {
		return &problem{"targets", T(c.Language, "notargets")}
	}
	for _, s := range c.DNSServers {
		if net.ParseIP(s).To4() == nil {
			return &problem{"dns_servers", T(c.Language, "badip", s)}
		}
	}
	if len(c.DNSServers) == 0 {
		return &problem{"dns_servers", T(c.Language, "badip", "")}
	}
	var seen []string
	for _, n := range c.Networks {
		if n.Gateway != "" && net.ParseIP(n.Gateway).To4() == nil {
			return &problem{n.Interface, T(c.Language, "badip", n.Gateway)}
		}
		if n.Interface == "" || slices.Contains(seen, n.Interface) {
			return &problem{n.Interface, T(c.Language, "badnet", n.Interface)}
		}
		seen = append(seen, n.Interface)
	}
	seen = nil
	for _, x := range c.Routers {
		if x.Name == "" || slices.Contains(seen, x.Name) {
			return &problem{x.Name, T(c.Language, "badnet", x.Name)}
		}
		seen = append(seen, x.Name)
	}
	if len(c.enabled()) == 0 {
		return errNoNetworks
	}
	return nil
}
