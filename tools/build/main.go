// Builds everything into the dist folder: the program for every system, the Windows
// installer and the Linux archive. Works on Windows and Linux without the internet:
//
//	go run ./tools/build
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type file struct {
	name string // in the archive
	from string // on the disk
	mode int64
	text bool // for Notepad: Windows line ends and a mark of UTF-8
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
}

func build(out, system, processor string, more ...string) {
	args := []string{"build", "-trimpath", "-o", "dist/" + out}
	link := "-s -w"
	env := append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+processor)
	for _, m := range more {
		switch {
		case strings.HasPrefix(m, "-H"):
			link += " " + m
		case strings.HasPrefix(m, "-"):
			args = append(args, strings.Fields(m)...)
		default:
			env = append(env, m)
		}
	}
	c := exec.Command("go", append(args, "-ldflags="+link, ".")...)
	c.Env, c.Stdout, c.Stderr = env, os.Stdout, os.Stderr
	check(c.Run())
	report(out)
}

// askForRights makes Windows itself ask for administrator rights when the file is opened,
// before the program starts. Both programs get the same description from tools/icon, so
// it is changed here, inside the finished installer; the length stays the same.
func askForRights(path string) {
	from, to := []byte(`level="asInvoker"           `), []byte(`level="requireAdministrator"`)
	b, err := os.ReadFile(path)
	check(err)
	if n := bytes.Count(b, from); n != 1 || len(from) != len(to) {
		check(fmt.Errorf("%s: found %d descriptions of rights, want 1", path, n))
	}
	check(os.WriteFile(path, bytes.Replace(b, from, to, 1), 0o755))
}

func report(out string) {
	st, err := os.Stat("dist/" + out)
	check(err)
	fmt.Printf("%-28s %5.1f MB\n", out, float64(st.Size())/1e6)
}

func read(f file) []byte {
	b, err := os.ReadFile(f.from)
	check(err)
	if f.text {
		b = append([]byte("\ufeff"), bytes.ReplaceAll(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))...)
	}
	return b
}

func packZip(out string, files []file) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	for _, f := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Now()})
		check(err)
		_, err = w.Write(read(f))
		check(err)
	}
	check(z.Close())
	check(os.WriteFile("dist/"+out, b.Bytes(), 0o644))
}

// packTar keeps the right to run the program, which an archive made by Windows would lose.
func packTar(out string, files []file) {
	var b bytes.Buffer
	t := tar.NewWriter(&b)
	folder, now := strings.TrimSuffix(out, ".tar")+"/", time.Now().Truncate(time.Second)
	check(t.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder, Mode: 0o755, ModTime: now, Uname: "root", Gname: "root"}))
	for _, f := range files {
		data := read(f)
		check(t.WriteHeader(&tar.Header{Name: folder + f.name, Mode: f.mode, Size: int64(len(data)), ModTime: now, Uname: "root", Gname: "root"}))
		_, err := t.Write(data)
		check(err)
	}
	check(t.Close())
	check(os.WriteFile("dist/"+out, b.Bytes(), 0o644))
	report(out)
}

func main() {
	if _, err := os.Stat("go.mod"); err != nil {
		check(fmt.Errorf("run it from the project folder: %w", err))
	}
	check(os.MkdirAll("dist", 0o755))

	const window = "-H windowsgui" // do not open a console
	build("switcher.exe", "windows", "amd64", window)
	packZip("payload.zip", []file{
		{name: "switcher.exe", from: "dist/switcher.exe"},
		{name: "README.txt", from: "docs/manual.md", text: true},
		{name: "LICENSES.txt", from: "THIRD-PARTY-LICENSES.txt", text: true},
	})
	packZip("switcher-windows.zip", []file{ // to run without the installation
		{name: "Switcher/switcher.exe", from: "dist/switcher.exe"},
		{name: "Switcher/README.txt", from: "docs/manual.md", text: true},
		{name: "Switcher/LICENSES.txt", from: "THIRD-PARTY-LICENSES.txt", text: true},
	})
	report("switcher-windows.zip")
	build("switcher-setup.exe", "windows", "amd64", window, "-tags setup")
	askForRights("dist/switcher-setup.exe")
	check(os.Remove(filepath.Join("dist", "payload.zip")))

	build("switcher-linux-amd64", "linux", "amd64")
	packTar("switcher-linux-amd64.tar", []file{
		{name: "switcher", from: "dist/switcher-linux-amd64", mode: 0o755},
		{name: "README.md", from: "docs/linux.md", mode: 0o644},
		{name: "switcher.service", from: "scripts/switcher.service", mode: 0o644},
		{name: "config.example.json", from: "config.example.json", mode: 0o644},
		{name: "LICENSES.txt", from: "THIRD-PARTY-LICENSES.txt", mode: 0o644},
	})

	build("switcher-openwrt-mipsle", "linux", "mipsle", "GOMIPS=softfloat")
	build("switcher-openwrt-mips", "linux", "mips", "GOMIPS=softfloat")
	build("switcher-openwrt-arm64", "linux", "arm64")
	build("switcher-openwrt-armv7", "linux", "arm", "GOARM=7")
}
