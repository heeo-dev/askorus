package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/adapter/claude"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/tray/win"
	"golang.org/x/sys/windows"
)

func traySupported() bool { return true }

// trayPossible is serve's part of "a session with a screen": not session 0,
// where services run. Whether the session has the interactive window
// station is asked by the icon itself (trayScreen), because that is a
// user32 question and serve never loads user32 (part 29: a console process
// that does gets no log-off events).
func trayPossible() bool {
	var sid uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &sid); err != nil {
		return false
	}
	return sid != 0
}

// trayProcAttr starts the icon without a console window. Not HideWindow:
// it would make the child's first ShowWindow do nothing (R-200).
func trayProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

var procUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

// uiLang is the language Windows shows (decision P).
func uiLang() string {
	const langKorean = 0x12 // the primary language of a LANGID
	r, _, _ := procUILanguage.Call()
	if uint16(r)&0x3ff == langKorean {
		return tray.LangKo
	}
	return tray.LangEn
}

// trayAutostart is the menu's Start at sign-in.
func trayAutostart(on bool) error {
	if err := trayAutostartBlocked(); err != nil {
		return err
	}
	if !on {
		return autostartRemove()
	}
	if claude.SelfElevated() {
		return errElevated()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return autostartSet(exe)
}

func trayAutostartOn() bool { return autostartGet() != "" }

// trayScreen reports whether this process can show an icon: it runs on the
// interactive window station (WinSta0) of a session that is not 0.
func trayScreen() bool {
	if !trayPossible() {
		return false
	}
	user32 := windows.NewLazySystemDLL("user32.dll")
	ws, _, _ := user32.NewProc("GetProcessWindowStation").Call()
	if ws == 0 {
		return false
	}
	var name [64]uint16
	var need uint32
	const uoiName = 2
	ok, _, _ := user32.NewProc("GetUserObjectInformationW").Call(ws, uoiName, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&need)))
	return ok != 0 && windows.UTF16ToString(name[:]) == "WinSta0"
}

// trayWindow is the icon process with its window (not headless).
func trayWindow() int {
	if !trayScreen() {
		return trayExitNoScreen
	}
	logf := func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }
	win.CopyText = clipboardWrite
	if err := win.Run(os.Stdin, os.Stdout, logf); err != nil {
		logf("%v", err)
		return 1
	}
	return 0
}

// showSetupEvent names the event that asks the running agent of port for
// its setup window. Local\ keeps it inside this Windows session.
func showSetupEvent(port int) string { return fmt.Sprintf(`Local\AskorusShowHelper-%d`, port) }

// watchShowSetup calls show each time the event is set, until ctx ends.
// It uses kernel32 only (serve never loads user32).
func watchShowSetup(ctx context.Context, port int, show func()) error {
	name, err := windows.UTF16PtrFromString(showSetupEvent(port))
	if err != nil {
		return err
	}
	ev, err := windows.CreateEvent(nil, 0, 0, name)
	if ev == 0 {
		return err
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if stop == 0 {
		windows.CloseHandle(ev)
		return err
	}
	go func() {
		<-ctx.Done()
		windows.SetEvent(stop)
	}()
	go func() {
		defer windows.CloseHandle(ev)
		defer windows.CloseHandle(stop)
		for {
			r, err := windows.WaitForMultipleObjects([]windows.Handle{ev, stop}, false, windows.INFINITE)
			if err != nil || r != windows.WAIT_OBJECT_0 {
				return
			}
			show()
		}
	}()
	return nil
}

// signalShowSetup asks the running agent of port (its folder dir) for its
// setup window. Windows lets a window come to the front only from the
// process the person works in, so this command, run in their terminal,
// first lets the agent's icon process do it; without that the window may
// open behind and only its taskbar button flash (#86 review).
func signalShowSetup(dir string, port int) error {
	name, err := windows.UTF16PtrFromString(showSetupEvent(port))
	if err != nil {
		return err
	}
	const eventModifyState = 0x0002
	ev, err := windows.OpenEvent(eventModifyState, false, name)
	if err != nil {
		return errNoShowSetup
	}
	defer windows.CloseHandle(ev)
	for _, pid := range trayChildren(readPID(dir)) {
		allowForeground(pid)
	}
	return windows.SetEvent(ev)
}

// trayChildren are the processes of the agent's own program that the
// agent with process id agent started: its icon (tray-ui), not the AIs.
func trayChildren(agent int) []uint32 {
	if agent <= 0 {
		return nil
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	type proc struct {
		parent uint32
		exe    string
	}
	all := map[uint32]proc{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		all[e.ProcessID] = proc{e.ParentProcessID, windows.UTF16ToString(e.ExeFile[:])}
	}
	self, ok := all[uint32(agent)]
	if !ok {
		return nil
	}
	var kids []uint32
	for pid, p := range all {
		if p.parent == uint32(agent) && strings.EqualFold(p.exe, self.exe) {
			kids = append(kids, pid)
		}
	}
	return kids
}

// allowForeground is user32's AllowSetForegroundWindow. Only this short
// command loads user32 for it; serve never does.
func allowForeground(pid uint32) bool {
	r, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow").Call(uintptr(pid))
	return r != 0
}
