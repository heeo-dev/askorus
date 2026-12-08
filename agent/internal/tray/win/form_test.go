//go:build windows

package win

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// With the real fonts at 96, 144 and 192 DPI, in both languages, nothing
// of the install and uninstall windows overlaps, leaves the window or is
// cut (a check box's label beside its box).
func TestFormLayoutRealFonts(t *testing.T) {
	before := gdiObjects()
	for _, dpi := range []int{96, 144, 192} {
		for _, lang := range []string{tray.LangKo, tray.LangEn} {
			place := `C:\Users\someone-with-a-long-name\AppData\Local\Programs\Askorus`
			for _, v := range []tray.FormView{tray.InstallForm(lang, place), tray.UninstallForm(lang, place)} {
				body, bold := messageFonts(dpi)
				if body == 0 || bold == 0 {
					t.Fatalf("no font at %d dpi", dpi)
				}
				m, done := measurer(body, bold)
				l := tray.LayoutForm(v, m, dpi)
				for i, c := range l.Controls {
					width := 0
					switch c.Kind {
					case tray.KindText:
						width = c.W
					case tray.KindCheck:
						width = c.W - 20*dpi/96
					}
					w, h := m(c.Text, c.Font, width)
					if c.Kind == tray.KindCheck {
						w += 20 * dpi / 96
					}
					if w > c.W || h > c.H {
						t.Errorf("%d dpi %s: %s %q needs %dx%d, has %dx%d", dpi, lang, c.Name, c.Text, w, h, c.W, c.H)
					}
					if c.X+c.W > l.W || c.Y+c.H > l.H {
						t.Errorf("%d dpi %s: %s leaves the window", dpi, lang, c.Name)
					}
					for _, d := range l.Controls[i+1:] {
						if c.X < d.X+d.W && d.X < c.X+c.W && c.Y < d.Y+d.H && d.Y < c.Y+c.H {
							t.Errorf("%d dpi %s: %s and %s overlap", dpi, lang, c.Name, d.Name)
						}
					}
				}
				done()
				gdi("DeleteObject", body)
				gdi("DeleteObject", bold)
			}
		}
	}
	if after := gdiObjects(); after > before+2 {
		t.Errorf("GDI objects %d before, %d after", before, after)
	}
}

// TestRealForm opens the real install window twice: a check box is
// cleared and Install pressed, then the window is closed (Cancel). Only
// with ASKORUS_TEST_UI=1.
func TestRealForm(t *testing.T) {
	if os.Getenv("ASKORUS_TEST_UI") != "1" {
		t.Skip("shows a window: ASKORUS_TEST_UI=1")
	}
	const bmSetCheck, bstUnchecked = 0x00F1, 0
	find := func() uintptr {
		for range 100 {
			if h := user("FindWindowW", uintptr(unsafe.Pointer(utf16p(formClass))), 0); h != 0 {
				return h
			}
			time.Sleep(50 * time.Millisecond)
		}
		return 0
	}
	id := func(name string) uintptr {
		for i, c := range formOpen.layout.Controls {
			if c.Name == name {
				return uintptr(formFirstID + i)
			}
		}
		return 0
	}
	v := tray.InstallForm(tray.LangKo, `C:\Askorus`)
	go func() {
		hw := find()
		time.Sleep(500 * time.Millisecond)
		// What a click does: the box cleared, then the button's command
		// (BM_CLICK needs the window in front, which a test cannot ask for).
		user("SendMessageW", user("GetDlgItem", hw, id("check:1")), bmSetCheck, bstUnchecked, 0)
		user("PostMessageW", hw, wmCommand, id("ok"), user("GetDlgItem", hw, id("ok")))
		time.Sleep(5 * time.Second)
		if user("IsWindow", hw) != 0 {
			user("PostMessageW", hw, wmClose, 0, 0) // never left open
		}
	}()
	checks, ok := Form(v)
	if !ok || len(checks) != 2 || !checks[0] || checks[1] {
		t.Fatalf("install pressed: %v %v", checks, ok)
	}
	go func() {
		hw := find()
		time.Sleep(500 * time.Millisecond)
		user("PostMessageW", hw, wmClose, 0, 0)
	}()
	if _, ok := Form(v); ok {
		t.Fatal("closed window counted as Install")
	}
}
