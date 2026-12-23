package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// What the installer (setup_windows.go) puts into Windows, and how it is taken out again.

// Files next to switcher.exe.
const (
	readmeFile   = "README.txt"
	licencesFile = "LICENSES.txt"
	settingsFile = "switcher.json"
)

// place is everything that an installed copy occupies.
type place struct {
	dir     string // the program itself
	menu    string // shortcut in the Start menu
	desktop string // shortcut on the desktop
	root    windows.Handle
	key     string // record for the Windows list of programs
}

func installPlace() (p place, err error) {
	folder := func(id *windows.KNOWNFOLDERID, name string) string {
		dir, e := windows.KnownFolderPath(id, 0)
		if err == nil {
			err = e
		}
		return filepath.Join(dir, name)
	}
	p = place{
		dir:     folder(windows.FOLDERID_ProgramFiles, appName),
		menu:    folder(windows.FOLDERID_CommonPrograms, appName+".lnk"),
		desktop: folder(windows.FOLDERID_PublicDesktop, appName+".lnk"),
		root:    windows.HKEY_LOCAL_MACHINE,
		key:     `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + appName,
	}
	return p, err
}

// register adds the program to the Windows list, where it can be removed from.
func (p place) register(size int) error {
	const readWrite, text, number = 0x20006, 1, 4
	var k windows.Handle
	if code := call(advapi32.NewProc("RegCreateKeyExW"), uintptr(p.root), uintptr(unsafe.Pointer(wide(p.key))), 0, 0, 0, readWrite, 0,
		uintptr(unsafe.Pointer(&k)), 0); code != 0 {
		return syscall.Errno(code)
	}
	defer windows.RegCloseKey(k)
	exe := filepath.Join(p.dir, "switcher.exe")
	set := func(name string, kind uintptr, data unsafe.Pointer, size int) error {
		if code := call(advapi32.NewProc("RegSetValueExW"), uintptr(k), uintptr(unsafe.Pointer(wide(name))), 0, kind, uintptr(data), uintptr(size)); code != 0 {
			return syscall.Errno(code)
		}
		return nil
	}
	for _, v := range [][2]string{{"DisplayName", appName}, {"DisplayVersion", appVersion}, {"DisplayIcon", exe},
		{"InstallLocation", p.dir}, {"UninstallString", `"` + exe + `" -uninstall`}} {
		s := windows.StringToUTF16(v[1])
		if err := set(v[0], text, unsafe.Pointer(&s[0]), len(s)*2); err != nil {
			return err
		}
	}
	for name, v := range map[string]uint32{"EstimatedSize": uint32(size / 1024), "NoModify": 1, "NoRepair": 1} {
		if err := set(name, number, unsafe.Pointer(&v), 4); err != nil {
			return err
		}
	}
	return nil
}

// installed returns the folder of the installed copy, or nothing.
func (p place) installed() string {
	var k windows.Handle
	if windows.RegOpenKeyEx(p.root, wide(p.key), 0, windows.KEY_READ, &k) != nil {
		return ""
	}
	defer windows.RegCloseKey(k)
	var b [1024]uint16
	size := uint32(unsafe.Sizeof(b) - 2) // the last zero stays
	if windows.RegQueryValueEx(k, wide("InstallLocation"), nil, nil, (*byte)(unsafe.Pointer(&b[0])), &size) != nil {
		return ""
	}
	return windows.UTF16ToString(b[:])
}

func (p place) unregister() error {
	const view64 = 0x100
	code := call(advapi32.NewProc("RegDeleteKeyExW"), uintptr(p.root), uintptr(unsafe.Pointer(wide(p.key))), view64, 0)
	if code != 0 && syscall.Errno(code) != windows.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(code)
	}
	return nil
}

// closeRunning asks the running program to exit and waits until it has put the routes back.
func closeRunning(lang string) error {
	w := findApp()
	if w == 0 {
		return nil
	}
	var pid uint32
	call(user32.NewProc("GetWindowThreadProcessId"), w, uintptr(unsafe.Pointer(&pid)))
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	call(procPostMessage, w, wmClose, 0, 0)
	if r, _ := windows.WaitForSingleObject(h, 30000); r != windows.WAIT_OBJECT_0 {
		return errors.New(T(lang, "i.running"))
	}
	return nil
}

// patiently repeats an attempt for a few seconds: the monitor window closes a moment
// later than the program, and until then its file is in use.
func patiently(f func() error) (err error) {
	for range 20 {
		if err = f(); err == nil || os.IsNotExist(err) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

// putFile replaces a file in one step.
func putFile(path string, data []byte) error {
	if err := os.WriteFile(path+".new", data, 0o644); err != nil {
		return err
	}
	err := patiently(func() error { return os.Rename(path+".new", path) })
	if err != nil {
		os.Remove(path + ".new")
	}
	return err
}

// comObject is a Windows object: its first field leads to the table of its functions.
type comObject struct{ methods *[32]uintptr }

//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return syscall.Errno(uint32(r))
	}
	return nil
}

// makeShortcut creates a .lnk file. The numbers are places in the tables of the
// IShellLinkW and IPersistFile interfaces.
func makeShortcut(path, target string) error {
	const queryInterface, release, setDescription, setDir, setPath, save, inProcess = 0, 2, 7, 9, 20, 6, 1
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()
	tail := [8]byte{0xc0, 7: 0x46}
	class, shellLink, persistFile := windows.GUID{Data1: 0x21401, Data4: tail}, windows.GUID{Data1: 0x214f9, Data4: tail}, windows.GUID{Data1: 0x10b, Data4: tail}
	var link, file *comObject
	if r := call(ole32.NewProc("CoCreateInstance"), uintptr(unsafe.Pointer(&class)), 0, inProcess, uintptr(unsafe.Pointer(&shellLink)), uintptr(unsafe.Pointer(&link))); int32(r) < 0 {
		return syscall.Errno(uint32(r))
	}
	defer link.call(release)
	for method, s := range map[int]string{setPath: target, setDir: filepath.Dir(target), setDescription: appName} {
		if err := link.call(method, uintptr(unsafe.Pointer(wide(s)))); err != nil {
			return err
		}
	}
	if err := link.call(queryInterface, uintptr(unsafe.Pointer(&persistFile)), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer file.call(release)
	return file.call(save, uintptr(unsafe.Pointer(wide(path))), 1)
}

// uninstall is what Windows runs from its list of programs.
func uninstall() {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	settings := filepath.Join(dir, settingsFile)
	lang := chooseLanguage(settings)
	p, err := installPlace()
	if err != nil || !strings.EqualFold(p.installed(), dir) {
		message(0, T(lang, "i.notours"), mbInfo)
		return
	}
	if checkPrivileges() != nil {
		if relaunchAsAdmin() != nil {
			message(0, T(lang, "i.noadmin"), mbInfo)
		}
		return
	}
	if message(0, T(lang, "i.remove"), mbQuestion|mbYesNo) != idYes {
		return
	}
	files := []string{readmeFile, licencesFile}
	if _, err := os.Stat(settings); err == nil && message(0, T(lang, "i.removeset"), mbQuestion|mbYesNo|mbDefault2) == idYes {
		files = append(files, settingsFile, settingsFile+".new", "switcher.log", "switcher.log.1")
	}
	err = closeRunning(lang)
	if err == nil {
		err = p.remove(exe, files)
	}
	if err != nil {
		message(0, T(lang, "i.removefail", err.Error()), mbError)
		return
	}
	message(0, T(lang, "i.removed"), mbInfo)
	deleteLater(exe)
}

// remove undoes the installation; the running switcher.exe itself is left for deleteLater.
func (p place) remove(exe string, files []string) error {
	var problems []error
	if strings.Contains(strings.ToLower(taskText()), strings.ToLower(p.dir)) {
		problems = append(problems, setAutostart(false, exe, ""))
	}
	paths := []string{p.menu, p.desktop}
	for _, name := range files {
		paths = append(paths, filepath.Join(p.dir, name))
	}
	for _, path := range paths {
		if err := os.Remove(path); !os.IsNotExist(err) {
			problems = append(problems, err)
		}
	}
	problems = append(problems, p.unregister())
	return errors.Join(problems...)
}

// deleteLater removes the program's file and its folder, if nothing else is in it. A
// program cannot delete itself while it runs, so a hidden cmd does it two seconds later.
func deleteLater(exe string) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	c := exec.Command(filepath.Join(system, "cmd.exe"))
	c.Dir = system // a folder cannot be removed while it is somebody's current one
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true,
		CmdLine: `cmd /D /S /C "ping -n 3 127.0.0.1 >nul & del /F /Q "` + exe + `" & rmdir "` + filepath.Dir(exe) + `""`}
	c.Start()
}
