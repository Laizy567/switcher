//go:build !phone

package main

import "os"

// The icon near the clock, the settings window and autostart exist only on Windows.
const (
	hasTray      = false
	hasAutostart = false
)

func setupConsole(_, _ *os.File) func() { return func() {} }

func explainCrash()               {}
func attachConsole()              {}
func showWindow()                 {}
func uninstall()                  {}
func runTray(_, _ string, _ bool) {}
