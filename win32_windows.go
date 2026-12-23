package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The few parts of the Windows interface that the icon and the settings window need.

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")

	procDefWindowProc  = user32.NewProc("DefWindowProcW")
	procSendMessage    = user32.NewProc("SendMessageW")
	procPostMessage    = user32.NewProc("PostMessageW")
	procCreateWindow   = user32.NewProc("CreateWindowExW")
	procSetWindowPos   = user32.NewProc("SetWindowPos")
	procSetWindowText  = user32.NewProc("SetWindowTextW")
	procShowWindow     = user32.NewProc("ShowWindow")
	procEnableWindow   = user32.NewProc("EnableWindow")
	procGetClientRect  = user32.NewProc("GetClientRect")
	procIsDialogMsg    = user32.NewProc("IsDialogMessageW")
	procSetForeground  = user32.NewProc("SetForegroundWindow")
	procSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procShellNotify    = shell32.NewProc("Shell_NotifyIconW")
	procAppendMenu     = user32.NewProc("AppendMenuW")
	procSelectObject   = gdi32.NewProc("SelectObject")
	procDeleteObject   = gdi32.NewProc("DeleteObject")
	procCreateFont     = gdi32.NewProc("CreateFontW")
	procSetTextColor   = gdi32.NewProc("SetTextColor")
	procDrawText       = user32.NewProc("DrawTextW")
	procLoadImage      = user32.NewProc("LoadImageW")
	procRegisterWindow = user32.NewProc("RegisterWindowMessageW")
)

const (
	wmDestroy       = 0x02
	wmSize          = 0x05
	wmClose         = 0x10
	wmQueryEnd      = 0x11
	wmEndSession    = 0x16
	wmMinMax        = 0x24
	wmDrawItem      = 0x2b
	wmSetFont       = 0x30
	wmNotify        = 0x4e
	wmSetIcon       = 0x80
	wmCommand       = 0x111
	wmTimer         = 0x113
	wmLButtonUp     = 0x202
	wmRButtonUp     = 0x205
	wmApp           = 0x8000
	wsChild         = 0x40000000
	wsVisible       = 0x10000000
	wsTabStop       = 0x10000
	wsVScroll       = 0x200000
	wsOverlappedWin = 0xcf0000

	swHide, swShow, swRestore = 0, 5, 9
	smCxIcon, smCxSmIcon      = 11, 49
	asfwAny                   = 1<<32 - 1

	mbError, mbWarning, mbInfo, mbQuestion = 0x10, 0x30, 0x40, 0x20
	mbYesNo, mbYesNoCancel, mbDefault2     = 4, 3, 0x100
	idCancel, idYes, idNo                  = 2, 6, 7

	iconApp, iconGood, iconBackup, iconBad = 1, 2, 3, 4 // numbers in tools/icon
)

// call runs a Windows function. Pointers passed as uintptr(unsafe.Pointer(p)) in the
// arguments stay valid during the call.
//
//go:uintptrescapes
func call(p *windows.LazyProc, args ...uintptr) uintptr {
	r, _, _ := p.Call(args...)
	return r
}

// kept holds short constant texts: Windows gets their addresses as plain numbers.
var kept = map[string]*uint16{}

// str returns the address of a text that never changes, such as a class name.
func str(s string) uintptr {
	if kept[s] == nil {
		kept[s], _ = windows.UTF16PtrFromString(s)
	}
	return uintptr(unsafe.Pointer(kept[s]))
}

func wide(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p = new(uint16)
	}
	return p
}

// at turns a message parameter into a pointer.
func at[X any](p uintptr) *X { return *(**X)(unsafe.Pointer(&p)) }

func send(w uintptr, msg uint32, wp, lp uintptr) uintptr {
	return call(procSendMessage, w, uintptr(msg), wp, lp)
}

func module() uintptr {
	var h windows.Handle
	windows.GetModuleHandleEx(0, nil, &h)
	return uintptr(h)
}

func loadIcon(id, metric uintptr) uintptr { return iconOfSize(id, call(procSystemMetrics, metric)) }

var icons = map[[2]uintptr]uintptr{}

// iconOfSize loads every icon once and keeps it.
func iconOfSize(id, size uintptr) uintptr {
	key := [2]uintptr{id, size}
	if icons[key] == 0 {
		const icon = 1
		icons[key] = call(procLoadImage, module(), id, icon, size, size, 0)
	}
	return icons[key]
}

func setText(w uintptr, s string) {
	call(procSetWindowText, w, uintptr(unsafe.Pointer(wide(s))))
}

func getText(w uintptr) string {
	n := call(user32.NewProc("GetWindowTextLengthW"), w)
	b := make([]uint16, n+1)
	call(user32.NewProc("GetWindowTextW"), w, uintptr(unsafe.Pointer(&b[0])), n+1)
	return windows.UTF16ToString(b)
}

func message(owner uintptr, text string, flags uint32) int32 {
	const front = 0x10000
	r, _ := windows.MessageBox(windows.HWND(owner), wide(text), wide(appName), flags|front)
	return r
}

func bringToFront(w uintptr) {
	if call(user32.NewProc("IsIconic"), w) != 0 {
		call(procShowWindow, w, swRestore)
	}
	call(procSetForeground, w)
}

// systemLanguage follows Windows until the user chooses a language.
func systemLanguage() string {
	const primary, russian = 0x3ff, 0x19
	if call(kernel32.NewProc("GetUserDefaultUILanguage"))&primary == russian {
		return "ru"
	}
	return "en"
}

// chooseLanguage takes the language from the settings file, if there is one.
func chooseLanguage(settings string) string {
	if c, err := loadConfig(settings); !os.IsNotExist(err) {
		return c.Language
	}
	return systemLanguage()
}

// systemDPI is 96 at the usual scale of the screen, 144 at 150%.
func systemDPI() int {
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		return int(call(p))
	}
	return 96
}

func makeFont(height, weight, italic int, face string) uintptr {
	const anyCharset, clearType = 1, 5
	return call(procCreateFont, uintptr(-height), 0, 0, 0, uintptr(weight), uintptr(italic), 0, 0, anyCharset, 0, 0, clearType, 0,
		uintptr(unsafe.Pointer(wide(face))))
}

type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	IconSm                             uintptr
}

// registerClass connects a kind of windows with the function that handles its messages.
func registerClass(name string, proc func(w uintptr, msg uint32, wp, lp uintptr) uintptr) {
	const arrow, buttonFace = 32512, 15
	c := windowClass{Proc: windows.NewCallback(proc), Instance: module(), Name: wide(name),
		Icon: loadIcon(iconApp, smCxIcon), IconSm: loadIcon(iconApp, smCxSmIcon),
		Cursor: call(user32.NewProc("LoadCursorW"), 0, arrow), Background: buttonFace + 1}
	c.Size = uint32(unsafe.Sizeof(c))
	call(user32.NewProc("RegisterClassExW"), uintptr(unsafe.Pointer(&c)))
}

func createWindow(ex uint32, class, text string, style uint32, x, y, w, h int, parent, id uintptr) uintptr {
	r, _, err := procCreateWindow.Call(uintptr(ex), uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))), uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, id, module(), 0)
	if r == 0 && parent == 0 {
		// Without its main window the program would keep running unseen.
		panic(fmt.Sprintf("CreateWindowEx %s: %v", class, err))
	}
	return r
}

// explainCrash shows an unexpected error with the place in the code where it happened: a
// window program has no console, so without this it would just disappear.
func explainCrash() {
	if r := recover(); r != nil {
		text, closed := crashText(r), make(chan struct{})
		// On a thread of its own: here the broken window would get messages and fail again.
		runtime.LockOSThread()
		go func() {
			message(0, T(systemLanguage(), "crash", text), mbError)
			close(closed)
		}()
		<-closed
		os.Exit(2)
	}
}

func crashText(r any) string {
	text := fmt.Sprintf("%v\n\nSwitcher %s, Windows %s", r, appVersion, windowsVersion())
	pc := make([]uintptr, 40)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	for {
		f, more := frames.Next()
		if p, _, _ := strings.Cut(f.Function, "."); p == "main" || p == "switcher" { // the second in tests
			text += fmt.Sprintf("\n%s:%d", filepath.Base(f.File), f.Line)
		}
		if !more {
			return text
		}
	}
}

func windowsVersion() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

type windowMessage struct {
	Window  uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	X, Y    int32
	_       uint32
}

// messageLoop runs until the program quits. dialog returns the window whose controls
// the Tab key goes through, or 0.
func messageLoop(dialog func() uintptr) {
	get, translate, dispatch := user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	var m windowMessage
	for int32(call(get, uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		if d := dialog(); d != 0 && call(procIsDialogMsg, d, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		call(translate, uintptr(unsafe.Pointer(&m)))
		call(dispatch, uintptr(unsafe.Pointer(&m)))
	}
}

type notifyIcon struct {
	Size           uint32
	Window         uintptr
	ID, Flags, Msg uint32
	Icon           uintptr
	Tip            [128]uint16
	State, Mask    uint32
	Info           [256]uint16
	Version        uint32
	InfoTitle      [64]uint16
	InfoFlags      uint32
	Guid           windows.GUID
	BalloonIcon    uintptr
}

// put copies a text into a fixed field, cutting it if it is too long.
func put(dst []uint16, s string) {
	src := windows.StringToUTF16(s)
	n := copy(dst[:len(dst)-1], src)
	dst[n] = 0
}
