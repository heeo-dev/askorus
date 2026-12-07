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
				l := tray.LayoutHelper(tray.Helper(s), m, dpi)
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
	ended := make(chan error, 1)
	go func() { ended <- Run(inR, io.Discard, t.Logf) }()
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
	send(tray.ToIcon{Type: tray.TypeState, State: &s})
	send(tray.ToIcon{Type: tray.TypeShowSetup})
	waitFor("the setup window did not open", func() bool { return find() != 0 && user("IsWindowVisible", find()) != 0 })
	time.Sleep(3 * time.Second)
	if f := os.Getenv("ASKORUS_TEST_UI_SHOT"); f != "" {
		if err := capture(find(), f); err != nil {
			t.Error(err)
		}
	}
	// Every button is there and shown: Start at sign-in, Sign in, a
	// Disconnect for each phone, Close.
	if n, want := visibleButtons(find()), 2+len(s.Devices)+1; n != want {
		t.Errorf("%d buttons shown, want %d", n, want)
	}
	// A new state is shown in the open window.
	s.Devices = s.Devices[:1]
	send(tray.ToIcon{Type: tray.TypeState, State: &s})
	time.Sleep(time.Second)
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
