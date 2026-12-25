package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"
)

// The settings window: a list with ticks on the left, the description and the value of
// the selected line on the right. What it shows and saves is decided in settings.go.

const (
	idTabs = 100 + iota
	idHint
	idList
	idBox
	idBanner
	idName
	idText
	idLabel
	idEdit
	idCombo
	idUnit
	idSave
	idReset
	idUp
	idDown
	idAbout
	idTest
	idClose
)

type settingsWindow struct {
	a          *app
	w          uintptr
	items      map[uintptr]uintptr // control by id
	dpi        int
	font, bold uintptr
	big, small uintptr
	f, saved   *form
	tab        int
	rows       []line
	row        int
	shown      []string // second column, to change only what differs
	info       string
	filling    bool // our own changes are not the user's
	result     chan string

	testRunning bool
	looked      time.Time // at the routers
	scanned     time.Time
	here        string // the router in use
	blind       bool   // Windows does not tell what is in range
}

type rect struct{ Left, Top, Right, Bottom int32 }

type listItem struct {
	Mask            uint32
	Item, SubItem   int32
	State, Which    uint32
	Text            *uint16
	Max, Image      int32
	Param           uintptr
	Indent, GroupID int32
	Columns         uint32
	Cols, Fmt       uintptr
	Group           int32
}

type listColumn struct {
	Mask                                         uint32
	Fmt, Width                                   int32
	Text                                         *uint16
	Max, SubItem, Image, Order, Min, Def, Better int32
}

type notifyHeader struct {
	From, ID uintptr
	Code     uint32
}

type listChange struct {
	notifyHeader
	Item, SubItem     int32
	New, Old, Changed uint32
}

type drawItem struct {
	Type, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Rect                          rect
	Data                          uintptr
}

const (
	lvInsertItem = 0x104d
	lvDeleteAll  = 0x1009
	lvSetText    = 0x1074
	lvSetState   = 0x102b
	lvSetWidth   = 0x101e
	lvInsertCol  = 0x1061
	lvSetCol     = 0x1060
	lvSetStyle   = 0x1036
	lvVisible    = 0x1013
	lvSelected   = 3      // focused and selected
	lvTickMask   = 0xf000 // 1 = empty box, 2 = ticked, 0 = no box
	tcInsert     = 0x133e
	tcGet        = 0x130b
	tcSet        = 0x130c
	cbAdd        = 0x143
	cbReset      = 0x14b
	cbGet        = 0x147
	cbSet        = 0x14e
	emCue        = 0x1501
)

func (a *app) openSettings() {
	if a.settings != nil {
		bringToFront(a.settings.w)
		return
	}
	auto := autostartOn()
	s := &settingsWindow{a: a, items: map[uintptr]uintptr{}, dpi: systemDPI(), result: make(chan string, 1)}
	s.f = newForm(a.cfg, auto, listCards())
	s.routers()
	s.saved = s.f.clone()
	a.settings = s
	const class = appClass + "Settings"
	if !a.classReady {
		a.classReady = true
		controls := [2]uint32{8, 0xff}
		call(comctl32.NewProc("InitCommonControlsEx"), uintptr(unsafe.Pointer(&controls)))
		registerClass(class, func(w uintptr, msg uint32, wp, lp uintptr) uintptr {
			if s := a.settings; s != nil && (s.w == 0 || s.w == w) {
				if r, done := s.handle(msg, wp, lp); done {
					return r
				}
			}
			return call(procDefWindowProc, w, uintptr(msg), wp, lp)
		})
	}
	r := rect{0, 0, int32(s.px(880)), int32(s.px(580))}
	call(user32.NewProc("AdjustWindowRect"), uintptr(unsafe.Pointer(&r)), wsOverlappedWin, 0)
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	sw, sh := int(call(procSystemMetrics, 0)), int(call(procSystemMetrics, 1))
	s.w = createWindow(0, class, "", wsOverlappedWin, max(0, (sw-w)/2), max(0, (sh-h)/2), w, h, 0, 0)
	s.build()
	s.relabel()
	s.layout()
	call(procShowWindow, s.w, swShow)
	call(procSetForeground, s.w)
	call(user32.NewProc("SetFocus"), s.items[idList])
}

func (s *settingsWindow) px(n int) int { return n * s.dpi / 96 }

func (s *settingsWindow) t(key string, args ...string) string {
	return T(s.f.typed["language"], key, args...)
}

func (s *settingsWindow) build() {
	s.font, s.bold = makeFont(s.px(12), 400, 0, "Segoe UI"), makeFont(s.px(13), 700, 0, "Segoe UI")
	s.big, s.small = makeFont(s.px(42), 400, 1, "Impact"), makeFont(s.px(12), 600, 0, "Segoe UI")
	const (
		group, ownerDraw, noPrefix            = 7, 0xd, 0x80
		report, single, showSel, plainHeader  = 1, 4, 8, 0x8000
		multiline, autoScroll, readOnly       = 4, 0x80, 0x800
		dropList                              = 3
		clientEdge                            = 0x200
		checkboxes, fullRow, buffer, tipLabel = 4, 0x20, 0x10000, 0x4000
	)
	add := func(id uintptr, ex uint32, class string, style uint32) {
		h := createWindow(ex, class, "", wsChild|wsVisible|style, 0, 0, 0, 0, s.w, id)
		send(h, wmSetFont, s.font, 1)
		s.items[id] = h
	}
	add(idTabs, 0, "SysTabControl32", wsTabStop)
	add(idHint, 0, "STATIC", noPrefix)
	add(idList, clientEdge, "SysListView32", wsTabStop|report|single|showSel|plainHeader)
	add(idUp, 0, "BUTTON", wsTabStop)
	add(idDown, 0, "BUTTON", wsTabStop)
	add(idBox, 0, "BUTTON", group)
	add(idBanner, 0, "STATIC", ownerDraw)
	add(idName, 0, "STATIC", noPrefix)
	add(idText, clientEdge, "EDIT", wsTabStop|wsVScroll|multiline|readOnly)
	add(idLabel, 0, "STATIC", noPrefix)
	add(idEdit, clientEdge, "EDIT", wsTabStop|autoScroll)
	add(idCombo, 0, "COMBOBOX", wsTabStop|wsVScroll|dropList)
	add(idUnit, 0, "STATIC", noPrefix)
	for _, id := range []uintptr{idSave, idReset, idAbout, idTest, idClose} {
		add(id, 0, "BUTTON", wsTabStop)
	}
	send(s.items[idName], wmSetFont, s.bold, 1)
	style := uintptr(checkboxes | fullRow | buffer | tipLabel)
	send(s.items[idList], lvSetStyle, style, style)
	const tcPadding = 0x132b
	send(s.items[idTabs], tcPadding, 0, uintptr(s.px(4)<<16|s.px(9)))
	for i := range tabCount {
		item := struct {
			Mask, State, Which uint32
			Text               *uint16
			Max, Image         int32
			Param              uintptr
		}{Mask: 1, Text: wide("-")}
		send(s.items[idTabs], tcInsert, uintptr(i), uintptr(unsafe.Pointer(&item)))
	}
	for i := range 2 {
		c := listColumn{Mask: 2 | 4, Width: 100, Text: wide("")}
		send(s.items[idList], lvInsertCol, uintptr(i), uintptr(unsafe.Pointer(&c)))
	}
}

// relabel writes all texts anew, also after a change of the language.
func (s *settingsWindow) relabel() {
	setText(s.w, s.t("w.title"))
	for id, key := range map[uintptr]string{idBox: "w.box", idSave: "w.save", idReset: "w.reset", idAbout: "w.about", idTest: "w.test", idClose: "w.close"} {
		setText(s.items[id], s.t(key))
	}
	setText(s.items[idUp], "▲")
	setText(s.items[idDown], "▼")
	for i := range tabCount {
		const tcSetItem = 0x133d
		item := struct {
			Mask, State, Which uint32
			Text               *uint16
			Max, Image         int32
			Param              uintptr
		}{Mask: 1, Text: wide(s.t("w.tab" + string(rune('0'+i))))}
		send(s.items[idTabs], tcSetItem, uintptr(i), uintptr(unsafe.Pointer(&item)))
	}
	send(s.items[idEdit], emCue, 1, uintptr(unsafe.Pointer(wide(s.t("w.gwauto")))))
	s.fill()
}

// fill shows the lines of the current tab.
func (s *settingsWindow) fill() {
	s.filling = true
	list := s.items[idList]
	setText(s.items[idHint], s.t("w.hint"+string(rune('0'+s.tab))))
	first, second := "w.col", "w.value"
	if s.tab == tabNetworks {
		first, second = "w.net", "w.state"
	}
	if s.tab == tabRouters {
		first, second = "w.router", "w.state"
	}
	for i, key := range []string{first, second} {
		c := listColumn{Mask: 4, Text: wide(s.t(key))}
		send(list, lvSetCol, uintptr(i), uintptr(unsafe.Pointer(&c)))
	}
	send(list, lvDeleteAll, 0, 0)
	s.rows, s.shown = s.f.lines(s.tab), nil
	for i, l := range s.rows {
		name := l.key
		if l.opt != nil || l.key == autostartKey && !l.router && s.tab == tabProgram {
			name = s.t("o." + l.key)
		} else if name == "" {
			name = usbPort
		}
		item := listItem{Mask: 1, Item: int32(i), Text: wide(name)}
		send(list, lvInsertItem, 0, uintptr(unsafe.Pointer(&item)))
		s.setTick(i)
		s.shown = append(s.shown, "")
	}
	s.row = max(0, min(s.row, len(s.rows)-1))
	s.values()
	if len(s.rows) > 0 {
		item := listItem{State: lvSelected, Which: lvSelected}
		send(list, lvSetState, uintptr(s.row), uintptr(unsafe.Pointer(&item)))
		send(list, lvVisible, uintptr(s.row), 0)
	}
	s.filling = false
	s.pick()
}

func (s *settingsWindow) setTick(i int) {
	item := listItem{Which: lvTickMask}
	if l := s.rows[i]; l.tick && l.ticked {
		item.State = 2 << 12
	} else if l.tick {
		item.State = 1 << 12
	}
	was := s.filling
	s.filling = true
	send(s.items[idList], lvSetState, uintptr(i), uintptr(unsafe.Pointer(&item)))
	s.filling = was
}

// values refreshes the second column.
func (s *settingsWindow) values() {
	for i, l := range s.rows {
		v := s.f.value(l, s.f.typed["language"])
		if s.tab == tabNetworks {
			v, _ = s.network(l.key)
		}
		if l.router {
			v, _ = s.router(l.key)
		}
		if v != s.shown[i] {
			s.shown[i] = v
			item := listItem{Item: int32(i), SubItem: 1, Text: wide(v)}
			send(s.items[idList], lvSetText, uintptr(i), uintptr(unsafe.Pointer(&item)))
		}
	}
}

// network returns the state of a network in a few words and in detail.
func (s *settingsWindow) network(name string) (short, long string) {
	n := s.f.network(name)
	if n == nil {
		return s.t("inactive"), s.t("n.usb")
	}
	model, exists := s.f.models[name]
	snap := snapshot(name)
	var rest []string
	switch {
	case !exists && snap.Index == 0:
		return s.t("inactive"), s.t("n.missing")
	case snap.Up:
		short = s.t("active") + " (" + s.t("n.unchecked") + ")"
		if snap.GW = n.Gateway; snap.GW == "" {
			snap.GW = gateway(name, snap.Index)
		}
	default:
		short = status(&LinkState{Snap: snap, Known: true}, s.f.typed["language"])
	}
	switch {
	case !s.f.used(*n):
		rest = append(rest, "", s.t("n.unused"))
	case n.Auto && !snap.Up:
		rest = append(rest, "", s.t("n.auto"))
	}
	if m := s.a.m; m != nil {
		m.mu.Lock()
		for i := range m.Links {
			l := &m.Links[i]
			if l.Net.Interface != name || !s.f.used(*n) {
				continue
			}
			short = status(l, s.f.typed["language"])
			if l.Healthy {
				rest = append(rest, "", s.t("n.quality", figures(l)...))
			}
			rest = append(rest, s.t("n.speed", speed(l.Rx), speed(l.Tx)))
		}
		m.mu.Unlock()
	}
	long = model + "\n\n" + s.t("n.state") + ": " + short
	if snap.IP != "" {
		long += "\n" + s.t("n.address") + ": " + snap.IP + snap.Mask + "\n" + s.t("n.gateway") + ": " + snap.GW
	}
	if snap.MAC != "" {
		long += "\nMAC: " + snap.MAC
	}
	return short, strings.TrimSpace(long + "\n" + strings.Join(rest, "\n"))
}

// routers asks Windows about the Wi-Fi networks.
func (s *settingsWindow) routers() (found bool) {
	card := ""
	for _, c := range listCards() {
		if c.kind == kindWifi && (card == "" || c.ready) {
			card = c.name
		}
	}
	if s.looked = time.Now(); card == "" {
		return false
	}
	if time.Since(s.scanned) > scanAge {
		s.scanned = time.Now()
		scanRouters(card)
	}
	saved, err := savedRouters(card)
	if err != nil {
		return false
	}
	seen, err := seenRouters(card)
	s.blind = err != nil
	s.here, _ = currentRouter(card)
	return s.f.meetRouters(saved, seen)
}

// router returns the state of a router in a few words and in detail.
func (s *settingsWindow) router(name string) (short, long string) {
	x, _ := s.f.router(name)
	i := slices.IndexFunc(s.f.saved, func(o savedRouter) bool { return o.name == name })
	if x == nil {
		return "", ""
	}
	var rest []string
	signal := s.f.seen[name]
	switch {
	case i < 0:
		short = s.t("x.gone")
		rest = append(rest, s.t("x.password"))
	case name == s.here:
		short = s.t("x.here")
	case s.blind:
		short = s.t("x.blind")
	case signal > 0:
		short = s.t("x.near", fmt.Sprint(signal))
	default:
		short = s.t("x.far")
	}
	if i >= 0 && s.f.saved[i].open {
		rest = append(rest, s.t("x.open"))
	}
	if x.Off {
		rest = append(rest, s.t("x.off"))
	} else {
		rest = append(rest, s.t("x.order"))
	}
	if s.blind {
		rest = append(rest, s.t("x.location"))
	}
	return short, s.t("n.state") + ": " + short + "\n\n" + strings.Join(rest, "\n\n")
}

// states is called every second: the networks live their own life.
func (s *settingsWindow) states() {
	if all := listCards(); !s.testRunning && s.f.meet(all) {
		s.saved.meet(all) // it is not a change made by the user
		if s.tab == tabNetworks {
			if len(s.rows) > 0 {
				old := s.rows[s.row].key
				s.row = slices.IndexFunc(s.f.lines(s.tab), func(l line) bool { return l.key == old })
			}
			s.fill()
		}
	}
	if s.tab == tabRouters && time.Since(s.looked) > scanTime && !s.testRunning {
		before := s.f.changed(s.saved)
		if s.routers() {
			if !before { // it is not a change made by the user
				s.saved = s.f.clone()
			}
			s.fill()
		}
	}
	if s.tab != tabNetworks && s.tab != tabRouters || len(s.rows) == 0 {
		return
	}
	s.values()
	if !s.testRunning {
		_, long := s.network(s.rows[s.row].key)
		if s.tab == tabRouters {
			_, long = s.router(s.rows[s.row].key)
		}
		if s.info != "" {
			s.describe(long)
		}
	}
	call(user32.NewProc("InvalidateRect"), s.items[idBanner], 0, 0)
}

func (s *settingsWindow) describe(text string) {
	if text != s.info {
		s.info = text
		setText(s.items[idText], strings.ReplaceAll(text, "\n", "\r\n"))
	}
}

// pick shows the selected line on the right.
func (s *settingsWindow) pick() {
	if len(s.rows) == 0 {
		setText(s.items[idName], "")
		s.describe(" ")
		if s.tab == tabRouters {
			s.describe(s.t("x.none"))
		}
	}
	s.filling = true
	defer func() { s.filling = false }()
	edit, combo, unit := false, false, ""
	if len(s.rows) > 0 {
		l := s.rows[s.row]
		if n := s.f.network(l.key); s.tab == tabNetworks && n == nil {
			setText(s.items[idName], usbPort)
			s.describe(s.t("n.usb"))
		} else if s.tab == tabNetworks {
			setText(s.items[idName], l.key)
			_, long := s.network(l.key)
			s.describe(long)
			setText(s.items[idLabel], s.t("w.gateway"))
			setText(s.items[idEdit], n.Gateway)
			edit = true
		} else if l.router {
			setText(s.items[idName], l.key)
			_, long := s.router(l.key)
			s.describe(long)
		} else {
			setText(s.items[idName], s.t("o."+l.key))
			s.describe(s.t("h." + l.key))
			setText(s.items[idLabel], s.t("w.value"))
			switch o := l.opt; {
			case o == nil || o.flag != nil:
			case len(o.choice) > 0:
				combo = true
				box := s.items[idCombo]
				send(box, cbReset, 0, 0)
				for i, c := range o.choice {
					send(box, cbAdd, 0, uintptr(unsafe.Pointer(wide(s.t("c."+l.key+"."+c)))))
					if c == s.f.typed[l.key] {
						send(box, cbSet, uintptr(i), 0)
					}
				}
			default:
				edit = true
				setText(s.items[idEdit], s.f.typed[l.key])
				if o.unit != "" {
					unit = s.t(o.unit)
				}
			}
		}
		on := uintptr(1)
		if l.opt != nil && l.opt.off && !s.f.on[l.key] {
			on = 0
		}
		call(procEnableWindow, s.items[idEdit], on)
	}
	setText(s.items[idUnit], unit)
	visible := func(id uintptr, on bool) {
		mode := uintptr(swHide)
		if on {
			mode = swShow
		}
		call(procShowWindow, s.items[id], mode)
	}
	visible(idLabel, edit || combo)
	visible(idEdit, edit)
	visible(idCombo, combo)
	visible(idUnit, unit != "")
	visible(idUp, s.tab == tabNetworks || s.tab == tabRouters)
	visible(idDown, s.tab == tabNetworks || s.tab == tabRouters)
	visible(idReset, s.tab != tabNetworks)
	s.placeValue()
}

func (s *settingsWindow) place(id uintptr, x, y, w, h int) {
	const noZOrder, noActivate = 4, 16
	call(procSetWindowPos, s.items[id], 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), noZOrder|noActivate)
}

func (s *settingsWindow) size() (int, int) {
	var r rect
	call(procGetClientRect, s.w, uintptr(unsafe.Pointer(&r)))
	return int(r.Right), int(r.Bottom)
}

const (
	margin = 10
	rightW = 300
	bottom = 50
)

func (s *settingsWindow) layout() {
	w, h := s.size()
	if w == 0 || s.items[idClose] == 0 {
		return
	}
	px, m := s.px, s.px(margin)
	left := w - px(rightW) - 3*m
	s.place(idTabs, m, m, left, px(25))
	s.place(idHint, m+px(2), m+px(33), left-px(4), px(34))
	s.place(idList, m, m+px(70), left, h-px(bottom)-m-px(70))
	const scroll = 24
	send(s.items[idList], lvSetWidth, 0, uintptr((left-px(scroll))*58/100))
	send(s.items[idList], lvSetWidth, 1, uintptr((left-px(scroll))*42/100))

	x, in := left+2*m, left+2*m+px(12)
	inside := px(rightW - 24)
	s.place(idBox, x, m-px(4), px(rightW), h-px(bottom)-m+px(4))
	s.place(idBanner, in, m+px(18), inside, px(112))
	s.place(idName, in, m+px(138), inside, px(36))
	s.place(idText, in, m+px(176), inside, h-px(bottom)-m-px(176)-px(66))

	y, high := h-px(39), px(28)
	s.place(idSave, m, y, px(110), high)
	s.place(idReset, m+px(118), y, px(120), high)
	s.place(idUp, m+left-px(74), y, px(34), high)
	s.place(idDown, m+left-px(34), y, px(34), high)
	for i, id := range []uintptr{idAbout, idTest, idClose} {
		s.place(id, x+i*px(102), y, px(96), high)
	}
	s.placeValue()
	const invalidate, erase, children = 1, 4, 0x80
	call(user32.NewProc("RedrawWindow"), s.w, 0, 0, invalidate|erase|children)
}

// placeValue gives texts the whole width, and leaves place for the unit after numbers.
func (s *settingsWindow) placeValue() {
	w, h := s.size()
	if w == 0 {
		return
	}
	px := s.px
	in, inside, y := w-px(rightW)-px(margin)+px(12), px(rightW-24), h-px(bottom)-px(36)
	s.place(idLabel, in, y-px(20), inside, px(18))
	field := inside
	if len(s.rows) > 0 && s.rows[s.row].opt != nil && s.rows[s.row].opt.num != nil {
		field = px(90)
	}
	s.place(idEdit, in, y, field, px(24))
	s.place(idCombo, in, y, inside, px(200))
	s.place(idUnit, in+field+px(8), y+px(4), inside-field-px(8), px(18))
}

func (s *settingsWindow) handle(msg uint32, wp, lp uintptr) (uintptr, bool) {
	switch msg {
	case wmSize:
		s.layout()
	case wmMinMax:
		at[[5][2]int32](lp)[3] = [2]int32{int32(s.px(800)), int32(s.px(520))}
	case wmClose:
		s.close()
	case wmDrawItem:
		drawBanner(at[drawItem](lp), s.px, s.a.icon, s.big, s.small, strings.SplitN(s.a.tip, "\n", 2)[0])
		return 1, true
	case wmNotify:
		s.notify(lp)
	case wmCommand:
		s.command(wp&0xffff, wp>>16&0xffff)
	default:
		return 0, false
	}
	return 0, true
}

func (s *settingsWindow) notify(lp uintptr) {
	const tabChanged, itemChanged = 1<<32 - 551, 1<<32 - 101
	n := at[notifyHeader](lp)
	switch {
	case s.filling:
	case n.ID == idTabs && n.Code == tabChanged:
		s.tab, s.row = int(send(s.items[idTabs], tcGet, 0, 0)), 0
		s.fill()
	case n.ID == idList && n.Code == itemChanged:
		c := at[listChange](lp)
		i := int(c.Item)
		if i < 0 || i >= len(s.rows) {
			return
		}
		if tick := c.New & lvTickMask >> 12; tick != 0 && tick != c.Old&lvTickMask>>12 {
			if !s.rows[i].tick {
				s.setTick(i)
				return
			}
			s.f.tick(s.rows[i], tick == 2)
			s.rows = s.f.lines(s.tab)
			s.values()
			if i == s.row {
				s.pick()
			}
		}
		if c.New&^c.Old&2 != 0 {
			s.row = i
			s.pick()
		}
	}
}

func (s *settingsWindow) command(id, code uintptr) {
	const clicked, comboPicked, edited = 0, 1, 0x300
	if s.filling {
		return
	}
	switch {
	case id == idCancel && code == clicked, id == idClose && code == clicked:
		s.close()
	case id == idEdit && code == edited && len(s.rows) > 0:
		l, text := s.rows[s.row], getText(s.items[idEdit])
		if s.tab == tabNetworks {
			if l.key != "" {
				s.f.setGateway(l.key, text)
			}
			return
		}
		s.f.typed[l.key] = text
		s.values()
	case id == idCombo && code == comboPicked && len(s.rows) > 0:
		l := s.rows[s.row]
		if i := int(int32(send(s.items[idCombo], cbGet, 0, 0))); l.opt != nil && i >= 0 && i < len(l.opt.choice) {
			s.f.typed[l.key] = l.opt.choice[i]
			if l.key == "language" {
				s.relabel()
			}
			s.values()
		}
	case code != clicked:
	case id == idUp && s.tab == tabNetworks:
		s.row = s.f.move(s.row, -1)
		s.fill()
	case id == idDown && s.tab == tabNetworks:
		s.row = s.f.move(s.row, 1)
		s.fill()
	case id == idUp && s.tab == tabRouters:
		s.row = s.f.moveRouter(s.row, -1)
		s.fill()
	case id == idDown && s.tab == tabRouters:
		s.row = s.f.moveRouter(s.row, 1)
		s.fill()
	case id == idReset:
		s.f.reset(s.tab)
		s.fill()
	case id == idSave:
		s.save()
	case id == idTest:
		s.test()
	case id == idAbout:
		how := s.t("w.npcap")
		if npcapMissing() {
			how = s.t("nonpcap")
		}
		message(s.w, s.t("w.aboutme", appVersion, how, filepath.Dir(s.a.path)), mbInfo)
	}
}

// complain opens the wrong setting and tells what is wrong.
func (s *settingsWindow) complain(err error) {
	var p *problem
	if errors.As(err, &p) {
		for tab := range tabCount {
			for i, l := range s.f.lines(tab) {
				if l.key == p.key && !l.router || p.key == "" && tab == tabNetworks {
					s.tab, s.row = tab, i
					send(s.items[idTabs], tcSet, uintptr(tab), 0)
					s.fill()
					message(s.w, err.Error(), mbWarning)
					return
				}
			}
		}
	}
	message(s.w, err.Error(), mbWarning)
}

func (s *settingsWindow) save() bool {
	c, err := s.f.finish()
	if err != nil {
		s.complain(err)
		return false
	}
	if !s.f.enough() && message(s.w, s.t("w.one"), mbQuestion|mbYesNo) != idYes {
		return false
	}
	if s.f.autostart != s.saved.autostart && !s.a.setAutostart(s.w, s.f.autostart) {
		s.f.autostart = s.saved.autostart
		s.fill()
		return false
	}
	if err := saveConfig(s.a.path, c); err != nil {
		message(s.w, s.t("error", err.Error()), mbError)
		return false
	}
	s.saved = s.f.clone()
	s.a.apply(c)
	setText(s.items[idHint], s.t("w.saved"))
	return true
}

// close asks about unsaved changes; false means that the user stays in the window.
func (s *settingsWindow) close() bool {
	if s.f.changed(s.saved) {
		switch message(s.w, s.t("w.ask"), mbQuestion|mbYesNoCancel) {
		case idYes:
			if !s.save() {
				return false
			}
		case idNo:
		default:
			return false
		}
	}
	s.a.settings = nil
	call(user32.NewProc("DestroyWindow"), s.w)
	for _, f := range []uintptr{s.font, s.bold, s.big, s.small} {
		call(procDeleteObject, f)
	}
	return true
}

func (s *settingsWindow) autostartChanged(on bool) {
	s.f.autostart, s.saved.autostart = on, on
	s.fill()
}

// test checks the networks with the settings from the window, saved or not.
func (s *settingsWindow) test() {
	c, err := s.f.finish()
	if err != nil {
		s.complain(err)
		return
	}
	s.testRunning = true
	call(procEnableWindow, s.items[idTest], 0)
	setText(s.items[idName], s.t("w.result"))
	s.describe(s.t("w.testing"))
	go func() {
		text := tryNetworks(c)
		select {
		case <-s.result:
		default:
		}
		s.result <- text
		call(procPostMessage, s.a.w, msgTested, 0, 0)
	}()
}

func (s *settingsWindow) tested() {
	select {
	case text := <-s.result:
		s.testRunning = false
		call(procEnableWindow, s.items[idTest], 1)
		setText(s.items[idName], s.t("w.result"))
		s.describe(text)
		s.info = "" // stays until another line is selected
	default:
	}
}

// drawBanner draws the picture with the icon and the name, and one line of text under them.
func drawBanner(d *drawItem, px func(int) int, icon, big, small uintptr, state string) {
	if d.ID != idBanner {
		return
	}
	r := d.Rect
	brush := func(c uintptr) uintptr { return call(gdi32.NewProc("CreateSolidBrush"), c) }
	fill := func(r rect, c uintptr) {
		b := brush(c)
		call(user32.NewProc("FillRect"), d.DC, uintptr(unsafe.Pointer(&r)), b)
		call(procDeleteObject, b)
	}
	// Colors are 0xBBGGRR. The background gets darker towards the edges.
	for y := r.Top; y < r.Bottom; y++ {
		k := uintptr(18 + 30*(y-r.Top)/max(1, r.Bottom-r.Top))
		fill(rect{r.Left, y, r.Right, y + 1}, (k+10)<<16|k<<8|(k-6))
	}
	call(gdi32.NewProc("SetBkMode"), d.DC, 1)
	text := func(font uintptr, s string, r rect, c uintptr) {
		const oneLine, center, middle, ellipsis, noPrefix = 0x20, 1, 4, 0x8000, 0x800
		old := call(procSelectObject, d.DC, font)
		call(procSetTextColor, d.DC, c)
		call(procDrawText, d.DC, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), oneLine|center|middle|ellipsis|noPrefix)
		call(procSelectObject, d.DC, old)
	}
	const normal = 3
	size := px(52)
	call(user32.NewProc("DrawIconEx"), d.DC, uintptr(int(r.Left)+px(12)), uintptr(int(r.Top)+px(18)),
		iconOfSize(icon, uintptr(size)), uintptr(size), uintptr(size), 0, 0, normal)
	word := rect{r.Left + int32(px(68)), r.Top + int32(px(12)), r.Right - int32(px(6)), r.Top + int32(px(76))}
	shadow := word
	shadow.Left, shadow.Top, shadow.Right, shadow.Bottom = word.Left+2, word.Top+3, word.Right+2, word.Bottom+3
	text(big, "SWITCHER", shadow, 0x101060)
	text(big, "SWITCHER", word, 0x28a0ff)
	line := r
	line.Top = r.Bottom - int32(px(28))
	fill(rect{line.Left, line.Top, line.Right, line.Top + 1}, 0x28a0ff)
	text(small, state, line, 0xffffff)
}
