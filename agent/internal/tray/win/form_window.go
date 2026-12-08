//go:build windows

package win

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// The install and uninstall windows (part 29, PR-5): a form of text, check
// boxes and OK and Cancel, built like the setup window (system message
// font at the window's DPI, laid out by tray.LayoutForm, keys as in a
// dialog). Form runs it to the end on a thread of its own; the program that
// shows it has no other window.

const formClass = "AskorusForm"

const (
	bsAutoCheck = 0x3
	bsDefPush   = 0x1
	bsMultiLine = 0x2000
	bmGetCheck  = 0x00F0
	bmSetCheck  = 0x00F1
	bstChecked  = 1
	mbIconWarn  = 0x30
	mbTopmost   = 0x40000
	formFirstID = 2000
)

// form is the one open form.
type form struct {
	v          tray.FormView
	hwnd       uintptr
	dpi        int
	body, bold uintptr
	layout     tray.Layout
	checks     []bool
	ok         bool
	kids       []uintptr
}

var (
	formOpen   *form
	formProcCB uintptr
)

// Form shows v and waits until the person answers. ok says OK was pressed;
// checks are the check boxes then (as v had them when not ok).
func Form(v tray.FormView) (checks []bool, ok bool) {
	checks = make([]bool, len(v.Checks))
	for i, c := range v.Checks {
		checks[i] = c.On
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	user("SetThreadDpiAwarenessContext", ^uintptr(3)) // per-monitor, as the manifest asks
	if formProcCB == 0 {
		formProcCB = windows.NewCallback(formProc)
		cls := wndClassEx{Proc: formProcCB, Instance: instance(), Name: utf16p(formClass),
			Brush: colorWindow + 1, Cursor: user("LoadCursorW", 0, 32512), Icon: user("LoadIconW", instance(), 1)}
		cls.Size = uint32(unsafe.Sizeof(cls))
		if user("RegisterClassExW", uintptr(unsafe.Pointer(&cls))) == 0 {
			return checks, false
		}
	}
	f := &form{v: v, checks: checks}
	formOpen = f
	defer func() { formOpen = nil }()
	f.hwnd = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(utf16p(formClass))), uintptr(unsafe.Pointer(utf16p(v.Title))),
		helperStyle&^wsMinimizeBox, cwUseDefault, cwUseDefault, 100, 100, 0, 0, instance(), 0)
	if f.hwnd == 0 {
		return checks, false
	}
	f.build(true)
	user("ShowWindow", f.hwnd, swShowNormal)
	user("SetForegroundWindow", f.hwnd)
	var m msg
	for user("IsWindow", f.hwnd) != 0 && int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		if user("IsDialogMessageW", f.hwnd, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		user("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
	return f.checks, f.ok
}

// build makes the controls for the window's DPI; center puts the window in
// the middle of its screen's work area.
func (f *form) build(center bool) {
	f.readChecks()
	for _, k := range f.kids {
		user("DestroyWindow", k)
	}
	f.kids = nil
	for _, o := range []uintptr{f.body, f.bold} {
		if o != 0 {
			gdi("DeleteObject", o)
		}
	}
	f.dpi = int(user("GetDpiForWindow", f.hwnd))
	if f.dpi <= 0 {
		f.dpi = 96
	}
	f.body, f.bold = messageFonts(f.dpi)
	// A check box's label wraps beside its box, inside the control.
	m, done := measurer(f.body, f.bold)
	f.layout = tray.LayoutForm(f.v, m, f.dpi)
	done()
	var focus uintptr
	for i, c := range f.layout.Controls {
		class, style := "STATIC", uintptr(ssLeft|ssNoPrefix)
		switch {
		case c.Kind == tray.KindCheck:
			class, style = "BUTTON", bsAutoCheck|wsTabStop|bsMultiLine
		case c.Kind == tray.KindButton && c.Action == tray.ActionOK:
			class, style = "BUTTON", bsDefPush|wsTabStop
		case c.Kind == tray.KindButton:
			class, style = "BUTTON", bsPush|wsTabStop
		}
		k := user("CreateWindowExW", 0, uintptr(unsafe.Pointer(utf16p(class))), uintptr(unsafe.Pointer(utf16p(c.Text))),
			wsChild|wsVisible|style, uintptr(c.X), uintptr(c.Y), uintptr(c.W), uintptr(c.H), f.hwnd, uintptr(formFirstID+i), instance(), 0)
		if k == 0 {
			continue
		}
		font := f.body
		if c.Font == tray.FontBold {
			font = f.bold
		}
		user("SendMessageW", k, wmSetFont, font, 0)
		f.kids = append(f.kids, k)
		if c.Kind == tray.KindCheck && c.Action < len(f.checks) && f.checks[c.Action] {
			user("SendMessageW", k, bmSetCheck, bstChecked, 0)
		}
		if c.Kind == tray.KindButton && c.Action == tray.ActionOK {
			focus = k
		}
	}
	r := rect{R: int32(f.layout.W), B: int32(f.layout.H)}
	user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&r)), helperStyle&^wsMinimizeBox, 0, 0, uintptr(f.dpi))
	w, h := r.R-r.L, r.B-r.T
	var at rect
	user("GetWindowRect", f.hwnd, uintptr(unsafe.Pointer(&at)))
	x, y := at.L, at.T
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	if user("GetMonitorInfoW", user("MonitorFromWindow", f.hwnd, monitorNearest), uintptr(unsafe.Pointer(&mi))) != 0 {
		wk := mi.Work
		if center {
			x, y = wk.L+(wk.R-wk.L-w)/2, wk.T+(wk.B-wk.T-h)/2
		}
		h = min(h, wk.B-wk.T)
		x = max(wk.L, min(x, wk.R-w))
		y = max(wk.T, min(y, wk.B-h))
	}
	user("SetWindowPos", f.hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
	if focus != 0 {
		user("SetFocus", focus)
	}
}

// readChecks keeps the check boxes' states before the controls go.
func (f *form) readChecks() {
	for i, c := range f.layout.Controls {
		if c.Kind != tray.KindCheck || c.Action >= len(f.checks) {
			continue
		}
		if k := user("GetDlgItem", f.hwnd, uintptr(formFirstID+i)); k != 0 {
			f.checks[c.Action] = user("SendMessageW", k, bmGetCheck, 0, 0) == bstChecked
		}
	}
}

func (f *form) end(ok bool) {
	f.readChecks()
	f.ok = ok
	user("DestroyWindow", f.hwnd)
}

func formProc(hw, m, w, l uintptr) uintptr {
	f := formOpen
	if f == nil || f.hwnd != hw {
		return user("DefWindowProcW", hw, m, w, l)
	}
	switch m {
	case wmCommand:
		id := int(w & 0xffff)
		if id == idCancel { // Esc
			f.end(false)
			return 0
		}
		if w>>16 != 0 { // not a click
			return 0
		}
		enter := id == idOK
		if enter { // Enter: the focused button; on a check box, OK
			if fc := user("GetFocus"); fc != 0 && user("IsChild", hw, fc) != 0 {
				id = int(user("GetDlgCtrlID", fc))
			}
		}
		if i := id - formFirstID; i >= 0 && i < len(f.layout.Controls) && f.layout.Controls[i].Kind == tray.KindButton {
			f.end(f.layout.Controls[i].Action == tray.ActionOK)
		} else if enter {
			f.end(true)
		}
		return 0
	case wmCtlColorStatic:
		gdi("SetTextColor", w, user("GetSysColor", colorWindowText))
		gdi("SetBkColor", w, user("GetSysColor", colorWindow))
		return user("GetSysColorBrush", colorWindow)
	case wmDpiChanged:
		var r rect
		user("CopyRect", uintptr(unsafe.Pointer(&r)), l)
		user("SetWindowPos", hw, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpNoZOrder|swpNoActivate)
		f.build(false)
		return 0
	case wmSettingChange:
		if w == spiSetNonClientMs {
			f.build(false)
		}
	case wmClose:
		f.end(false)
		return 0
	case wmDestroy:
		for _, o := range []uintptr{f.body, f.bold} {
			if o != 0 {
				gdi("DeleteObject", o)
			}
		}
		f.body, f.bold = 0, 0
		return 0
	}
	return user("DefWindowProcW", hw, m, w, l)
}

// Message shows a message box of the agent with no window of its own in
// front: warn picks the warning sign over the information one.
func Message(title, text string, warn bool) {
	user("SetThreadDpiAwarenessContext", ^uintptr(3))
	flags := uint32(mbOK | mbIconInfo | mbSetForegnd | mbTopmost)
	if warn {
		flags = mbOK | mbIconWarn | mbSetForegnd | mbTopmost
	}
	messageBox(0, text, title, flags)
}
