package main

import (
	"os"

	"golang.org/x/sys/windows"
)

const (
	hasTray      = true
	hasAutostart = true
)

// setupConsole enables colors and arrow keys in the Windows console.
func setupConsole(input, output *os.File) func() {
	out, in := windows.Handle(output.Fd()), windows.Handle(input.Fd())
	var om, im uint32
	windows.GetConsoleMode(out, &om)
	windows.GetConsoleMode(in, &im)
	windows.SetConsoleMode(out, om|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	windows.SetConsoleMode(in, im|windows.ENABLE_VIRTUAL_TERMINAL_INPUT)
	return func() {
		windows.SetConsoleMode(out, om)
		windows.SetConsoleMode(in, im)
	}
}

func openConsole() (input, output *os.File, err error) {
	if input, err = os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		output, err = os.OpenFile("CONOUT$", os.O_RDWR, 0)
	}
	return input, output, err
}

// attachConsole lets -list, -daemon and errors print to the console the program was
// started from: switcher.exe is a window program, so Windows does not connect them.
func attachConsole() {
	if t, err := windows.GetFileType(windows.Handle(os.Stdout.Fd())); err == nil && t != windows.FILE_TYPE_UNKNOWN {
		return // a console, a file or a pipe is already there
	}
	const parent = 1<<32 - 1
	if call(kernel32.NewProc("AttachConsole"), parent) == 0 {
		return
	}
	if _, out, err := openConsole(); err == nil {
		os.Stdout, os.Stderr = out, out
	}
}

// showWindow is the monitor window: a console of its own, connected to the main program.
func showWindow() {
	m, gone, err := connectWindow(os.Stdin, os.Stdout, bringConsole)
	if err != nil {
		return
	}
	call(kernel32.NewProc("AllocConsole"))
	in, out, err := openConsole()
	if err != nil {
		message(0, err.Error(), mbError)
		return
	}
	call(kernel32.NewProc("SetConsoleTitleW"), str(appName))
	if w := consoleWindow(); w != 0 {
		for size, metric := range map[uintptr]uintptr{0: smCxSmIcon, 1: smCxIcon} {
			call(user32.NewProc("SendMessageW"), w, wmSetIcon, size, loadIcon(iconApp, metric))
		}
	}
	bringConsole()
	do := m.remote
	m.remote = func(c command) {
		if c.Do == "settings" {
			// Only the window in front may let another one take its place.
			call(user32.NewProc("AllowSetForegroundWindow"), asfwAny)
		}
		do(c)
	}
	if err := runUI(m, in, out, gone); err != nil {
		message(0, err.Error(), mbError)
	}
}

// consoleWindow finds the visible window. With Windows Terminal the console has a hidden
// window of its own, which belongs to the visible one.
func consoleWindow() uintptr {
	const rootOwner = 3
	w := call(kernel32.NewProc("GetConsoleWindow"))
	if top := call(user32.NewProc("GetAncestor"), w, rootOwner); top != 0 {
		return top
	}
	return w
}

func bringConsole() {
	if w := consoleWindow(); w != 0 {
		bringToFront(w)
	}
}
