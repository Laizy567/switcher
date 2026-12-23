//go:build !setup

package main

// The ordinary program: the installer is in setup_windows.go.
const isSetup = false

func runSetup() {}
