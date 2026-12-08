//go:build windows

package win

import (
	"encoding/json"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// The setup window (part 29, PR-4): a plain Win32 window of standard
// controls on the icon's thread, laid out by tray.LayoutHelper from the
// system's message font at the window's DPI, so both the display scale and
// Windows' text size count. Closing it leaves the icon and the agent
// running. Its buttons send the same requests as the menu; it has no way
// to pair a phone (decision I).

const helperClass = "AskorusSetupWindow"

// The first control id; a control's id is this plus its place in the
// layout.
const helperFirstID = 1000

const (
	wmActivate        = 0x0006
	wmClose           = 0x0010
	wmSetFont         = 0x0030
	wmSettingChange   = 0x001A
	wmCommand         = 0x0111
	wmCtlColorStatic  = 0x0138
	wmDpiChanged      = 0x02E0
	spiNonClientMetr  = 0x0029 // SPI_GETNONCLIENTMETRICS
	spiSetNonClientMs = 0x002A // SPI_SETNONCLIENTMETRICS, in WM_SETTINGCHANGE
	idOK              = 1
	idCancel          = 2
	waInactive        = 0
	monitorNearest    = 2

	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsClipChildren = 0x02000000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsTabStop      = 0x00010000
	cwUseDefault   = 0x80000000

	ssLeft     = 0x0
	ssCenter   = 0x1
	ssNoPrefix = 0x80
	bsPush     = 0x0

	swRestore = 9

	swpNoMove     = 0x2
	swpNoZOrder   = 0x4
	swpNoActivate = 0x10

	colorWindow     = 5
	colorWindowText = 8

	dtWordBreak = 0x10
	dtSingle    = 0x20
	dtExpandTab = 0x40
	dtNoPrefix  = 0x800
	dtCalcRect  = 0x400
)

const helperStyle = wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsClipChildren

// logFont is LOGFONTW.
type logFont struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality, Pitch    byte
	FaceName                                       [32]uint16
}

// nonClientMetrics is NONCLIENTMETRICSW.
type nonClientMetrics struct {
	Size                                                             uint32
	BorderWidth, ScrollWidth, ScrollHeight, CaptionWidth, CaptionHgt int32
	CaptionFont                                                      logFont
	SmCaptionWidth, SmCaptionHeight                                  int32
	SmCaptionFont                                                    logFont
	MenuWidth, MenuHeight                                            int32
	MenuFont, StatusFont, MessageFont                                logFont
	PaddedBorderWidth                                                int32
}

// messageFonts are the system's message font at dpi, plain and bold. It
// follows Windows' text size as well as the display scale. The icon needs
// Windows 10 1607 or later (SystemParametersInfoForDpi, GetDpiForWindow and
// AdjustWindowRectExForDpi all came then; Go itself needs Windows 10), so
// there is no older way here: should the call fail, Segoe UI 9 pt.
func messageFonts(dpi int) (body, bold uintptr) {
	var m nonClientMetrics
	m.Size = uint32(unsafe.Sizeof(m))
	if user("SystemParametersInfoForDpi", spiNonClientMetr, uintptr(m.Size), uintptr(unsafe.Pointer(&m)), 0, uintptr(dpi)) == 0 {
		m.MessageFont = logFont{Height: int32(-12 * dpi / 96), Weight: 400}
		copy(m.MessageFont.FaceName[:], []uint16{'S', 'e', 'g', 'o', 'e', ' ', 'U', 'I'})
	}
	lf := m.MessageFont
	body = gdi("CreateFontIndirectW", uintptr(unsafe.Pointer(&lf)))
	lf.Weight = 700
	bold = gdi("CreateFontIndirectW", uintptr(unsafe.Pointer(&lf)))
	return body, bold
}

// measurer measures text as the window's static controls draw it. Call
// done when the layout is made.
func measurer(body, bold uintptr) (m tray.Measure, done func()) {
	dc := gdi("CreateCompatibleDC", 0)
	old := gdi("SelectObject", dc, body)
	m = func(text string, f tray.Font, width int) (int, int) {
		font := body
		if f == tray.FontBold {
			font = bold
		}
		gdi("SelectObject", dc, font)
		flags := uintptr(dtCalcRect | dtNoPrefix | dtExpandTab)
		r := rect{}
		if width > 0 {
			flags |= dtWordBreak
			r.R = int32(width)
		} else {
			flags |= dtSingle
		}
		s := text
		if s == "" {
			s = " "
		}
		user("DrawTextW", dc, uintptr(unsafe.Pointer(utf16p(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
		return int(r.R - r.L), int(r.B - r.T)
	}
	return m, func() {
		gdi("SelectObject", dc, old)
		gdi("DeleteDC", dc)
	}
}

// helper is an open setup window.
type helper struct {
	ic         *Icon
	hwnd       uintptr
	dpi        int
	body, bold uintptr
	layout     tray.Layout
	key        string // the view it shows, to see a change
	kids       []uintptr
	marks      map[uintptr]string
	// focus names the control that has, or last had, the focus, so a new
	// state or DPI does not move it (tray.Layout.FocusIndex).
	focus string
}

// monitorInfo is MONITORINFO.
type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

// focused is the name of the window's control that has the focus, or "".
func (h *helper) focused() string {
	f := user("GetFocus")
	if f == 0 || user("IsChild", h.hwnd, f) == 0 {
		return ""
	}
	i := int(user("GetDlgCtrlID", f)) - helperFirstID
	if i < 0 || i >= len(h.layout.Controls) {
		return ""
	}
	return h.layout.Controls[i].Name
}

// restoreFocus gives the focus back to the control h.focus names, or the
// first button.
func (h *helper) restoreFocus() {
	if i := h.layout.FocusIndex(h.focus); i >= 0 {
		if k := user("GetDlgItem", h.hwnd, uintptr(helperFirstID+i)); k != 0 {
			user("SetFocus", k)
		}
	}
}

// click is a button's choice: id is the control's id. Enter comes as IDOK
// with the focused control (IsDialogMessage outside a dialog box), so
// Enter on a button is the same as a click.
func (h *helper) click(id int) {
	i := id - helperFirstID
	if i < 0 || i >= len(h.layout.Controls) || h.layout.Controls[i].Kind != tray.KindButton {
		return
	}
	switch a := h.layout.Controls[i].Action; {
	case a == tray.ActionClose:
		user("DestroyWindow", h.hwnd)
	case a >= 0 && a < len(h.layout.Actions):
		h.ic.chooseFrom(h.hwnd, h.layout.Actions[a])
	}
}

// showHelper opens the setup window, or brings it to the front.
func (ic *Icon) showHelper() {
	if !ic.haveSnap {
		ic.wantHelper = true // when the first state comes
		return
	}
	if h := ic.helper; h != nil {
		user("ShowWindow", h.hwnd, swRestore)
		user("SetForegroundWindow", h.hwnd)
		return
	}
	cls, title := utf16p(helperClass), utf16p(tray.Helper(ic.snap).Title)
	hwnd := user("CreateWindowExW", 0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), helperStyle,
		cwUseDefault, cwUseDefault, 100, 100, 0, 0, instance(), 0)
	if hwnd == 0 {
		ic.logf("the setup window did not open")
		return
	}
	h := &helper{ic: ic, hwnd: hwnd}
	ic.helper = h
	ic.out.send(tray.Request{Do: tray.DoAIRead}) // the AIs as they are now
	h.build()
	user("ShowWindow", hwnd, swShowNormal)
	user("SetForegroundWindow", hwnd)
}

// refresh shows a new state when it changes what the window shows.
func (h *helper) refresh() {
	if key := helperKey(tray.Helper(h.ic.snap)); key != h.key {
		h.build()
	}
}

func helperKey(v tray.HelperView) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// build makes the window's controls anew for the state and DPI.
func (h *helper) build() {
	if name := h.focused(); name != "" {
		h.focus = name
	}
	for _, k := range h.kids {
		user("DestroyWindow", k)
	}
	h.kids, h.marks = nil, map[uintptr]string{}
	h.freeFonts()
	h.dpi = int(user("GetDpiForWindow", h.hwnd))
	if h.dpi <= 0 {
		h.dpi = 96
	}
	h.body, h.bold = messageFonts(h.dpi)
	v := tray.Helper(h.ic.snap)
	h.key = helperKey(v)
	// The window fits the screen's work area: fewer devices when it would
	// not (the layout says how many more), never a scroll bar.
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	work := rect{}
	if user("GetMonitorInfoW", user("MonitorFromWindow", h.hwnd, monitorNearest), uintptr(unsafe.Pointer(&mi))) != 0 {
		work = mi.Work
	}
	frame := rect{}
	user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&frame)), helperStyle, 0, 0, uintptr(h.dpi))
	maxH := 0
	if work.B > work.T {
		maxH = max(1, int(work.B-work.T)-int(frame.B-frame.T))
	}
	m, done := measurer(h.body, h.bold)
	h.layout = tray.LayoutHelper(v, m, h.dpi, maxH)
	done()
	user("SetWindowTextW", h.hwnd, uintptr(unsafe.Pointer(utf16p(v.Title))))
	for i, c := range h.layout.Controls {
		class, style := "STATIC", uintptr(ssLeft|ssNoPrefix)
		switch c.Kind {
		case tray.KindButton:
			class, style = "BUTTON", bsPush|wsTabStop
		case tray.KindMark:
			style = ssCenter | ssNoPrefix
		}
		k := user("CreateWindowExW", 0, uintptr(unsafe.Pointer(utf16p(class))), uintptr(unsafe.Pointer(utf16p(c.Text))),
			wsChild|wsVisible|style, uintptr(c.X), uintptr(c.Y), uintptr(c.W), uintptr(c.H), h.hwnd, uintptr(helperFirstID+i), instance(), 0)
		if k == 0 {
			continue
		}
		font := h.body
		if c.Font == tray.FontBold {
			font = h.bold
		}
		user("SendMessageW", k, wmSetFont, font, 0)
		h.kids = append(h.kids, k)
		if c.Kind == tray.KindMark {
			h.marks[k] = c.Mark
		}
	}
	r := rect{R: int32(h.layout.W), B: int32(h.layout.H)}
	user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&r)), helperStyle, 0, 0, uintptr(h.dpi))
	w, ht := r.R-r.L, r.B-r.T
	// Where it is now, moved up or left so that it stays on the work area.
	var at rect
	user("GetWindowRect", h.hwnd, uintptr(unsafe.Pointer(&at)))
	x, y := at.L, at.T
	if work.B > work.T {
		ht = min(ht, work.B-work.T)
		x = max(work.L, min(x, work.R-w))
		y = max(work.T, min(y, work.B-ht))
	}
	user("SetWindowPos", h.hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), swpNoZOrder|swpNoActivate)
	user("InvalidateRect", h.hwnd, 0, 1)
	// The focus stays on the same button; while the window is not active
	// WM_ACTIVATE gives it back.
	if user("GetActiveWindow") == h.hwnd {
		h.restoreFocus()
	}
}

func (h *helper) freeFonts() {
	for _, f := range []uintptr{h.body, h.bold} {
		if f != 0 {
			gdi("DeleteObject", f)
		}
	}
	h.body, h.bold = 0, 0
}

// markColor is a mark's colour (COLORREF, 0x00BBGGRR).
func markColor(mark string) uintptr {
	switch mark {
	case tray.MarkOK:
		return 0x00327D2E // green
	case tray.MarkTodo:
		return 0x000060C0 // orange
	}
	return 0x00808080 // grey
}

// helperProc is the setup window's window procedure.
func (ic *Icon) helperProc(hw, m, w, l uintptr) uintptr {
	h := ic.helper
	if h == nil || h.hwnd != hw {
		return user("DefWindowProcW", hw, m, w, l)
	}
	switch m {
	case wmCommand:
		id := int(w & 0xffff)
		if id == idCancel { // Esc
			user("DestroyWindow", hw)
			return 0
		}
		if w>>16 != 0 { // not a click
			return 0
		}
		if id == idOK { // Enter: the focused button
			if f := user("GetFocus"); f != 0 && user("IsChild", hw, f) != 0 {
				id = int(user("GetDlgCtrlID", f))
			}
		}
		h.click(id)
		return 0
	case wmActivate:
		if w&0xffff == waInactive {
			if name := h.focused(); name != "" {
				h.focus = name
			}
			return 0
		}
		h.restoreFocus()
		// Shown again: an AI may have been installed or signed in to
		// meanwhile, so the agent looks (#89 review).
		h.ic.out.send(tray.Request{Do: tray.DoAIRead})
		return 0
	case wmCtlColorStatic:
		col := user("GetSysColor", colorWindowText)
		if mark, ok := h.marks[l]; ok {
			col = markColor(mark)
		}
		gdi("SetTextColor", w, col)
		gdi("SetBkColor", w, user("GetSysColor", colorWindow))
		return user("GetSysColorBrush", colorWindow)
	case wmDpiChanged:
		// l points at the size Windows suggests for the new DPI.
		var r rect
		user("CopyRect", uintptr(unsafe.Pointer(&r)), l)
		user("SetWindowPos", hw, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpNoZOrder|swpNoActivate)
		h.build()
		return 0
	case wmSettingChange:
		if w == spiSetNonClientMs {
			h.build()
		}
	case wmClose:
		user("DestroyWindow", hw)
		return 0
	case wmDestroy:
		h.freeFonts()
		ic.helper = nil
		return 0
	}
	return user("DefWindowProcW", hw, m, w, l)
}
