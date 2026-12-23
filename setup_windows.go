//go:build setup

package main

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The installer. It is the same program built with "-tags setup": the files to install
// are inside it, packed by tools/build.

const isSetup = true

//go:embed dist/payload.zip
var payload []byte

const (
	idLanguage = 200 + iota
	idHello
	idAutostart
	idDesktop
	idOpen
	idInstall
)

type setupWindow struct {
	w     uintptr
	items map[uintptr]uintptr
	place place
	found bool // an installed copy will be updated
	lang  string
	dpi   int
	fonts [3]uintptr // ordinary, banner title, banner state
	busy  bool
}

func runSetup() {
	lang := systemLanguage()
	// Windows gives the installer administrator rights when it is opened, see tools/build.
	if checkPrivileges() != nil {
		message(0, T(lang, "i.rights"), mbInfo)
		return
	}
	p, err := installPlace()
	if err != nil {
		message(0, T(lang, "i.fail", err.Error()), mbError)
		return
	}
	runtime.LockOSThread()
	s := &setupWindow{items: map[uintptr]uintptr{}, place: p, found: p.installed() != "", dpi: systemDPI()}
	s.lang = chooseLanguage(filepath.Join(p.dir, settingsFile))
	s.open()
	messageLoop(func() uintptr { return s.w })
}

func (s *setupWindow) px(n int) int { return n * s.dpi / 96 }

func (s *setupWindow) open() {
	const class, style = appClass + "Setup", 0xca0000 // a title and a cross, fixed size
	registerClass(class, func(w uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case wmDrawItem:
			drawBanner(at[drawItem](lp), s.px, iconApp, s.fonts[1], s.fonts[2], T(s.lang, "i.state", appVersion))
			return 1
		case wmCommand:
			s.command(wp&0xffff, wp>>16&0xffff)
			return 0
		case wmClose:
			if s.busy {
				return 0
			}
		case wmDestroy:
			call(user32.NewProc("PostQuitMessage"), 0)
			return 0
		}
		return call(procDefWindowProc, w, uintptr(msg), wp, lp)
	})
	px := s.px
	r := rect{0, 0, int32(px(460)), int32(px(356))}
	call(user32.NewProc("AdjustWindowRect"), uintptr(unsafe.Pointer(&r)), style, 0)
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	s.w = createWindow(0, class, "", style, max(0, (int(call(procSystemMetrics, 0))-w)/2), max(0, (int(call(procSystemMetrics, 1))-h)/2), w, h, 0, 0)

	s.fonts = [3]uintptr{makeFont(px(12), 400, 0, "Segoe UI"), makeFont(px(42), 400, 1, "Impact"), makeFont(px(12), 600, 0, "Segoe UI")}
	const ownerDraw, noPrefix, dropList, checkbox, defButton = 0xd, 0x80, 3, 3, 1
	add := func(id uintptr, class string, style uint32, x, y, w, h int) {
		s.items[id] = createWindow(0, class, "", wsChild|wsVisible|style, px(x), px(y), px(w), px(h), s.w, id)
		send(s.items[id], wmSetFont, s.fonts[0], 1)
	}
	add(idBanner, "STATIC", ownerDraw, 0, 0, 460, 112)
	add(idHello, "STATIC", noPrefix, 16, 124, 428, 68)
	add(idLabel, "STATIC", noPrefix, 16, 203, 80, 20)
	add(idLanguage, "COMBOBOX", wsTabStop|dropList, 100, 199, 130, 120)
	for i, id := range []uintptr{idAutostart, idDesktop, idOpen} {
		add(id, "BUTTON", wsTabStop|checkbox, 16, 232+i*24, 428, 22)
	}
	add(idInstall, "BUTTON", wsTabStop|defButton, 224, 316, 120, 28)
	add(idCancel, "BUTTON", wsTabStop, 352, 316, 92, 28)
	for _, l := range []string{"ru", "en"} {
		send(s.items[idLanguage], cbAdd, 0, uintptr(unsafe.Pointer(wide(T(l, "c.language."+l)))))
	}
	_, err := os.Stat(s.place.desktop)
	s.tick(idAutostart, !s.found || autostartOn())
	s.tick(idDesktop, !s.found || err == nil)
	s.tick(idOpen, true)
	s.relabel()
	call(procShowWindow, s.w, swShow)
	call(procSetForeground, s.w)
	call(user32.NewProc("SetFocus"), s.items[idInstall])
}

func (s *setupWindow) relabel() {
	action := "i.install"
	if s.found {
		action = "i.update"
	}
	setText(s.w, T(s.lang, "i.title"))
	setText(s.items[idHello], T(s.lang, "i.hello", s.place.dir))
	for id, key := range map[uintptr]string{idLabel: "o.language", idAutostart: "o.autostart", idDesktop: "i.desktop", idOpen: "i.open", idInstall: action, idCancel: "i.cancel"} {
		setText(s.items[id], T(s.lang, key))
	}
	send(s.items[idLanguage], cbSet, uintptr(slices.Index([]string{"ru", "en"}, s.lang)), 0)
	call(user32.NewProc("InvalidateRect"), s.items[idBanner], 0, 0)
}

func (s *setupWindow) tick(id uintptr, on bool) {
	const setCheck = 0xf1
	v := uintptr(0)
	if on {
		v = 1
	}
	send(s.items[id], setCheck, v, 0)
}

func (s *setupWindow) ticked(id uintptr) bool {
	const getCheck = 0xf0
	return send(s.items[id], getCheck, 0, 0) == 1
}

func (s *setupWindow) command(id, code uintptr) {
	const clicked, comboPicked = 0, 1
	switch {
	case s.busy:
	case id == idLanguage && code == comboPicked:
		s.lang = "ru"
		if send(s.items[idLanguage], cbGet, 0, 0) == 1 {
			s.lang = "en"
		}
		s.relabel()
	case id == idCancel && code == clicked:
		call(user32.NewProc("DestroyWindow"), s.w)
	case (id == idInstall || id == 1) && code == clicked: // 1 is the Enter key
		s.busy = true
		call(procEnableWindow, s.items[idInstall], 0)
		err := s.install()
		s.busy = false
		call(procEnableWindow, s.items[idInstall], 1)
		if err != nil {
			message(s.w, T(s.lang, "i.fail", err.Error()), mbError)
			return
		}
		exe := filepath.Join(s.place.dir, "switcher.exe")
		if s.ticked(idOpen) {
			c := exec.Command(exe, "-lang", s.lang)
			c.Dir = s.place.dir
			err = c.Start()
		}
		if err != nil || !s.ticked(idOpen) {
			message(s.w, T(s.lang, "i.done"), mbInfo)
		}
		call(user32.NewProc("DestroyWindow"), s.w)
	}
}

func (s *setupWindow) install() error {
	files, err := unpack(payload)
	if err != nil {
		return err
	}
	if err := closeRunning(s.lang); err != nil {
		return err
	}
	p := s.place
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	size := 0
	for name, data := range files {
		if err := putFile(filepath.Join(p.dir, name), data); err != nil {
			return err
		}
		size += len(data)
	}
	exe := filepath.Join(p.dir, "switcher.exe")
	if err := p.register(size); err != nil {
		return err
	}
	if err := makeShortcut(p.menu, exe); err != nil {
		return err
	}
	if s.ticked(idDesktop) {
		err = makeShortcut(p.desktop, exe)
	} else if err = os.Remove(p.desktop); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return err
	}
	return setAutostart(s.ticked(idAutostart), exe, filepath.Join(p.dir, settingsFile))
}

// unpack reads the files that are inside the installer.
func unpack(b []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(r) // also compares the checksum
		r.Close()
		if err != nil {
			return nil, err
		}
		files[filepath.Base(f.Name)] = data
	}
	if len(files["switcher.exe"]) == 0 {
		return nil, windows.ERROR_FILE_NOT_FOUND
	}
	return files, nil
}
