//go:build windows

package win

import (
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/tray"
	"golang.org/x/sys/windows"
)

func gdiObjects() int {
	const grGDIObjects = 0
	return int(user("GetGuiResources", kernel("GetCurrentProcess"), grGDIObjects))
}

func manyDevices(lang string) tray.Snapshot {
	s := tray.Snapshot{Lang: lang, Now: time.Now()}
	for i := range 5 {
		s.Devices = append(s.Devices, tray.Device{ID: fmt.Sprintf("%x", i+10), Name: strings.Repeat("Galaxy S23 Ultra ", i+1)})
	}
	s.Devices = append(s.Devices, tray.Device{ID: "ff", Name: strings.Repeat("이름이아주긴폰", 6)})
	return s
}

// With the real fonts at 96, 144 and 192 DPI, in both languages, nothing
// of the setup window overlaps, leaves the window or is cut; the text
// grows with the DPI; and no GDI object is left behind (no window is
// shown: the text is measured in a memory DC).
func TestHelperLayoutRealFonts(t *testing.T) {
	before := gdiObjects()
	heights := map[int]int{}
	for range 3 {
		for _, dpi := range []int{96, 144, 192} {
			for _, s := range []tray.Snapshot{{Lang: tray.LangKo, Now: time.Now()}, manyDevices(tray.LangKo), manyDevices(tray.LangEn)} {
				body, bold := messageFonts(dpi)
				if body == 0 || bold == 0 {
					t.Fatalf("no font at %d dpi", dpi)
				}
				m, done := measurer(body, bold)
				l := tray.LayoutHelper(tray.Helper(s), m, dpi, 0)
				for i, c := range l.Controls {
					width := c.W
					if c.Kind != tray.KindText {
						width = 0
					}
					if w, h := m(c.Text, c.Font, width); w > c.W || h > c.H {
						t.Errorf("%d dpi: %s %q needs %dx%d, has %dx%d", dpi, c.Name, c.Text, w, h, c.W, c.H)
					}
					if c.X+c.W > l.W || c.Y+c.H > l.H {
						t.Errorf("%d dpi: %s leaves the window", dpi, c.Name)
					}
					for _, d := range l.Controls[i+1:] {
						if c.X < d.X+d.W && d.X < c.X+c.W && c.Y < d.Y+d.H && d.Y < c.Y+c.H {
							t.Errorf("%d dpi: %s and %s overlap", dpi, c.Name, d.Name)
						}
					}
				}
				_, h := m("Askorus", tray.FontBody, 0)
				heights[dpi] = h
				done()
				gdi("DeleteObject", body)
				gdi("DeleteObject", bold)
			}
		}
	}
	if !(heights[96] < heights[144] && heights[144] < heights[192]) {
		t.Errorf("text heights %v do not grow with the DPI", heights)
	}
	if after := gdiObjects(); after > before+2 {
		t.Errorf("GDI objects %d before, %d after", before, after)
	}
}

func TestMarkColors(t *testing.T) {
	if markColor(tray.MarkOK) == markColor(tray.MarkTodo) || markColor(tray.MarkTodo) == markColor(tray.MarkWait) {
		t.Fatal("two marks share a colour")
	}
}

// TestRealHelper opens the real setup window through the agent's message,
// closes it (the icon goes on) and opens it again from the message. Only
// with ASKORUS_TEST_UI=1.
func TestRealHelper(t *testing.T) {
	if os.Getenv("ASKORUS_TEST_UI") != "1" {
		t.Skip("shows a window: ASKORUS_TEST_UI=1")
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		err := Run(inR, outW, t.Logf)
		inR.CloseWithError(fmt.Errorf("the icon ended: %v", err)) // a write fails, not hangs
		ended <- err
	}()
	asked := make(chan string, 16)
	go func() {
		lr := tray.NewLineReader(outR, tray.MaxRequestLine)
		for {
			b, err := lr.Next()
			if err != nil {
				return
			}
			asked <- string(b)
		}
	}()
	reads := 0
	request := func(want string) {
		t.Helper()
		for {
			select {
			case got := <-asked:
				if strings.Contains(got, `"do":"ai-read"`) {
					reads++ // the window shown: the agent reads the AIs (#89 review)
					continue
				}
				if !strings.Contains(got, want) {
					t.Fatalf("asked %s, want %s", got, want)
				}
				return
			case <-time.After(5 * time.Second):
				t.Fatalf("no request, want %s", want)
			}
		}
	}
	send := func(m tray.ToIcon) {
		b, err := tray.EncodeToIcon(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inW.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	find := func() uintptr {
		return user("FindWindowW", uintptr(unsafe.Pointer(utf16p(helperClass))), 0)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for range 50 {
			if ok() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal(what)
	}
	s := manyDevices(tray.LangKo)
	// One AI of each state: Claude Code to sign in to, Codex and OpenCode
	// not found (page and copy, page only), Antigravity ready.
	s.AIs = []tray.AI{{ID: "claude", State: tray.AISignedOut}, {ID: "agy", State: tray.AIReady}}
	aiButtons := 1 + 2 + 1
	send(tray.ToIcon{Type: tray.TypeState, State: &s})
	send(tray.ToIcon{Type: tray.TypeShowSetup})
	waitFor("the setup window did not open", func() bool { return find() != 0 && user("IsWindowVisible", find()) != 0 })
	time.Sleep(3 * time.Second)
	if f := os.Getenv("ASKORUS_TEST_UI_SHOT"); f != "" {
		if err := capture(find(), f); err != nil {
			t.Error(err)
		}
	}
	// Every button is there and shown: Start at sign-in, Sign in, the
	// AIs', Open Google Play, a Disconnect for each phone, Close.
	if n, want := visibleButtons(find()), 3+aiButtons+len(s.Devices)+1; n != want {
		t.Errorf("%d buttons shown, want %d", n, want)
	}
	// The keys: the focus is on the first button, Tab moves it, a new
	// state keeps it where it is, and Enter presses the focused button
	// (#86 review).
	h := find()
	if got := focusName(h); got != "step:agent:button" {
		t.Errorf("focus on %q at first", got)
	}
	key(h, vkTab)
	waitFor("Tab did not move the focus", func() bool { return focusName(h) == "step:tailscale:button" })
	s.Devices = s.Devices[:1]
	send(tray.ToIcon{Type: tray.TypeState, State: &s})
	waitFor("the new state was not shown", func() bool { return visibleButtons(h) == 3+aiButtons+1+1 })
	if got := focusName(h); got != "step:tailscale:button" {
		t.Errorf("focus on %q after a new state", got)
	}
	key(h, vkReturn)
	request(`"do":"tailscale-login"`)
	// The next button is Claude Code's Sign in: it asks the agent, which
	// starts the sign-in (here nobody does). The install page, Google Play
	// and copy buttons are not pressed: they would open the browser and
	// change the clipboard of this PC.
	// (Its text is the same as the Tailscale step's: told apart by window.)
	tsButton := focusOf(h)
	key(h, vkTab)
	waitFor("Tab did not reach the AI's button", func() bool { return focusOf(h) != tsButton && focusName(h) == "step:tailscale:button" })
	key(h, vkReturn)
	request(`"do":"ai-login","arg":"claude"`)
	if reads == 0 {
		t.Error("the window shown did not ask the agent to read the AIs")
	}
	// Many phones: eight are listed with a line for the rest, and the
	// window stays on the screen's work area.
	for i := range 30 {
		s.Devices = append(s.Devices, tray.Device{ID: fmt.Sprintf("%x", 0x100+i), Name: fmt.Sprintf("Phone %d", i)})
	}
	send(tray.ToIcon{Type: tray.TypeState, State: &s})
	waitFor("the many phones were not shown", func() bool { return visibleButtons(h) > 4 })
	time.Sleep(500 * time.Millisecond)
	if n := visibleButtons(h); n > 3+aiButtons+tray.HelperMaxDevices+1 {
		t.Errorf("%d buttons for 31 phones", n)
	}
	var wr rect
	user("GetWindowRect", h, uintptr(unsafe.Pointer(&wr)))
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	user("GetMonitorInfoW", user("MonitorFromWindow", h, monitorNearest), uintptr(unsafe.Pointer(&mi)))
	if wr.T < mi.Work.T || wr.B > mi.Work.B {
		t.Errorf("window %+v leaves the work area %+v", wr, mi.Work)
	}
	user("PostMessageW", find(), wmClose, 0, 0)
	waitFor("the setup window did not close", func() bool { return find() == 0 })
	select {
	case err := <-ended:
		t.Fatalf("closing the setup window ended the icon: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	send(tray.ToIcon{Type: tray.TypeShowSetup})
	waitFor("the setup window did not open again", func() bool { return find() != 0 })
	time.Sleep(time.Second)
	inW.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the icon did not end with its pipe")
	}
	if find() != 0 {
		t.Fatal("the setup window stayed after the icon ended")
	}
}

// capture saves window h as a PNG, as it is on the screen.
func capture(h uintptr, file string) error {
	// In the window's pixels: this thread is DPI-unaware otherwise.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	prev := user("SetThreadDpiAwarenessContext", ^uintptr(3))
	defer user("SetThreadDpiAwarenessContext", prev)
	var r rect
	user("GetWindowRect", h, uintptr(unsafe.Pointer(&r)))
	w, ht := int(r.R-r.L), int(r.B-r.T)
	if w <= 0 || ht <= 0 {
		return fmt.Errorf("window %dx%d", w, ht)
	}
	head := bitmapInfoHeader{Width: int32(w), Height: -int32(ht), Planes: 1, Bits: 32}
	head.Size = uint32(unsafe.Sizeof(head))
	var bits unsafe.Pointer
	dib := gdi("CreateDIBSection", 0, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return fmt.Errorf("no DIB")
	}
	defer gdi("DeleteObject", dib)
	dc := gdi("CreateCompatibleDC", 0)
	defer gdi("DeleteDC", dc)
	old := gdi("SelectObject", dc, dib)
	defer gdi("SelectObject", dc, old)
	// From the screen, as a person sees it (the window is in front).
	user("SetForegroundWindow", h)
	time.Sleep(300 * time.Millisecond)
	screen := user("GetDC", 0)
	const srcCopy = 0x00CC0020
	ok := gdi("BitBlt", dc, 0, 0, uintptr(w), uintptr(ht), screen, uintptr(r.L), uintptr(r.T), srcCopy)
	user("ReleaseDC", 0, screen)
	if ok == 0 && user("PrintWindow", h, dc, 0) == 0 {
		// No screen to copy (a session without a display): the window
		// draws itself into the bitmap.
		return fmt.Errorf("neither BitBlt nor PrintWindow worked")
	}
	gdi("GdiFlush")
	b := unsafe.Slice((*byte)(bits), w*ht*4)
	im := image.NewNRGBA(image.Rect(0, 0, w, ht))
	for i := 0; i < len(b); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = b[i+2], b[i+1], b[i], 255
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, im)
}

const (
	vkTab     = 0x09
	vkReturn  = 0x0D
	wmKeyDown = 0x0100
	wmKeyUp   = 0x0101
)

// key presses vk in the setup window h as a person would: to the control
// with the focus, through the message loop.
func key(h, vk uintptr) {
	to := focusOf(h)
	if to == 0 {
		to = h
	}
	user("PostMessageW", to, wmKeyDown, vk, 1)
	user("PostMessageW", to, wmKeyUp, vk, 1|3<<30)
}

// guiThreadInfo is GUITHREADINFO.
type guiThreadInfo struct {
	Size, Flags                             uint32
	Active, Focus, Capture, MenuOwner, Move uintptr
	Caret                                   uintptr
	CaretRect                               rect
}

// focusOf is the window with the focus on h's thread.
func focusOf(h uintptr) uintptr {
	var g guiThreadInfo
	g.Size = uint32(unsafe.Sizeof(g))
	if user("GetGUIThreadInfo", user("GetWindowThreadProcessId", h, 0), uintptr(unsafe.Pointer(&g))) == 0 {
		return 0
	}
	return g.Focus
}

// focusName is the layout name of the control with the focus in the open
// setup window, or "".
func focusName(h uintptr) string {
	f := focusOf(h)
	if f == 0 || user("GetParent", f) != h {
		return ""
	}
	n := make([]uint16, 64)
	user("GetWindowTextW", f, uintptr(unsafe.Pointer(&n[0])), 64)
	text := windows.UTF16ToString(n)
	// The button texts of manyDevices in Korean.
	switch text {
	case "로그인할 때 켜기":
		return "step:agent:button"
	case "로그인": // also an AI's Sign in: tell them apart by window
		return "step:tailscale:button"
	case "닫기":
		return "close"
	}
	return "button:" + text
}

func visibleButtons(parent uintptr) int {
	n := 0
	var b uintptr
	for {
		b = user("FindWindowExW", parent, b, uintptr(unsafe.Pointer(utf16p("Button"))), 0)
		if b == 0 {
			return n
		}
		if user("IsWindowVisible", b) != 0 {
			n++
		}
	}
}
