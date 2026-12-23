package main

import (
	"runtime"
	"time"
)

// Row is one line of the packet list: a captured packet or an event of switcher itself.
type Row struct {
	No    int
	Time  time.Time
	Iface string
	Event *Event // nil for packets
	Link  int
	Data  []byte
	Size  int // length on the wire, may exceed len(Data)
	Sum   Summary
}

const snapLen = 1600 // bytes kept from each packet

// maxRows limits the memory: routers have little of it.
var maxRows = 4000

func init() {
	if runtime.GOARCH == "amd64" {
		maxRows = 20000
	}
}

// addRow appends a row; m.mu must be held. When the list is full the oldest packets go
// first; events and the selected packet stay. The old slice is left as is: the screen may still be using it.
func (m *Monitor) addRow(r *Row) {
	m.count++
	r.No = m.count
	if len(m.Rows) >= maxRows {
		drop := maxRows / 4
		kept := make([]*Row, 0, maxRows)
		for _, old := range m.Rows {
			if drop > 0 && old.Event == nil && old.No != m.Selected {
				drop--
				continue
			}
			kept = append(kept, old)
		}
		if len(kept) >= maxRows {
			kept = kept[maxRows/4:]
		}
		m.Rows = kept
	}
	m.Rows = append(m.Rows, r)
}

// packet is what a source returns; empty Data means that nothing came for a while.
type packet struct {
	Data []byte
	Size int
	Time time.Time
	Link int
}

type source interface {
	next() (packet, error)
	close()
}

// captureAll follows the settings: which networks are in use and whether to capture.
func (m *Monitor) captureAll(stop <-chan struct{}) {
	running := map[string]chan struct{}{}
	defer func() {
		for _, ch := range running {
			close(ch)
		}
	}()
	changed, forget := m.Watch()
	defer forget()
	for {
		want := map[string]bool{}
		m.mu.Lock()
		if m.Cfg.Capture {
			for _, l := range m.Links {
				want[l.Net.Interface] = true
			}
		}
		for name := range m.CapState {
			if !want[name] {
				delete(m.CapState, name)
			}
		}
		m.mu.Unlock()
		for name := range want {
			if running[name] == nil {
				running[name] = make(chan struct{})
				go m.Capture(name, running[name])
			}
		}
		for name, ch := range running {
			if !want[name] {
				close(ch)
				delete(running, name)
			}
		}
		select {
		case <-stop:
			return
		case <-changed:
		}
	}
}

// Capture shows the traffic of one interface until stop is closed. Packets stay in
// memory only and are never written to the log.
func (m *Monitor) Capture(name string, stop <-chan struct{}) {
	for {
		if s := snapshot(name); s.Up {
			src, err := openSource(s)
			if err == nil {
				m.captureState(name, "")
				err = m.read(name, s, src, stop)
				src.close()
			}
			if err != nil {
				m.captureState(name, err.Error())
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (m *Monitor) captureState(name, problem string) {
	m.mu.Lock()
	m.CapState[name] = problem
	m.mu.Unlock()
}

func (m *Monitor) read(name string, s Snap, src source, stop <-chan struct{}) error {
	checked := time.Now()
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		p, err := src.next()
		if err != nil {
			return err
		}
		if len(p.Data) > 0 && !m.Paused.Load() {
			r := &Row{Time: p.Time, Iface: name, Link: p.Link, Data: p.Data, Size: p.Size}
			r.Sum, _ = dissect(p.Link, p.Data, false)
			m.mu.Lock()
			m.Packets++
			m.addRow(r)
			m.mu.Unlock()
		}
		if time.Since(checked) > 3*time.Second {
			checked = time.Now()
			if now := snapshot(name); !now.Up || now.IP != s.IP || now.Index != s.Index {
				return nil // the address changed: open again
			}
		}
	}
}
