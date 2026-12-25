//go:build !phone

package main

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/term"
)

// runUI draws the screen until the user leaves it or quit is closed.
func runUI(m *Monitor, input, output *os.File, quit <-chan struct{}) error {
	in := int(input.Fd())
	if !term.IsTerminal(in) {
		return fmt.Errorf("no terminal, use -daemon / нет терминала, используйте -daemon")
	}
	restoreConsole := setupConsole(input, output)
	defer restoreConsole()
	old, err := term.MakeRaw(in)
	if err != nil {
		return err
	}
	defer term.Restore(in, old)
	// 22t and 23t save and restore the title of the terminal window.
	output.WriteString("\x1b[22;0t\x1b]0;" + appName + "\x07\x1b[?1049h\x1b[?25l\x1b[2J")
	defer output.WriteString(reset + "\x1b[?25h\x1b[?1049l\x1b[23;0t")

	stop := make(chan struct{})
	defer close(stop)
	go m.captureAll(stop)

	keys := make(chan string)
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := input.Read(buf)
			if err != nil {
				close(keys)
				return
			}
			keys <- string(buf[:n])
		}
	}()

	v := newView()
	changed, forget := m.Watch()
	defer forget()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	lastW, lastH := 0, 0
	for {
		w, h, err := term.GetSize(int(output.Fd()))
		if err != nil {
			w, h = 80, 24
		}
		if w != lastW || h != lastH {
			output.WriteString(reset + "\x1b[2J")
			lastW, lastH = w, h
		}
		output.WriteString(v.render(m, w, h))

		select {
		case <-quit:
			return nil
		case <-changed:
		case <-tick.C:
		case s, ok := <-keys:
			if !ok {
				return nil
			}
			for _, k := range splitKeys(s) {
				if v.key(m, k) {
					return nil
				}
			}
		}
	}
}
