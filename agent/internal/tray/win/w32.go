//go:build windows

// Package win draws the agent's taskbar icon on Windows (#59): the icon in
// the notification area, its menu, its balloons and message boxes. It
// calls Win32 directly (no cgo and no module beyond golang.org/x/sys, part
// 29). What to show comes from package tray; this package only draws it
// and reports what the person chose.
//
// The traps the 11-22 probe found are kept here (part 29, draft part 1):
// pointers go to Win32 through //go:uintptrescapes wrappers, the icon is
// registered by window and number (a GUID is bound to the path of an
// unsigned exe), S_FALSE of Shell_NotifyIconGetRect is a success, and the
// window is a hidden top-level one, which gets TaskbarCreated and the end
// of the session (a message-only window gets neither). Only the icon's
// process loads user32: a console process that does misses the console's
// log-off events, so serve never does.
package win

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	procsMu sync.Mutex
	procs   = map[string]*windows.LazyProc{}
)

func proc(d *windows.LazyDLL, name string) *windows.LazyProc {
	procsMu.Lock()
	defer procsMu.Unlock()
	key := d.Name + "!" + name
	p, ok := procs[key]
	if !ok {
		p = d.NewProc(name)
		procs[key] = p
	}
	return p
}

// The callers hold the pointers they pass alive for the call: Go may move
// nothing a uintptr argument points at while the call runs.

//go:uintptrescapes
func user(name string, a ...uintptr) uintptr {
	r, _, _ := proc(user32, name).Call(a...)
	return r
}

//go:uintptrescapes
func gdi(name string, a ...uintptr) uintptr {
	r, _, _ := proc(gdi32, name).Call(a...)
	return r
}

//go:uintptrescapes
func kernel(name string, a ...uintptr) uintptr {
	r, _, _ := proc(kernel32, name).Call(a...)
	return r
}

//go:uintptrescapes
func shell(name string, a ...uintptr) uintptr {
	r, _, _ := proc(shell32, name).Call(a...)
	return r
}

func utf16p(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

type point struct{ X, Y int32 }

type rect struct{ L, T, R, B int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type wndClassEx struct {
	Size, Style         uint32
	Proc                uintptr
	ClsExtra, WndExtra  int32
	Instance            uintptr
	Icon, Cursor, Brush uintptr
	Menu, Name          *uint16
	IconSm              uintptr
}

const (
	wmNull            = 0x0000
	wmDestroy         = 0x0002
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmContextMenu     = 0x007B
	wmTimer           = 0x0113
	wmMouseMove       = 0x0200
	wmUser            = 0x0400
	wmApp             = 0x8000

	mbOK           = 0x0
	mbYesNo        = 0x4
	mbIconQuestion = 0x20
	mbIconInfo     = 0x40
	mbDefButton2   = 0x100
	mbSetForegnd   = 0x10000
	idYes          = 6

	swShowNormal = 1
)

func instance() uintptr { return kernel("GetModuleHandleW", 0) }

// messageLoop runs this thread's messages until WM_QUIT. dialog is the
// window whose keys work as in a dialog (Tab, Esc, Enter), if any.
func messageLoop(dialog func() uintptr) {
	var m msg
	for int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		if d := dialog(); d != 0 && user("IsDialogMessageW", d, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		user("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}

// messageBox shows a message box owned by h and returns the button.
func messageBox(h uintptr, text, title string, flags uint32) uintptr {
	t, c := utf16p(text), utf16p(title)
	return user("MessageBoxW", h, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), uintptr(flags))
}

// shellOpen opens target (a folder or a link) the way Explorer would.
func shellOpen(h uintptr, target string) bool {
	verb, file := utf16p("open"), utf16p(target)
	return shell("ShellExecuteW", h, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShowNormal) > 32
}
