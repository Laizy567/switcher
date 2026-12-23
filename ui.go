package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
)

// Colors follow Wireshark: a light sheet, and packets tinted by protocol.
const (
	reset    = "\x1b[0m"
	bar      = "\x1b[0;38;5;16;48;5;250m"
	title    = "\x1b[0;38;5;16;48;5;247m"
	titleOn  = "\x1b[0;1;38;5;231;48;5;24m"
	paper    = "\x1b[0;38;5;16;48;5;255m"
	dim      = "\x1b[0;38;5;242;48;5;255m"
	selOn    = "\x1b[0;38;5;231;48;5;25m"
	selOff   = "\x1b[0;38;5;16;48;5;110m"
	good     = "\x1b[0;38;5;22;48;5;255m"
	bad      = "\x1b[0;1;38;5;124;48;5;255m"
	filterOK = "\x1b[0;38;5;16;48;5;157m"
	filterNo = "\x1b[0;38;5;16;48;5;217m"
	alarm    = "\x1b[0;1;38;5;231;48;5;124m"
	switched = "\x1b[0;1;38;5;16;48;5;220m"
	restored = "\x1b[0;38;5;231;48;5;28m"
	own      = "\x1b[0;38;5;16;48;5;152m"
	resetTCP = "\x1b[0;38;5;228;48;5;124m"
	synTCP   = "\x1b[0;38;5;16;48;5;248m"
	tcpColor = "\x1b[0;38;5;16;48;5;189m"
	udpColor = "\x1b[0;38;5;16;48;5;195m"
	webColor = "\x1b[0;38;5;16;48;5;194m"
	arpColor = "\x1b[0;38;5;16;48;5;230m"
	icmColor = "\x1b[0;38;5;16;48;5;225m"
)

func rowColor(r *Row) string {
	has := func(p string) bool { return strings.Contains(r.Sum.Layers, " "+p+" ") }
	switch {
	case r.Event != nil:
		switch r.Event.Kind {
		case "FAIL", "ERROR":
			return alarm
		case "SWITCH":
			return switched
		case "OK":
			return restored
		}
		return own
	case has("malformed"):
		return alarm
	case has("http"):
		return webColor
	case has("tcp") && r.Sum.Flags&tcpRST != 0:
		return resetTCP
	case has("tcp") && r.Sum.Flags&(tcpSYN|tcpFIN) != 0:
		return synTCP
	case has("tcp"):
		return tcpColor
	case has("udp"):
		return udpColor
	case has("icmp"), has("icmpv6"):
		return icmColor
	case has("arp"):
		return arpColor
	}
	return paper
}

// fit cuts or pads a string to exactly w characters.
func fit(s string, w int) string {
	// Names and command output must not inject terminal control codes.
	s = strings.Map(func(r rune) rune {
		if r < 32 || (r >= 127 && r < 160) {
			return ' '
		}
		return r
	}, s)
	n := utf8.RuneCountInString(s)
	if n > w {
		return string([]rune(s)[:w])
	}
	return s + strings.Repeat(" ", w-n)
}

const (
	paneList = iota
	paneTree
	paneBytes
)

// view is the state of the screen.
type view struct {
	rows   []*Row // rows that match the filter, as last drawn
	idx    int    // selected row in rows
	sel    int    // its number, which survives trimming and filtering
	follow bool
	top    int

	pane    int
	nodes   []Node // visible lines of the details tree
	node    int
	nodeTop int
	open    map[string]bool
	hexTop  int
	hexMax  int

	filter string
	match  matcher
	typing bool
	input  string
}

func newView() *view { return &view{follow: true, open: map[string]bool{}} }

func (v *view) setFilter(s string) bool {
	f, err := parseFilter(s)
	if err != nil {
		return false
	}
	v.filter, v.match = strings.TrimSpace(s), f
	return true
}

func eventInfo(e *Event, lang string) string {
	return "[" + e.Kind + "] " + T(lang, e.Key, e.Args...)
}

// details returns the bytes of a row and the full tree that explains them.
func details(r *Row, lang string) ([]byte, []Node) {
	at := r.Time.Format("2006-01-02 15:04:05.000000")
	if r.Event == nil {
		n := len(r.Data)
		_, nodes := dissect(r.Link, r.Data, true)
		return r.Data, append([]Node{
			{0, n, "frame", fmt.Sprintf("Frame %d: %d bytes on wire, %d bytes captured, %s", r.No, r.Size, n, r.Iface)},
			{0, 0, "", "Interface: " + r.Iface},
			{0, 0, "", "Arrival Time: " + at},
			{0, n, "", fmt.Sprintf("Frame Length: %d bytes", r.Size)},
		}, nodes...)
	}
	e, text := r.Event, ""
	nodes := []Node{{0, 0, "switcher", fmt.Sprintf("Switcher record %d: %s", r.No, eventInfo(e, lang))}, {0, 0, "", "Time: " + at}}
	for _, f := range [][2]string{{"Event", e.Kind}, {"Interface", e.Iface}, {"IP Address", e.Snap.IP + e.Snap.Mask}, {"Gateway", e.Snap.GW}, {"MAC Address", e.Snap.MAC}, {"Info", T(lang, e.Key, e.Args...)}} {
		nodes = append(nodes, Node{len(text), len(f[1]), "", f[0] + ": " + f[1]})
		text += f[1] + " "
	}
	nodes[0].Len = len(text)
	return []byte(text), nodes
}

// render draws the whole screen: packet list, details and bytes, as Wireshark does.
func (v *view) render(m *Monitor, w, h int) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	lang := m.Cfg.Language
	if w < 80 || h < 24 {
		return reset + "\x1b[H\x1b[2J" + T(lang, "small")
	}
	var out []string
	add := func(style, s string) { out = append(out, style+fit(s, w)) }

	mode := "AUTO"
	if m.Pinned != "" {
		mode = "MANUAL"
	}
	add(titleOn, fmt.Sprintf(" SWITCHER  [%s] [%s]  %s", strings.ToUpper(lang), mode, time.Now().Format("15:04:05")))
	if v.typing {
		add(bar, " "+T(lang, "typing"))
		style := filterOK
		if _, err := parseFilter(v.input); err != nil {
			style = filterNo
		}
		add(style, " "+T(lang, "filter")+": "+v.input+"_")
	} else {
		menu := "menu"
		if m.remote != nil {
			menu = "menuwin"
		}
		add(bar, " "+T(lang, menu))
		if v.filter != "" {
			add(filterOK, " "+T(lang, "filter")+": "+v.filter)
		} else {
			add(dim, " "+T(lang, "filter")+": "+T(lang, "nofilter"))
		}
	}
	shown := min(len(m.Links)+len(m.Ports), h-20)
	v.networks(m, add, w, shown)

	// The list gets half of the free space, the details and the bytes share the rest.
	free := h - 7 - shown
	hexH := max(4, min(free/5, 16))
	treeH := max(5, free*3/10)
	listH := free - hexH - treeH

	v.list(m, add, w, listH)
	var data []byte
	var all []Node
	if v.idx >= 0 {
		data, all = details(v.rows[v.idx], lang)
	}
	v.tree(add, all, T(lang, "details"), treeH)
	out = append(out, v.bytes(data, T(lang, "bytes"), w, hexH)...)

	share := 0.0
	if len(m.Rows) > 0 {
		share = float64(len(v.rows)) * 100 / float64(len(m.Rows))
	}
	style, state := captureText(m)
	add(style, fmt.Sprintf(" %s: %d | %s: %d (%.1f%%) | %s", T(lang, "packets"), m.Packets, T(lang, "shown"), len(v.rows), share, state))
	// No newline after the last row, so the screen does not scroll.
	return "\x1b[H" + strings.Join(out, reset+"\r\n") + reset
}

func captureText(m *Monitor) (string, string) {
	lang := m.Cfg.Language
	if !m.Cfg.Capture {
		return bar, T(lang, "capoff")
	}
	if m.Paused.Load() {
		return switched, T(lang, "cappause")
	}
	if npcapMissing() {
		return switched, T(lang, "nonpcap")
	}
	var on, failed []string
	for name, problem := range m.CapState {
		if problem == "" {
			on = append(on, name)
		} else {
			failed = append(failed, problem)
		}
	}
	sort.Strings(on)
	if len(on) > 0 {
		return bar, T(lang, "capon", strings.Join(on, ", "))
	}
	if len(failed) > 0 {
		return alarm, T(lang, "capfail", strings.ReplaceAll(failed[0], "\n", "; "))
	}
	return bar, T(lang, "wait")
}

// condition tells whether a network is connected, and in what way it has no internet.
func condition(l *LinkState, lang string) (state, trouble string) {
	switch {
	case !l.Known:
		return T(lang, "wait"), ""
	case l.Healthy && l.Poor:
		return T(lang, "active"), T(lang, "poor")
	case l.Healthy:
		return T(lang, "active"), ""
	case l.Snap.Up:
		return T(lang, "active"), T(lang, "r.lost")
	case l.Snap.Link:
		return T(lang, "active"), T(lang, "noaddress")
	}
	return T(lang, "inactive"), ""
}

// status is the condition together with the ping: active (ping 10 ms).
func status(l *LinkState, lang string) string {
	state, note := condition(l, lang)
	if l.Healthy {
		ping := T(lang, "n.ping", figures(l)[0])
		if note != "" {
			ping += ", "
		}
		note = ping + note
	}
	if note == "" {
		return state
	}
	return state + " (" + note + ")"
}

func (v *view) networks(m *Monitor, add func(style, s string), w, shown int) {
	for i := range shown {
		var l *LinkState
		no, mark, style, rate, addr := "-", " ", dim, "", "-"
		if i < len(m.Links) {
			l, no, style = &m.Links[i], fmt.Sprint(i+1), paper
			if l.Known {
				style = bad
			}
		} else {
			l = &m.Ports[i-len(m.Links)]
		}
		state, figs := condition(l, m.Cfg.Language)
		if l.Healthy {
			if l.Poor {
				state += ", " + figs
			}
			figs = fmt.Sprintf("%.0fms ~%.0f %d%%", ms(l.RTT), ms(l.Jitter), l.Loss)
			if style = good; l.Poor {
				style = switched
			}
		}
		if i == m.Active {
			mark = "*"
		}
		if l.Snap.IP != "" {
			addr = l.Snap.IP + l.Snap.Mask + " -> " + l.Snap.GW
		}
		if w >= 110 {
			rate = fit("↓"+speed(l.Rx)+" ↑"+speed(l.Tx), 16)
		}
		add(style, fmt.Sprintf(" %s %s %s %s %s %s%s", mark, no, fit(l.Net.Interface, 17), fit(state, 13), fit(figs, 13), rate, addr))
	}
}

func (v *view) list(m *Monitor, add func(style, s string), w, height int) {
	lang := m.Cfg.Language
	v.rows = m.Rows
	if v.match != nil {
		v.rows = nil
		for _, r := range m.Rows {
			if v.match(r) {
				v.rows = append(v.rows, r)
			}
		}
	}
	// Find the selected row again: the list may have been trimmed or filtered.
	v.idx = len(v.rows) - 1
	if !v.follow {
		v.idx = min(v.idx, sort.Search(len(v.rows), func(i int) bool { return v.rows[i].No >= v.sel }))
	}
	noW := 5
	if v.idx >= 0 {
		v.sel = v.rows[v.idx].No
		noW = max(noW, len(fmt.Sprint(v.rows[len(v.rows)-1].No)))
	}
	m.Selected = 0
	if !v.follow {
		m.Selected = v.sel
	}
	v.top = min(v.top, max(0, v.idx))
	v.top = max(v.top, v.idx-height+1, 0)
	v.top = min(v.top, max(0, len(v.rows)-height))

	clock, addrW := "15:04:05", 15
	if w >= 100 {
		clock, addrW = "15:04:05.000", 17
	}
	if w >= 130 {
		addrW = 25
	}
	line := func(no, at, src, dst, proto, size, info string) string {
		return fmt.Sprintf(" %-*s %s %s %s %s %5s %s", noW, no, fit(at, len(clock)), fit(src, addrW), fit(dst, addrW), fit(proto, 8), size, info)
	}
	head := title
	if v.pane == paneList {
		head = titleOn
	}
	add(head, line("No.", T(lang, "time"), T(lang, "src"), T(lang, "dst"), T(lang, "proto"), T(lang, "len"), T(lang, "info")))
	for i := v.top; i < v.top+height; i++ {
		if i >= len(v.rows) {
			add(paper, "")
			continue
		}
		r := v.rows[i]
		style, size, info := rowColor(r), fmt.Sprint(r.Size), r.Sum.Info
		if r.Event != nil {
			size, info = "", eventInfo(r.Event, lang)
		}
		if i == v.idx {
			style = selOff
			if v.pane == paneList {
				style = selOn
			}
		}
		add(style, line(fmt.Sprint(r.No), r.Time.Format(clock), r.Sum.Src, r.Sum.Dst, r.Sum.Proto, size, info))
	}
}

func (v *view) tree(add func(style, s string), all []Node, label string, height int) {
	v.nodes = nil
	layer := ""
	for _, n := range all {
		if n.Layer != "" {
			layer = n.Layer
		}
		if n.Layer != "" || v.open[layer] {
			v.nodes = append(v.nodes, n)
		}
	}
	v.node = max(0, min(v.node, len(v.nodes)-1))
	v.nodeTop = max(min(v.nodeTop, v.node), v.node-height+1, 0)
	v.nodeTop = min(v.nodeTop, max(0, len(v.nodes)-height))

	head := title
	if v.pane == paneTree {
		head = titleOn
	}
	add(head, " "+label)
	for i := v.nodeTop; i < v.nodeTop+height; i++ {
		if i >= len(v.nodes) {
			add(paper, "")
			continue
		}
		n, text, style := v.nodes[i], "", paper
		switch {
		case n.Layer == "":
			text = "       " + n.Text
		case v.open[n.Layer]:
			text = " [-] " + n.Text
		default:
			text = " [+] " + n.Text
		}
		if i == v.node && v.pane != paneList {
			style = selOff
			if v.pane == paneTree {
				style = selOn
			}
		}
		add(style, text)
	}
}

func (v *view) bytes(data []byte, label string, w, height int) []string {
	lo, hi := 0, 0
	if v.pane != paneList && v.node < len(v.nodes) {
		lo, hi = v.nodes[v.node].Off, v.nodes[v.node].Off+v.nodes[v.node].Len
	}
	v.hexMax = max(0, (len(data)+15)/16-height)
	if v.pane == paneTree && lo < hi && (lo/16 < v.hexTop || lo/16 >= v.hexTop+height) {
		v.hexTop = lo / 16
	}
	v.hexTop = max(0, min(v.hexTop, v.hexMax))
	head := title
	if v.pane == paneBytes {
		head = titleOn
	}
	out := []string{head + fit(" "+label, w)}
	for i := range height {
		out = append(out, hexLine(data, (v.hexTop+i)*16, lo, hi, w))
	}
	return out
}

// hexLine shows 16 bytes; those from lo to hi belong to the selected field.
func hexLine(data []byte, off, lo, hi, w int) string {
	if off >= len(data) {
		return paper + strings.Repeat(" ", w)
	}
	var sb strings.Builder
	last := ""
	put := func(style, s string) {
		if style != last {
			sb.WriteString(style)
			last = style
		}
		sb.WriteString(s)
	}
	style := func(marked bool) string {
		if marked {
			return selOn
		}
		return paper
	}
	marked := func(i int) bool { return i >= lo && i < hi && i < len(data) }
	put(dim, fmt.Sprintf(" %04x ", off))
	for i := off; i < off+16; i++ {
		gap := " "
		if i == off+8 {
			gap = "  "
		}
		put(style(i > off && marked(i-1) && marked(i)), gap)
		if i < len(data) {
			put(style(marked(i)), fmt.Sprintf("%02x", data[i]))
		} else {
			put(paper, "  ")
		}
	}
	put(paper, "   ")
	for i := off; i < off+16; i++ {
		c := byte(' ')
		if i < len(data) {
			if c = data[i]; c < 32 || c > 126 {
				c = '.'
			}
		}
		put(style(marked(i)), string(rune(c)))
	}
	put(paper, strings.Repeat(" ", max(0, w-74)))
	return sb.String()
}

// splitKeys separates keys that arrived together, for example when one is held down.
func splitKeys(s string) []string {
	var keys []string
	for s != "" {
		_, n := utf8.DecodeRuneInString(s)
		if len(s) > 2 && s[0] == 27 && (s[1] == '[' || s[1] == 'O') {
			n = 3
			for n < len(s) && (s[n-1] < 64 || s[n-1] > 126) {
				n++
			}
		}
		keys = append(keys, s[:n])
		s = s[n:]
	}
	return keys
}

func (v *view) move(d int) {
	switch v.pane {
	case paneList:
		if len(v.rows) > 0 {
			v.idx = max(0, min(len(v.rows)-1, v.idx+d))
			v.sel, v.follow, v.hexTop = v.rows[v.idx].No, false, 0
		}
	case paneTree:
		v.node = max(0, min(len(v.nodes)-1, v.node+d))
	case paneBytes:
		v.hexTop = max(0, min(v.hexMax, v.hexTop+d))
	}
}

// fold opens or closes the layer under the cursor.
func (v *view) fold(want func(open bool) bool) {
	if v.pane != paneTree || v.node >= len(v.nodes) {
		return
	}
	for v.nodes[v.node].Layer == "" {
		if want(true) {
			return // a field has nothing to open
		}
		v.node--
	}
	l := v.nodes[v.node].Layer
	v.open[l] = want(v.open[l])
}

// key handles one key and reports whether to quit.
func (v *view) key(m *Monitor, k string) bool {
	if k == "\x03" {
		return true
	}
	if v.typing {
		switch {
		case k == "\r" || k == "\n":
			v.typing = !v.setFilter(v.input)
		case k == "\x1b":
			v.typing = false
		case k == "\x7f" || k == "\b":
			_, n := utf8.DecodeLastRuneInString(v.input)
			v.input = v.input[:len(v.input)-n]
		case k[0] >= 32 && len(v.input) < 200:
			v.input += k
		}
		return false
	}
	switch strings.ToLower(k) {
	case "q", "й":
		return true
	case "l", "д":
		m.mu.Lock()
		lang := m.Cfg.Language
		m.mu.Unlock()
		if lang == "en" {
			m.Do(command{"lang", "ru"})
		} else {
			m.Do(command{"lang", "en"})
		}
	case "s", "ы":
		m.Do(command{Do: "settings"})
	case "b", "и":
		m.pinNext()
	case "a", "ф":
		m.Do(command{Do: "auto"})
	case "f", "а", "/":
		v.typing, v.input = true, v.filter
	case "e", "у":
		if v.filter == "switcher" {
			v.setFilter("")
		} else {
			v.setFilter("switcher")
		}
	case " ":
		m.Paused.Store(!m.Paused.Load())
	case "\x1b":
		if v.pane != paneList {
			v.pane = paneList
		} else {
			v.setFilter("")
		}
	case "\t":
		// Stop following new packets, or the one being studied would run away.
		v.pane, v.follow = (v.pane+1)%3, v.follow && v.pane == paneBytes
	case "\r", "\n":
		if v.pane == paneList {
			v.pane, v.follow = paneTree, false
		} else {
			v.fold(func(open bool) bool { return !open })
		}
	case "\x1b[c", "\x1boc": // right
		v.fold(func(bool) bool { return true })
	case "\x1b[d", "\x1bod": // left
		v.fold(func(bool) bool { return false })
	case "\x1b[a", "\x1boa":
		v.move(-1)
	case "\x1b[b", "\x1bob":
		v.move(1)
	case "\x1b[5~":
		v.move(-10)
	case "\x1b[6~":
		v.move(10)
	case "\x1b[h", "\x1b[1~", "\x1boh":
		v.move(-1 << 30)
	case "\x1b[f", "\x1b[4~", "\x1bof":
		v.move(1 << 30)
		v.follow = v.follow || v.pane == paneList
	}
	return false
}

// pinNext chooses by hand the network after the current one.
func (m *Monitor) pinNext() {
	m.mu.Lock()
	name := ""
	if n := len(m.Links); n > 0 {
		name = m.Links[(m.Active+1)%n].Net.Interface
	}
	m.mu.Unlock()
	m.Do(command{"pin", name})
}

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
