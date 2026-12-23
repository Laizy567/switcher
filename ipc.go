package main

import (
	"encoding/json"
	"io"
	"slices"
	"sync"
	"time"
)

// On Windows the monitor window is a separate process, so that closing it does not stop
// the program. They talk through the window's stdin and stdout, which nobody else can open.

type update struct {
	Cfg    Config
	Links  []LinkState
	Ports  []LinkState
	Active int
	Pinned string
	Events []pastEvent
	Show   bool // come to the front
}

type pastEvent struct {
	At time.Time
	*Event
}

// update collects the state and the events after number last.
func (m *Monitor) update(last int) (update, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := update{Cfg: m.Cfg, Links: slices.Clone(m.Links), Ports: m.Ports, Active: m.Active, Pinned: m.Pinned}
	for _, r := range m.Rows {
		if r.No > last && r.Event != nil {
			u.Events = append(u.Events, pastEvent{r.Time, r.Event})
		}
	}
	return u, m.count
}

// apply makes the monitor in the window look like the one in the main program.
func (m *Monitor) apply(u update) {
	m.mu.Lock()
	m.Cfg, m.Links, m.Ports, m.Active, m.Pinned = u.Cfg, u.Links, u.Ports, u.Active, u.Pinned
	for _, e := range u.Events {
		m.addRow(eventRow(e.Event, e.At))
	}
	m.mu.Unlock()
	m.notify()
}

// serveWindow feeds the window and passes its commands to do. It returns when the
// window closes.
func serveWindow(m *Monitor, r io.Reader, w io.Writer, show <-chan struct{}, do func(command)) {
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for d := json.NewDecoder(r); ; {
			var c command
			if d.Decode(&c) != nil {
				return
			}
			do(c)
		}
	}()
	changed, forget := m.Watch()
	defer forget()
	e := json.NewEncoder(w)
	last, front := 0, false
	for {
		var u update
		u, last = m.update(last)
		u.Show = front
		if e.Encode(u) != nil {
			return
		}
		front = false
		select {
		case <-changed:
		case <-show:
			front = true
		case <-gone:
			return
		}
	}
}

// connectWindow is the other end: it returns a monitor that mirrors the main program,
// and a channel that is closed when that program exits.
func connectWindow(r io.Reader, w io.Writer, show func()) (*Monitor, <-chan struct{}, error) {
	d := json.NewDecoder(r)
	var first update
	if err := d.Decode(&first); err != nil {
		return nil, nil, err
	}
	m := NewMonitor(first.Cfg)
	m.apply(first)
	var mu sync.Mutex
	e := json.NewEncoder(w)
	m.remote = func(c command) {
		mu.Lock()
		defer mu.Unlock()
		e.Encode(c)
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			var u update
			if d.Decode(&u) != nil {
				return
			}
			m.apply(u)
			if u.Show {
				show()
			}
		}
	}()
	return m, gone, nil
}
