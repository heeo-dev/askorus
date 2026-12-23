//go:build windows

package win

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/tray"
	"golang.org/x/sys/windows"
)

type notifyIconData struct {
	Size             uint32
	Wnd              uintptr
	ID, Flags, CBMsg uint32
	Icon             uintptr
	Tip              [128]uint16
	State, StateMask uint32
	Info             [256]uint16
	Version          uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GUID             windows.GUID
	BalloonIcon      uintptr
}

const (
	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10
	nifShowTip = 0x80

	niifInfo = 0x1

	ninSelect    = wmUser
	ninKeySelect = wmUser + 1

	msgTray  = wmApp + 1 // from Explorer: something happened at the icon
	msgInbox = wmApp + 2 // a line from the agent waits in the inbox
	msgStop  = wmApp + 3 // the agent is gone: take the icon away and end

	timerRetry = 1

	iconID = 1

	className = "AskorusTrayWindow"
)

// CopyText puts text on the clipboard: the install command an AI's line
// copies (decision N). Set by the program before Run.
var CopyText func(text string) error

// Icon is the running icon: its hidden window, its pictures and what it
// shows. Everything but the inbox belongs to the window's thread.
type Icon struct {
	out  *requestWriter
	logf func(format string, args ...any)

	hwnd           uintptr
	taskbarCreated uintptr
	icons          icons
	added          bool
	snap           tray.Snapshot
	haveSnap       bool
	items          map[uintptr]tray.Item
	helper         *helper // the open setup window, if any
	wantHelper     bool    // open it when the first state comes

	mu    sync.Mutex
	inbox []tray.ToIcon
	quit  bool
}

// requestWriter sends requests to the agent in the order they were made,
// without holding the window's thread on the pipe.
type requestWriter struct {
	ch chan tray.Request
}

func newRequestWriter(w io.Writer, logf func(string, ...any)) *requestWriter {
	rw := &requestWriter{ch: make(chan tray.Request, 16)}
	go func() {
		for r := range rw.ch {
			b, err := tray.EncodeRequest(r)
			if err != nil {
				logf("request not sent: %v", err)
				continue
			}
			if _, err := w.Write(b); err != nil {
				logf("the agent's pipe is closed: %v", err)
				return
			}
		}
	}()
	return rw
}

func (rw *requestWriter) send(r tray.Request) {
	select {
	case rw.ch <- r:
	default: // the agent does not read; a person's click is not worth blocking for
	}
}

// Run is the icon process (askorus-agent tray-ui): it reads the agent's
// lines from in, shows them, and writes the person's requests to out. It
// returns when in ends (the agent stopped, or died) or the Windows session
// ends.
func Run(in io.Reader, out io.Writer, logf func(format string, args ...any)) error {
	ic := &Icon{out: newRequestWriter(out, logf), logf: logf}
	ready := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		// The classes go with the icon, so that a later Run in the same
		// process (the UI tests one after another) registers them again.
		defer unregisterClasses()
		if err := ic.open(); err != nil {
			ready <- err
			return
		}
		ready <- nil
		messageLoop(func() uintptr {
			if ic.helper != nil {
				return ic.helper.hwnd
			}
			return 0
		})
		ic.icons.destroy()
	}()
	if err := <-ready; err != nil {
		return err
	}
	go ic.read(in)
	<-done
	return nil
}

// read takes the agent's lines; at the end of the pipe the icon goes.
func (ic *Icon) read(in io.Reader) {
	lr := tray.NewLineReader(in, tray.MaxIconLine)
	for {
		line, err := lr.Next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				ic.logf("reading the agent: %v", err)
			}
			ic.post(msgStop)
			return
		}
		m, err := tray.DecodeToIcon(line)
		if err != nil {
			ic.logf("a line the icon does not take: %v", err)
			ic.post(msgStop)
			return
		}
		ic.mu.Lock()
		ic.inbox = append(ic.inbox, m)
		ic.mu.Unlock()
		ic.post(msgInbox)
	}
}

func (ic *Icon) post(m uint32) { user("PostMessageW", ic.hwnd, uintptr(m), 0, 0) }

func (ic *Icon) open() error {
	// Per-monitor DPI, as the manifest asks, also for a test program
	// without the manifest.
	user("SetThreadDpiAwarenessContext", ^uintptr(3))
	cls := wndClassEx{Proc: windows.NewCallback(ic.proc), Instance: instance(), Name: utf16p(className)}
	cls.Size = uint32(unsafe.Sizeof(cls))
	if user("RegisterClassExW", uintptr(unsafe.Pointer(&cls))) == 0 {
		return errors.New("RegisterClassEx failed")
	}
	// A hidden top-level window, not a message-only one: TaskbarCreated
	// and the end of the session are broadcast, and message-only windows
	// get neither.
	title := utf16p("Askorus")
	ic.hwnd = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(cls.Name)), uintptr(unsafe.Pointer(title)), 0,
		0, 0, 0, 0, 0, 0, instance(), 0)
	if ic.hwnd == 0 {
		return errors.New("CreateWindowEx failed")
	}
	// The setup window's class (helper_window.go).
	hcls := wndClassEx{Proc: windows.NewCallback(ic.helperProc), Instance: instance(), Name: utf16p(helperClass),
		Brush: colorWindow + 1, Cursor: user("LoadCursorW", 0, 32512), Icon: user("LoadIconW", instance(), 1)}
	hcls.Size = uint32(unsafe.Sizeof(hcls))
	if user("RegisterClassExW", uintptr(unsafe.Pointer(&hcls))) == 0 {
		user("DestroyWindow", ic.hwnd)
		return errors.New("RegisterClassEx failed for the setup window")
	}
	tc := utf16p("TaskbarCreated")
	ic.taskbarCreated = user("RegisterWindowMessageW", uintptr(unsafe.Pointer(tc)))
	ic.icons = makeIcons(ic.iconSize())
	return nil
}

// unregisterClasses takes back the icon's and the setup window's classes,
// once their windows are gone (a class with a window stays). Without it a
// second Run in one process failed at RegisterClassEx and ended at once.
func unregisterClasses() {
	for _, c := range []string{helperClass, className} {
		user("UnregisterClassW", uintptr(unsafe.Pointer(utf16p(c))), instance())
	}
}

// iconSize is the small icon size at the window's DPI.
func (ic *Icon) iconSize() int {
	const smCxSmIcon = 49
	if dpi := user("GetDpiForWindow", ic.hwnd); dpi != 0 {
		if n := int(user("GetSystemMetricsForDpi", smCxSmIcon, dpi)); n > 0 {
			return n
		}
	}
	if n := int(user("GetSystemMetrics", smCxSmIcon)); n > 0 {
		return n
	}
	return 16
}

func (ic *Icon) nid(flags uint32) *notifyIconData {
	n := &notifyIconData{Wnd: ic.hwnd, ID: iconID, Flags: flags, CBMsg: msgTray, Icon: ic.icons[tray.IconFor(ic.snap)]}
	n.Size = uint32(unsafe.Sizeof(*n))
	tip, _ := windows.UTF16FromString(tray.Tooltip(ic.snap))
	copy(n.Tip[:len(n.Tip)-1], tip)
	return n
}

// add puts the icon in the notification area. Explorer may not be there
// yet (just after logon): then it tries again every half second. A busy
// Explorer can time the add out and still add the icon; then every later
// add fails on the same id, so a failed add tries a modify too, and the
// icon is there when that works (R-210).
func (ic *Icon) add() {
	n := ic.nid(nifMessage | nifIcon | nifTip | nifShowTip)
	if shell("Shell_NotifyIconW", nimAdd, uintptr(unsafe.Pointer(n))) == 0 &&
		shell("Shell_NotifyIconW", nimModify, uintptr(unsafe.Pointer(n))) == 0 {
		ic.added = false
		user("SetTimer", ic.hwnd, timerRetry, 500, 0)
		return
	}
	user("KillTimer", ic.hwnd, timerRetry)
	n.Version = 4 // NOTIFYICON_VERSION_4: the menu's place comes with the message
	shell("Shell_NotifyIconW", nimSetVersion, uintptr(unsafe.Pointer(n)))
	ic.added = true
}

func (ic *Icon) update() {
	if !ic.added {
		return
	}
	shell("Shell_NotifyIconW", nimModify, uintptr(unsafe.Pointer(ic.nid(nifIcon|nifTip|nifShowTip))))
}

func (ic *Icon) remove() {
	if ic.added {
		shell("Shell_NotifyIconW", nimDelete, uintptr(unsafe.Pointer(ic.nid(0))))
		ic.added = false
	}
}

// balloon shows n once (decision O); Windows 10 and 11 show it as a toast.
// It reports whether Windows took it.
func (ic *Icon) balloon(n tray.Notice) bool {
	if !ic.added {
		return false
	}
	n = n.Fit()
	d := ic.nid(nifInfo)
	title, _ := windows.UTF16FromString(n.Title)
	text, _ := windows.UTF16FromString(n.Text)
	copy(d.InfoTitle[:len(d.InfoTitle)-1], title)
	copy(d.Info[:len(d.Info)-1], text)
	d.InfoFlags = niifInfo
	return shell("Shell_NotifyIconW", nimModify, uintptr(unsafe.Pointer(d))) != 0
}

func (ic *Icon) proc(h, m, w, l uintptr) uintptr {
	switch {
	case m == msgInbox:
		ic.mu.Lock()
		box := ic.inbox
		ic.inbox = nil
		ic.mu.Unlock()
		for _, x := range box {
			ic.take(x)
		}
		return 0
	case m == msgTray:
		switch uint32(l & 0xffff) {
		case ninSelect, ninKeySelect, wmContextMenu:
			ic.menu(int(int16(w)), int(int16(w>>16)))
		}
		return 0
	case ic.taskbarCreated != 0 && m == ic.taskbarCreated:
		// Explorer started again: its notification area is new and empty.
		ic.added = false
		if ic.haveSnap {
			ic.add()
		}
		return 0
	case m == wmTimer && w == timerRetry:
		ic.add()
		return 0
	case m == wmQueryEndSession:
		return 1
	case m == wmEndSession:
		if w != 0 {
			ic.remove()
			os.Exit(0) // the session ends: the agent ends with it
		}
		return 0
	case m == msgStop:
		if ic.helper != nil {
			user("DestroyWindow", ic.helper.hwnd)
		}
		ic.remove()
		user("DestroyWindow", h)
		return 0
	case m == wmDestroy:
		user("PostQuitMessage", 0)
		return 0
	}
	return user("DefWindowProcW", h, m, w, l)
}

// take is one line from the agent.
func (ic *Icon) take(m tray.ToIcon) {
	switch m.Type {
	case tray.TypeState:
		ic.snap, ic.haveSnap = *m.State, true
		if ic.added {
			ic.update()
		} else {
			ic.add()
		}
		if ic.helper != nil {
			ic.helper.refresh()
		}
		if ic.wantHelper {
			ic.wantHelper = false
			ic.showHelper()
		}
	case tray.TypeNotify:
		// The agent records a balloon as told only on this answer (#89
		// second review): one Windows did not take is told again.
		if ic.balloon(*m.Notice) && m.ID != "" {
			ic.out.send(tray.Request{Do: tray.DoShown, Arg: m.ID})
		}
	case tray.TypeOpenURL:
		if tray.LoginURLOK(m.URL) {
			shellOpen(ic.hwnd, m.URL)
		}
	case tray.TypeShowSetup:
		ic.showHelper()
	}
}

// menu shows the menu at x, y and does what was chosen.
func (ic *Icon) menu(x, y int) {
	if !ic.haveSnap {
		return
	}
	items := tray.Menu(ic.snap)
	ic.items = map[uintptr]tray.Item{}
	next := uintptr(1)
	hm := buildMenu(items, ic.items, &next)
	defer user("DestroyMenu", hm)
	// The menu closes when the person clicks elsewhere only if our window
	// is in front (TrackPopupMenu's remarks).
	user("SetForegroundWindow", ic.hwnd)
	const tpmReturnCmd, tpmRightButton = 0x100, 0x2
	id := user("TrackPopupMenu", hm, tpmReturnCmd|tpmRightButton, uintptr(x), uintptr(y), 0, ic.hwnd, 0)
	user("PostMessageW", ic.hwnd, wmNull, 0, 0)
	if it, ok := ic.items[id]; ok && id != 0 {
		ic.choose(it)
	}
}

// menuText is a label as a Win32 menu shows it as written: & there marks
// the next letter as the item's key, so a phone named "A&B" doubles it
// (R-209).
func menuText(label string) string { return strings.ReplaceAll(label, "&", "&&") }

// buildMenu makes the Win32 menu of items, numbering the ones that can be
// chosen into ids.
func buildMenu(items []tray.Item, ids map[uintptr]tray.Item, next *uintptr) uintptr {
	const mfGrayed, mfChecked, mfPopup, mfSeparator = 0x1, 0x8, 0x10, 0x800
	hm := user("CreatePopupMenu")
	for _, it := range items {
		if it.Separator {
			user("AppendMenuW", hm, mfSeparator, 0, 0)
			continue
		}
		var flags, id uintptr
		if !it.Enabled && len(it.Children) == 0 {
			flags |= mfGrayed
		}
		if it.Checked {
			flags |= mfChecked
		}
		if len(it.Children) > 0 {
			flags |= mfPopup
			id = buildMenu(it.Children, ids, next)
		} else {
			id = *next
			*next++
			ids[id] = it
		}
		label := utf16p(menuText(it.Label))
		user("AppendMenuW", hm, flags, id, uintptr(unsafe.Pointer(label)))
	}
	return hm
}

// choose does what an item says: asks first where it should, then sends
// the request or does the item's local thing.
func (ic *Icon) choose(it tray.Item) { ic.chooseFrom(ic.hwnd, it) }

// chooseFrom is choose with its questions owned by the window owner (the
// setup window when a button of it was pressed).
func (ic *Icon) chooseFrom(owner uintptr, it tray.Item) {
	if !it.Enabled {
		return
	}
	switch it.Local {
	case tray.LocalOpenLogs:
		if dir := ic.snap.Logs; filepath.IsAbs(dir) {
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				shellOpen(ic.hwnd, dir)
			}
		}
		return
	case tray.LocalAbout:
		messageBox(owner, tray.About(ic.snap), "Askorus", mbOK|mbIconInfo|mbSetForegnd)
		return
	case tray.LocalOpenSetup:
		ic.showHelper()
		return
	case tray.LocalInstallPage:
		// The page is the one fixed for the AI, not one that came in.
		if page := tray.InstallPage(it.Arg); strings.HasPrefix(page, "https://") {
			shellOpen(ic.hwnd, page)
		}
		return
	case tray.LocalPlayStore:
		shellOpen(ic.hwnd, tray.PlayStorePage)
		return
	case tray.LocalCopyInstall:
		cmd := tray.InstallCommand(it.Arg)
		if cmd == "" || CopyText == nil {
			return
		}
		n := tray.Note(ic.snap.Lang, tray.NoteInstallCopied, it.Arg)
		if err := CopyText(cmd); err != nil {
			ic.logf("tray: the install command was not copied: %v", err)
			n = tray.Note(ic.snap.Lang, tray.NoteFailed, "")
		}
		ic.balloon(n)
		return
	}
	if it.Request == nil {
		return
	}
	if it.Confirm {
		q := tray.Confirm(ic.snap, *it.Request)
		if messageBox(owner, q, "Askorus", mbYesNo|mbIconQuestion|mbDefButton2|mbSetForegnd) != idYes {
			return
		}
	}
	ic.out.send(*it.Request)
}
