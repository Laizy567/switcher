// Draws the icon and packs it, with the program's name and version, into a .syso file
// that the Go linker puts into switcher.exe. Run from the project folder after a change:
//
//	go run ./tools/icon
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"unicode/utf16"
)

const (
	name    = "Switcher"
	version = "2.3.0.0"
)

// versionParts is the same number in the form that Windows shows in the file's properties.
var versionParts = func() (p [4]uint16) {
	if _, err := fmt.Sscanf(version, "%d.%d.%d.%d", &p[0], &p[1], &p[2], &p[3]); err != nil {
		panic(err)
	}
	return p
}()

// The program's own icon, then those near the clock: the main network works, a backup
// one works, no internet.
var grounds = []color.NRGBA{{0, 95, 135, 255}, {20, 125, 60, 255}, {190, 105, 0, 255}, {165, 25, 25, 255}}

// The new look of the controls, sharp text on large screens and long file names. The
// spaces after asInvoker leave room for requireAdministrator, see tools/build.
const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="Switcher" version="` + version + `" processorArchitecture="amd64"/>
  <dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="amd64" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker"            uiAccess="false"/></requestedPrivileges></security></trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings><dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware><longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware></windowsSettings></application>
</assembly>`

type point struct{ x, y float64 }

func dist(p, a, b point) float64 { // from p to the segment ab
	dx, dy := b.x-a.x, b.y-a.y
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = max(0, min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/l))
	}
	return math.Hypot(p.x-a.x-t*dx, p.y-a.y-t*dy)
}

func along(a, b point, t float64) point { return point{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t} }

// draw shows a fork: the upper path ends with a cross, the lower one carries the traffic.
func draw(size int, ground color.NRGBA) *image.NRGBA {
	from, failed, backup := point{.23, .5}, point{.76, .25}, point{.76, .75}
	node, line, thin, arm := .115, .05, .042, .095
	if size <= 24 { // bolder, or it blurs
		node, line, thin, arm = .14, .07, .06, .11
	}
	white, red, yellow := color.NRGBA{255, 255, 255, 255}, color.NRGBA{255, 125, 110, 255}, color.NRGBA{255, 215, 0, 255}
	at := func(p point) color.NRGBA {
		const r = .2
		corner := math.Hypot(max(r-p.x, p.x-1+r, 0), max(r-p.y, p.y-1+r, 0))
		switch {
		case corner > r:
			return color.NRGBA{}
		case dist(p, from, from) < node:
			return white
		case dist(p, backup, backup) < node, dist(p, from, backup) < line:
			return yellow
		case dist(p, from, along(from, failed, .5)) < thin,
			dist(p, point{failed.x - arm, failed.y - arm}, point{failed.x + arm, failed.y + arm}) < thin,
			dist(p, point{failed.x - arm, failed.y + arm}, point{failed.x + arm, failed.y - arm}) < thin:
			return red
		}
		return ground
	}
	const n = 8 // samples per side of a pixel, for smooth edges
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			var r, g, b, a int
			for i := range n * n {
				c := at(point{(float64(x) + (float64(i%n)+.5)/n) / float64(size), (float64(y) + (float64(i/n)+.5)/n) / float64(size)})
				if c.A > 0 {
					r, g, b, a = r+int(c.R), g+int(c.G), b+int(c.B), a+1
				}
			}
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(a * 255 / (n * n))})
			}
		}
	}
	return img
}

func le(parts ...any) []byte {
	var b bytes.Buffer
	for _, p := range parts {
		if err := binary.Write(&b, binary.LittleEndian, p); err != nil {
			panic(err)
		}
	}
	return b.Bytes()
}

// encode gives the picture as Windows icons store it: PNG for the largest one and
// a bitmap with an empty mask for the rest.
func encode(img *image.NRGBA) []byte {
	size := img.Rect.Dx()
	if size == 256 {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			panic(err)
		}
		return b.Bytes()
	}
	out := le(uint32(40), int32(size), int32(size*2), uint16(1), uint16(32), [6]uint32{})
	for y := size - 1; y >= 0; y-- {
		for x := range size {
			c := img.NRGBAAt(x, y)
			out = append(out, c.B, c.G, c.R, c.A)
		}
	}
	return append(out, make([]byte, (size+31)/32*4*size)...)
}

func pad(b []byte, n int) []byte { return append(b, make([]byte, (n-len(b)%n)%n)...) }

func wide(s string) []byte { return le(append(utf16.Encode([]rune(s)), 0)) }

// block is one element of the version resource.
func block(key string, text bool, value []byte, children ...[]byte) []byte {
	n, kind := len(value), uint16(0)
	if text {
		n, kind = n/2, 1
	}
	b := pad(append(le(uint16(0), uint16(n), kind), wide(key)...), 4)
	b = append(b, value...)
	for _, c := range children {
		b = append(pad(b, 4), c...)
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	return b
}

func versionInfo() []byte {
	hi, lo := uint32(versionParts[0])<<16|uint32(versionParts[1]), uint32(versionParts[2])<<16|uint32(versionParts[3])
	fixed := le([13]uint32{0xfeef04bd, 0x10000, hi, lo, hi, lo, 0x3f, 0, 0x40004, 1, 0, 0, 0})
	var strings [][]byte
	for _, s := range [][2]string{{"FileDescription", name}, {"FileVersion", version}, {"InternalName", "switcher"},
		{"OriginalFilename", "switcher.exe"}, {"ProductName", name}, {"ProductVersion", version}} {
		strings = append(strings, block(s[0], true, wide(s[1])))
	}
	return block("VS_VERSION_INFO", false, fixed,
		block("StringFileInfo", true, nil, block("040904b0", true, nil, strings...)),
		block("VarFileInfo", true, nil, block("Translation", false, le(uint16(0x409), uint16(0x4b0)))))
}

type resource struct {
	kind, id uint32
	data     []byte
}

// syso builds an object file with a single resource section. The resources must be
// sorted by kind and id.
func syso(list []resource) []byte {
	type group struct {
		kind  uint32
		items []resource
	}
	var groups []group
	for _, r := range list {
		if len(groups) == 0 || groups[len(groups)-1].kind != r.kind {
			groups = append(groups, group{kind: r.kind})
		}
		g := &groups[len(groups)-1]
		g.items = append(g.items, r)
	}
	const dirSize, entrySize, leafSize, subdir, english = 16, 8, 16, 1 << 31, 0x409
	dir := func(n int) []byte { return le([3]uint32{}, uint16(0), uint16(n)) }

	// Order: root, kinds, languages, leaves, data.
	kindsAt := dirSize + entrySize*len(groups)
	langsAt := kindsAt + dirSize*len(groups) + entrySize*len(list)
	leavesAt := langsAt + (dirSize+entrySize)*len(list)
	dataAt := leavesAt + leafSize*len(list)

	root, kinds, langs, leaves, data, relocs := dir(len(groups)), []byte{}, []byte{}, []byte{}, []byte{}, []byte{}
	i := 0
	for _, g := range groups {
		root = append(root, le(g.kind, uint32(kindsAt+len(kinds))|subdir)...)
		kinds = append(kinds, dir(len(g.items))...)
		for _, r := range g.items {
			kinds = append(kinds, le(r.id, uint32(langsAt+len(langs))|subdir)...)
			langs = append(append(langs, dir(1)...), le(uint32(english), uint32(leavesAt+len(leaves)))...)
			const addr32nb = 3
			relocs = append(relocs, le(uint32(leavesAt+len(leaves)), uint32(0), uint16(addr32nb))...)
			leaves = append(leaves, le(uint32(dataAt+len(data)), uint32(len(r.data)), uint32(0), uint32(0))...)
			data = pad(append(data, r.data...), 8)
			i++
		}
	}
	// dataAt is a multiple of 8, because every table before it is.
	section := bytes.Join([][]byte{root, kinds, langs, leaves, data}, nil)

	const headers = 20 + 40
	relocsAt := headers + len(section)
	out := le(uint16(0x8664), uint16(1), uint32(0), uint32(relocsAt+len(relocs)), uint32(1), uint16(0), uint16(0))
	out = append(out, le([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), uint32(len(section)), uint32(headers),
		uint32(relocsAt), uint32(0), uint16(i), uint16(0), uint32(0x40000040))...)
	out = append(append(out, section...), relocs...)
	// One symbol for the section, then an empty string table.
	return append(out, le([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint16(1), uint16(0), uint8(3), uint8(0), uint32(4))...)
}

func main() {
	const icon, groupIcon, versionKind, manifestKind = 3, 14, 16, 24
	var list, groups []resource
	var ico []byte
	for n, ground := range grounds {
		sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
		if n > 0 {
			sizes = []int{16, 20, 24, 32, 40, 48, 64, 96}
		}
		header := le(uint16(0), uint16(1), uint16(len(sizes)))
		file, group := bytes.Clone(header), bytes.Clone(header)
		var pictures []byte
		for _, s := range sizes {
			d := encode(draw(s, ground))
			entry := le(uint8(s), uint8(s), uint16(0), uint16(1), uint16(32), uint32(len(d))) // 256 is stored as 0
			file = append(append(file, entry...), le(uint32(6+16*len(sizes)+len(pictures)))...)
			pictures = append(pictures, d...)
			list = append(list, resource{icon, uint32(len(list) + 1), d})
			group = append(append(group, entry...), le(uint16(len(list)))...)
		}
		groups = append(groups, resource{groupIcon, uint32(n + 1), group})
		if n == 0 {
			ico = append(file, pictures...)
		}
	}
	list = append(append(list, groups...), resource{versionKind, 1, versionInfo()}, resource{manifestKind, 1, []byte(manifest)})
	for file, data := range map[string][]byte{"switcher.ico": ico, "rsrc_windows_amd64.syso": syso(list)} {
		if err := os.WriteFile(file, data, 0o644); err != nil {
			panic(err)
		}
	}
}
