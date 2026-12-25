package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Messages to the main program's own hidden window.
const (
	msgIcon     = wmApp + 1 + iota // the user clicked the icon
	msgChanged                     // the monitor has news
	msgOpen                        // open the monitor window; also sent by a second copy
	msgSettings                    // open the settings
	msgTested                      // the test of the networks is ready
)

// app is the main program: the icon near the clock and everything that opens from it.
type app struct {
	path string // of the settings file
	lang string // from the command line, overrides the file until it is saved
	cfg  Config

	m      *Monitor // nil until the networks are chosen
	finish func()

	w          uintptr
	explorerUp uint32 // message: the taskbar has been created anew
	icon       uintptr
	tip        string
	added      bool
	seen       int // number of the last event that was looked at

	settings   *settingsWindow
	classReady bool // the class of the settings window is registered
	mu         sync.Mutex
	show       chan struct{} // to the open monitor window, nil if it is closed
	monitor    *exec.Cmd
}

func runTray(path, lang string, hidden bool) {
	if w := findApp(); w != 0 {
		// Already running: ask it to open the window.
		call(user32.NewProc("AllowSetForegroundWindow"), asfwAny)
		call(procPostMessage, w, msgOpen, 0, 0)
		return
	}
	if lang == "" {
		lang = chooseLanguage(path)
	}
	if checkPrivileges() != nil {
		relaunchAsAdmin(T(lang, "w.noadmin"))
		return
	}
	unlock, err := singleInstance()
	if err != nil {
		message(0, T(lang, "w.running"), mbWarning)
		return
	}
	defer unlock()

	runtime.LockOSThread() // a window belongs to its thread
	a := &app{path: path}
	defer a.stop() // puts the routes back
	a.cfg, err = loadConfig(path)
	a.cfg.Language = lang
	first := os.IsNotExist(err)
	if first {
		// Begin at once with what is connected now. The settings window shows it.
		if a.cfg.Networks = firstNetworks(listCards()); len(a.cfg.Networks) > 0 {
			err = saveConfig(path, a.cfg)
		}
	}
	registerClass(appClass, a.handle)
	a.w = createWindow(0, appClass, appName, 0, 0, 0, 0, 0, 0, 0)
	name := wide("TaskbarCreated")
	a.explorerUp = uint32(call(procRegisterWindow, uintptr(unsafe.Pointer(name))))
	// Without this Windows hides messages of ordinary programs from an administrator's one.
	for _, msg := range []uint32{a.explorerUp, msgOpen} {
		const allow = 1
		call(user32.NewProc("ChangeWindowMessageFilterEx"), a.w, uintptr(msg), allow, 0)
	}
	// If Explorer is not ready yet, as at sign-in, the timer repeats the attempt.
	call(user32.NewProc("SetTimer"), a.w, 1, 3000, 0)
	if err == nil {
		a.start(a.cfg)
	}
	a.refresh()
	switch {
	case err != nil || first:
		var bad *problem
		if err != nil && !os.IsNotExist(err) && !errors.Is(err, errNoNetworks) && !errors.As(err, &bad) {
			message(0, T(lang, "error", err.Error()), mbError)
		}
		a.openSettings()
	case !hidden && a.cfg.OpenMonitor:
		a.openMonitor()
	case !hidden:
		a.balloon(T(lang, "t.hidden"), false)
	}

	messageLoop(func() uintptr {
		if a.settings != nil {
			return a.settings.w
		}
		return 0
	})
}

func findApp() uintptr {
	class := wide(appClass)
	return call(user32.NewProc("FindWindowW"), uintptr(unsafe.Pointer(class)), 0)
}

// executeInfo is SHELLEXECUTEINFOW.
type executeInfo struct {
	Size, Mask                 uint32
	Window                     uintptr
	Verb, File, Arguments, Dir *uint16
	Show                       int32
	App, IDList                uintptr
	Class                      *uint16
	Key                        uintptr
	HotKey                     uint32
	Icon                       uintptr
	Process                    windows.Handle
}

// relaunchAsAdmin starts the program again with administrator rights: Windows asks the
// user about them. If that fails, it shows the text and the reason.
func relaunchAsAdmin(text string) {
	// With the question switched off in Windows, the new copy gets no rights either and
	// must not start one more.
	if !slices.Contains(os.Args[1:], "-"+relaunched) {
		runtime.LockOSThread()
		windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
		exe, _ := os.Executable()
		dir, _ := os.Getwd()
		const wait, quiet = 0x100, 0x400 // until the copy has started: this one exits right after
		// The window in front lets the question of Windows appear over it, not in the taskbar.
		i := executeInfo{Mask: wait | quiet, Window: call(user32.NewProc("GetForegroundWindow")), Verb: wide("runas"), File: wide(exe),
			Arguments: wide(windows.ComposeCommandLine(append([]string{"-" + relaunched}, os.Args[1:]...))), Dir: wide(dir), Show: windows.SW_SHOWNORMAL}
		i.Size = uint32(unsafe.Sizeof(i))
		r, _, err := shell32.NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&i)))
		if r != 0 {
			return
		}
		if err != windows.ERROR_CANCELLED {
			text += "\n\n" + err.Error()
		}
	}
	message(0, text, mbInfo)
}

// start begins to watch the networks.
func (a *app) start(c Config) {
	a.cfg = c
	a.m = NewMonitor(c)
	a.m.Dir = filepath.Dir(a.path)
	a.finish = a.m.Start()
	changed, _ := a.m.Watch()
	go func() {
		for range changed {
			call(procPostMessage, a.w, msgChanged, 0, 0)
		}
	}()
}

func (a *app) stop() {
	if a.finish != nil {
		a.finish()
		a.finish = nil
	}
}

// apply puts saved settings into effect.
func (a *app) apply(c Config) {
	a.cfg = c
	if a.m == nil {
		a.start(c)
	} else {
		a.m.Reload(c)
	}
	a.refresh()
}

func (a *app) handle(w uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch {
	case msg == msgIcon && uint32(lp) == wmLButtonUp:
		a.openMonitor()
	case msg == msgIcon && uint32(lp) == wmRButtonUp:
		a.menu()
	case msg == msgChanged || msg == wmTimer:
		a.refresh()
	case msg == msgOpen:
		a.openMonitor()
	case msg == msgSettings:
		a.openSettings()
	case msg == msgTested:
		if a.settings != nil {
			a.settings.tested()
		}
	case msg == a.explorerUp && msg != 0:
		a.added = false
		a.refresh()
	case msg == wmQueryEnd:
		return 1
	case msg == wmEndSession && wp != 0:
		a.stop()
	case msg == wmDestroy:
		a.notifyIcon(2, "", false) // delete
		call(user32.NewProc("PostQuitMessage"), 0)
	default:
		return call(procDefWindowProc, w, uintptr(msg), wp, lp)
	}
	return 0
}

// refresh brings the icon, its tip and the settings window up to date and reports
// new events.
func (a *app) refresh() {
	lang := a.cfg.Language
	icon, tip := uintptr(iconBad), T(lang, "t.none")
	var news *Event
	if a.m != nil {
		a.m.mu.Lock()
		a.cfg.Language = a.m.Cfg.Language
		lang = a.cfg.Language
		icon, tip = iconApp, appName
		if i := a.m.Active; i >= 0 && i < len(a.m.Links) {
			l := a.m.Links[i]
			name := l.Net.Interface
			if l.Router != "" {
				name += " (" + l.Router + ")"
			}
			tip = T(lang, "t.works", name) + "\n" + T(lang, "n.quality", figures(&l)...)
			switch {
			case !l.Healthy:
				icon, tip = iconBad, T(lang, "t.offline")
			case i > 0 || l.Poor || l.Away:
				icon = iconBackup
			default:
				icon = iconGood
			}
		}
		for _, r := range a.m.Rows {
			if r.No > a.seen && r.Event != nil && (r.Event.Kind == "SWITCH" || r.Event.Kind == "ERROR" || r.Event.Kind == "FAIL" && icon == iconBad || strings.HasPrefix(r.Event.Key, "joined.")) {
				news = r.Event
			}
		}
		a.seen = a.m.count
		a.m.mu.Unlock()
	}
	if icon != a.icon || tip != a.tip || !a.added {
		a.icon, a.tip = icon, tip
		const add, modify = 0, 1
		if a.added {
			a.added = a.notifyIcon(modify, "", false)
		}
		if !a.added {
			a.added = a.notifyIcon(add, "", false)
		}
	}
	if news != nil && a.cfg.Notify {
		text := T(lang, news.Key, news.Args...)
		if news.Kind == "FAIL" {
			text = news.Iface + ": " + text
		}
		a.balloon(text, news.Kind == "ERROR" || news.Kind == "FAIL" || news.Key == "tobackup")
	}
	if a.settings != nil {
		a.settings.states()
	}
}

func (a *app) balloon(text string, warning bool) {
	const modify = 1
	a.notifyIcon(modify, text, warning)
}

func (a *app) notifyIcon(action uintptr, text string, warning bool) bool {
	const hasMsg, hasIcon, hasTip, hasInfo, infoIcon, warnIcon = 1, 2, 4, 16, 1, 2
	n := notifyIcon{Window: a.w, ID: 1, Flags: hasMsg | hasIcon | hasTip, Msg: msgIcon, Icon: loadIcon(a.icon, smCxSmIcon)}
	n.Size = uint32(unsafe.Sizeof(n))
	put(n.Tip[:], appName+"\n"+a.tip)
	if text != "" {
		n.Flags |= hasInfo
		n.InfoFlags = infoIcon
		if warning {
			n.InfoFlags = warnIcon
		}
		put(n.Info[:], text)
		put(n.InfoTitle[:], appName)
	}
	return call(procShellNotify, action, uintptr(unsafe.Pointer(&n))) != 0
}

// menu opens at the icon.
func (a *app) menu() {
	const (
		open = 1 + iota
		settings
		auto
		autostart
		exit
		network // and the following ones
	)
	const checked, grayed, line, radioCheck = 8, 1, 0x800, 0x200
	lang := a.cfg.Language
	h := call(user32.NewProc("CreatePopupMenu"))
	defer call(user32.NewProc("DestroyMenu"), h)
	add := func(flags uint32, id uintptr, text string) {
		call(procAppendMenu, h, uintptr(flags), id, uintptr(unsafe.Pointer(wide(strings.ReplaceAll(text, "&", "&&")))))
	}
	tick := func(on bool) uint32 {
		if on {
			return checked
		}
		return 0
	}
	var names []string
	started := autostartOn()
	add(tick(false), open, T(lang, "t.monitor"))
	add(0, settings, T(lang, "t.settings"))
	call(user32.NewProc("SetMenuDefaultItem"), h, open, 0)
	if a.m != nil {
		add(line, 0, "")
		a.m.mu.Lock()
		pinned := a.m.Pinned
		add(tick(pinned == ""), auto, T(lang, "t.auto"))
		for i := range a.m.Links {
			l := &a.m.Links[i]
			names = append(names, l.Net.Interface)
			add(tick(pinned == l.Net.Interface), network+uintptr(i), l.Net.Interface+" - "+status(l, lang))
		}
		for i := range a.m.Ports {
			l := &a.m.Ports[i]
			add(grayed, 0, l.Net.Interface+" - "+status(l, lang))
		}
		a.m.mu.Unlock()
	}
	add(line, 0, "")
	add(tick(started), autostart, T(lang, "o.autostart"))
	add(line, 0, "")
	add(0, exit, T(lang, "t.exit"))

	var p struct{ X, Y int32 }
	call(user32.NewProc("GetCursorPos"), uintptr(unsafe.Pointer(&p)))
	call(procSetForeground, a.w) // or the menu would not close by a click elsewhere
	const returnChoice, rightButton = 0x100, 2
	choice := call(user32.NewProc("TrackPopupMenu"), h, returnChoice|rightButton, uintptr(p.X), uintptr(p.Y), 0, a.w, 0)
	switch choice {
	case 0:
	case open:
		a.openMonitor()
	case settings:
		a.openSettings()
	case auto:
		a.m.Do(command{Do: "auto"})
	case autostart:
		if a.setAutostart(0, !started) && a.settings != nil {
			a.settings.autostartChanged(!started)
		}
	case exit:
		if a.settings == nil || a.settings.close() {
			call(user32.NewProc("DestroyWindow"), a.w)
		}
	default:
		if i := int(choice - network); i >= 0 && i < len(names) {
			a.m.Do(command{"pin", names[i]})
		}
	}
}

// setAutostart asks first if turning it on would be dangerous.
func (a *app) setAutostart(owner uintptr, on bool) bool {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	if on && !folderIsSafe(dir) && message(owner, T(a.cfg.Language, "w.unsafe", dir), mbWarning|mbYesNo|mbDefault2) != idYes {
		return false
	}
	path, err := filepath.Abs(a.path)
	if err == nil {
		err = setAutostart(on, exe, path)
	}
	if err != nil {
		message(owner, T(a.cfg.Language, "w.autofail", err.Error()), mbError)
	}
	return err == nil
}

// openMonitor starts the window with the packets, or brings it to the front.
func (a *app) openMonitor() {
	if a.m == nil {
		a.openSettings()
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.show != nil {
		call(user32.NewProc("AllowSetForegroundWindow"), uintptr(a.monitor.Process.Pid))
		select {
		case a.show <- struct{}{}:
		default:
		}
		return
	}
	exe, err := os.Executable()
	c := exec.Command(exe, "-window")
	var in io.WriteCloser
	var out io.ReadCloser
	if err == nil {
		in, err = c.StdinPipe()
	}
	if err == nil {
		out, err = c.StdoutPipe()
	}
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		message(0, T(a.cfg.Language, "error", err.Error()), mbError)
		return
	}
	call(user32.NewProc("AllowSetForegroundWindow"), uintptr(c.Process.Pid))
	show := make(chan struct{}, 1)
	a.show, a.monitor = show, c
	go func() {
		serveWindow(a.m, out, in, show, func(cmd command) {
			if cmd.Do == "settings" {
				call(procPostMessage, a.w, msgSettings, 0, 0)
				return
			}
			a.m.Do(cmd)
		})
		in.Close()
		a.mu.Lock()
		a.show, a.monitor = nil, nil
		a.mu.Unlock()
		c.Wait()
	}()
}
