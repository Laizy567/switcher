//go:build !phone

// switcher — failover from the main network to a backup one (Linux, OpenWrt, Windows).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

const (
	relaunched = "admin" // the option of a copy that was started again to get more rights
)

func listInterfaces() {
	ifs, err := net.Interfaces()
	if err != nil {
		fmt.Println(err)
		return
	}
	kinds := map[string]string{}
	for _, c := range listCards() {
		kinds[c.name] = c.kind
	}
	fmt.Println("Interfaces / Интерфейсы:")
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		s := snapshot(i.Name)
		state := "inactive"
		if s.Link {
			state = "active"
		}
		fmt.Printf("  %-28q %-9s %-8s ip=%s mac=%s\n", i.Name, state, kinds[i.Name], s.IP, s.MAC)
	}
	for name, kind := range kinds {
		if kind == kindWifi {
			listRouters(name)
		}
	}
}

// listRouters shows the Wi-Fi networks that the system has passwords for, in the order in
// which they will be tried.
func listRouters(card string) {
	saved, err := savedRouters(card)
	if err != nil || len(saved) == 0 {
		return
	}
	seen, _ := seenRouters(card)
	fmt.Printf("Routers / Роутеры (%s):\n", card)
	for _, x := range arrangeRouters(nil, saved, seen) {
		state := ""
		if n := seen[x.Name]; n > 0 {
			state = fmt.Sprintf("%d%%", n)
		}
		if x.Off {
			state += " off"
		}
		fmt.Printf("  %-28q %s\n", x.Name, state)
	}
}

// writeTemplate makes the first settings file: the connected networks are on, the others
// off. Ethernet and USB cards are left out, they join by themselves.
func writeTemplate(path string) (Config, error) {
	c, all := defaultConfig(), listCards()
	c.Networks = firstNetworks(all)
	for _, k := range all {
		if !k.wired() && !slices.ContainsFunc(c.Networks, func(n Network) bool { return n.Interface == k.name }) {
			c.Networks = append(c.Networks, Network{Interface: k.name, Off: true})
		}
	}
	return c, saveConfig(path, c)
}

func main() {
	defer explainCrash()
	attachConsole()
	if isSetup { // switcher-setup.exe
		runSetup()
		return
	}
	exe, _ := os.Executable()
	cfgPath := flag.String("config", filepath.Join(filepath.Dir(exe), "switcher.json"), "config file / файл настроек")
	daemon := flag.Bool("daemon", false, "no interface, for routers and services / без интерфейса")
	hidden := flag.Bool("tray", false, "Windows: start without the monitor window / без окна, значок у часов")
	window := flag.Bool("window", false, "internal / служебный")
	remove := flag.Bool("uninstall", false, "Windows: remove the installed program / удалить программу")
	list := flag.Bool("list", false, "list interfaces / список интерфейсов")
	lang := flag.String("lang", "", "ru | en")
	flag.Bool(relaunched, false, "internal / служебный")
	flag.Parse()

	switch {
	case *window:
		showWindow()
		return
	case *remove && hasTray:
		uninstall()
		return
	case *list:
		listInterfaces()
		return
	case !*daemon && hasTray:
		runTray(*cfgPath, *lang, *hidden)
		return
	}

	cfg, err := loadConfig(*cfgPath)
	if os.IsNotExist(err) {
		if cfg, err = writeTemplate(*cfgPath); err != nil {
			fatal(err)
		}
		fmt.Println("Created / Создан:", *cfgPath)
		if len(cfg.enabled()) == 0 {
			fmt.Println("Оставьте нужные сети по порядку и уберите у них \"off\". / Keep the networks you need in order and remove their \"off\".")
			listInterfaces()
			return
		}
	}
	if err != nil {
		fatal(err)
	}
	if *lang != "" {
		cfg.Language = *lang
	}
	if err := checkPrivileges(); err != nil {
		fatal(err)
	}
	// Only one copy may manage routes.
	unlock, err := singleInstance()
	if err != nil {
		fatal(fmt.Errorf("switcher is already running / уже запущен: %w", err))
	}
	defer unlock()

	m := NewMonitor(cfg)
	m.Dir, m.Echo = filepath.Dir(*cfgPath), *daemon
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	finish := m.Start()
	if *daemon {
		<-sig
	} else {
		quit := make(chan struct{})
		go func() { <-sig; close(quit) }()
		if err := runUI(m, os.Stdin, os.Stdout, quit); err != nil {
			fmt.Println(err)
		}
	}
	finish()
}

// Start runs the monitor in the background. The returned function stops it and waits
// until the routes are back in place.
func (m *Monitor) Start() (finish func()) {
	stop, done := make(chan struct{}), make(chan struct{})
	go routeChanges(m.wakeUp)
	go func() { m.Run(stop); close(done) }()
	return func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(20 * time.Second):
		}
	}
}

func fatal(err error) {
	var bad *json.SyntaxError
	if errors.As(err, &bad) {
		err = fmt.Errorf("settings file is damaged, character %d / файл настроек повреждён, символ %d: %w", bad.Offset, bad.Offset, err)
	}
	fmt.Fprintln(os.Stderr, "switcher:", err)
	os.Exit(1)
}
