package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// Autostart is a task of the Windows scheduler: unlike the Startup folder, it can give
// the program administrator rights without a question at every start.

// The scheduler keeps every task in a file of its own.
func taskFile() string {
	dir, _ := windows.GetSystemDirectory()
	return filepath.Join(dir, "Tasks", taskName)
}

// taskText is empty when there is no task.
func taskText() string {
	b, _ := os.ReadFile(taskFile())
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return windows.UTF16ToString(u)
}

func autostartOn() bool {
	_, settings, found := strings.Cut(taskText(), "<Settings>")
	return found && !strings.Contains(settings, "<Enabled>false</Enabled>")
}

func setAutostart(on bool, exe, config string) error {
	if !on {
		if _, err := os.Stat(taskFile()); os.IsNotExist(err) {
			return nil
		}
		return schtasks("/delete", "/tn", taskName, "/f")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	// Only administrators can change files that they created in this folder.
	f, err := os.CreateTemp(filepath.Join(os.Getenv("SystemRoot"), "Temp"), "switcher-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var b []byte
	for _, c := range utf16.Encode([]rune("\ufeff" + taskXML(exe, config, user.User.Sid.String()))) {
		b = append(b, byte(c), byte(c>>8))
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return schtasks("/create", "/tn", taskName, "/xml", f.Name(), "/f")
}

func schtasks(args ...string) error {
	c := exec.Command("schtasks", args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := c.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(consoleText(out)))
	}
	return nil
}

// taskXML describes the task: at sign-in, with full rights, also on battery and with no
// time limit.
func taskXML(exe, config, sid string) string {
	esc := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Switcher: network failover</Description></RegistrationInfo>
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>%[1]s</UserId></LogonTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>%[1]s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author"><Exec><Command>%[2]s</Command><Arguments>%[3]s</Arguments><WorkingDirectory>%[4]s</WorkingDirectory></Exec></Actions>
</Task>`, esc(sid), esc(exe), esc(windows.ComposeCommandLine([]string{"-tray", "-config", config})), esc(filepath.Dir(exe)))
}

// folderIsSafe is true when ordinary programs cannot replace files next to the program.
func folderIsSafe(dir string) bool {
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		if p, err := windows.KnownFolderPath(id, 0); err == nil && strings.HasPrefix(strings.ToLower(dir)+`\`, strings.ToLower(p)+`\`) {
			return true
		}
	}
	return false
}
