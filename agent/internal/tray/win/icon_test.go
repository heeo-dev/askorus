//go:build windows

package win

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/heeo-dev/askorus/agent/internal/tray"
	"golang.org/x/sys/windows"
)

// None of these show a window or an icon (TestRunAgain makes hidden windows
// only), except TestRealIcon, which runs only with ASKORUS_TEST_UI=1
// (docs/testing.md).

func px(p []byte, size, x, y int) (b, g, r, a byte) {
	i := (y*size + x) * 4
	return p[i], p[i+1], p[i+2], p[i+3]
}

func TestBaseWithoutResource(t *testing.T) {
	// A test program has no icon resource: the plain disc.
	const size = 32
	p := basePixels(size)
	if len(p) != size*size*4 {
		t.Fatalf("len %d", len(p))
	}
	if _, _, _, a := px(p, size, 0, 0); a != 0 {
		t.Errorf("corner alpha %d, want 0", a)
	}
	if b, g, r, a := px(p, size, size/2, size/2); a != 255 || b != 0x85 || g != 0xAD || r != 0xFF {
		t.Errorf("centre %x %x %x %x", b, g, r, a)
	}
}

func TestWithDot(t *testing.T) {
	const size = 32
	base := basePixels(size)
	if plain := withDot(base, size, tray.IconConnected); !bytes.Equal(plain, base) {
		t.Error("the plain picture has a dot")
	}
	cx, cy := size*74/100, size*74/100
	for _, i := range []tray.Icon{tray.IconAttention, tray.IconUpdate, tray.IconUpdating} {
		p := withDot(base, size, i)
		wb, wg, wr, _ := dotColor(i)
		if b, g, r, a := px(p, size, cx, cy); b != wb || g != wg || r != wr || a != 255 {
			t.Errorf("%v: dot centre %x %x %x %x", i, b, g, r, a)
		}
		// Away from the dot the logo stays as it was.
		if !bytes.Equal(p[:4*size], base[:4*size]) {
			t.Errorf("%v: the top row changed", i)
		}
		if bytes.Equal(withDot(base, size, i), base) {
			t.Errorf("%v: no dot", i)
		}
	}
	if !bytes.Equal(base, basePixels(size)) {
		t.Error("withDot changed its base")
	}
}

func TestMakeIcons(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		is := makeIcons(size)
		for i, h := range is {
			if h == 0 {
				t.Errorf("size %d picture %d: no icon", size, i)
			}
		}
		is.destroy()
	}
}

func TestBuildMenu(t *testing.T) {
	s := tray.Snapshot{Lang: tray.LangEn, Tailnet: tray.Tailnet{SignedIn: true, Account: "a"},
		Devices: []tray.Device{{ID: "d1", Name: "Phone"}}, Update: tray.Update{On: true, Can: true, Current: "1.0.0"},
		Logs: `C:\x`, Now: time.Now()}
	items := tray.Menu(s)
	ids := map[uintptr]tray.Item{}
	next := uintptr(1)
	hm := buildMenu(items, ids, &next)
	if hm == 0 {
		t.Fatal("no menu")
	}
	defer user("DestroyMenu", hm)
	if n := int(int32(user("GetMenuItemCount", hm))); n != len(items) {
		t.Fatalf("menu has %d items, want %d", n, len(items))
	}
	var leaves int
	var count func([]tray.Item)
	count = func(its []tray.Item) {
		for _, it := range its {
			switch {
			case it.Separator:
			case len(it.Children) > 0:
				count(it.Children)
			default:
				leaves++
			}
		}
	}
	count(items)
	if len(ids) != leaves || int(next) != leaves+1 {
		t.Fatalf("%d ids for %d items (next %d)", len(ids), leaves, next)
	}
	var revoke, quit bool
	for _, it := range ids {
		if it.Request != nil && it.Request.Do == tray.DoRevoke && it.Request.Arg == "d1" {
			revoke = true
		}
		if it.Request != nil && it.Request.Do == tray.DoQuit && it.Confirm {
			quit = true
		}
	}
	if !revoke || !quit {
		t.Fatalf("revoke %v, quit with a question %v", revoke, quit)
	}
}

// slowWriter blocks until it is let go, as an agent that does not read.
type slowWriter struct {
	mu    sync.Mutex
	b     bytes.Buffer
	start chan struct{}
}

func (w *slowWriter) Write(p []byte) (int, error) {
	<-w.start
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func TestRequestWriterNeverBlocks(t *testing.T) {
	w := &slowWriter{start: make(chan struct{})}
	rw := newRequestWriter(w, func(string, ...any) {})
	done := make(chan struct{})
	go func() {
		for range 100 {
			rw.send(tray.Request{Do: tray.DoUpdateCheck})
		}
		rw.send(tray.Request{Do: "not-a-request"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("send blocked on an agent that does not read")
	}
	close(w.start)
	time.Sleep(100 * time.Millisecond)
	w.mu.Lock()
	out := w.b.String()
	w.mu.Unlock()
	if !strings.HasPrefix(out, `{"do":"update-check"}`+"\n") || strings.Contains(out, "not-a-request") {
		t.Fatalf("sent %q", out)
	}
}

// TestRunAgain: R-254. Run ends with its pipe and a second Run in the same
// process works: the window classes go with the icon. Before, the second
// failed at RegisterClassEx, and TestRealIcon after TestRealHelper hung on
// a pipe nobody read. No state comes, so no icon shows: hidden windows only.
func TestRunAgain(t *testing.T) {
	for i := range 2 {
		inR, inW := io.Pipe()
		ended := make(chan error, 1)
		go func() { ended <- Run(inR, io.Discard, t.Logf) }()
		inW.Close()
		select {
		case err := <-ended:
			if err != nil {
				t.Fatalf("run %d: %v", i+1, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d did not end with its pipe", i+1)
		}
	}
}

// TestRealIcon shows the real icon for a few seconds, with a balloon it
// answers as shown once Windows took it (R-248), and ends it as the agent
// does: by closing the pipe.
func TestRealIcon(t *testing.T) {
	if os.Getenv("ASKORUS_TEST_UI") != "1" {
		t.Skip("shows an icon: ASKORUS_TEST_UI=1")
	}
	inR, inW := io.Pipe()
	out := &slowWriter{start: make(chan struct{})}
	close(out.start)
	ended := make(chan error, 1)
	go func() {
		err := Run(inR, out, t.Logf)
		inR.CloseWithError(fmt.Errorf("the icon ended: %v", err)) // a write fails, not hangs
		ended <- err
	}()
	send := func(m tray.ToIcon) {
		b, err := tray.EncodeToIcon(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inW.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	s := tray.Snapshot{Lang: tray.LangEn, Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}, Now: time.Now()}
	send(tray.ToIcon{Type: tray.TypeState, State: &s})
	time.Sleep(2 * time.Second)
	n := tray.Note(tray.LangEn, tray.NoteNewer, "1.0.1")
	send(tray.ToIcon{Type: tray.TypeNotify, Notice: &n, ID: "41"})
	time.Sleep(3 * time.Second)
	out.mu.Lock()
	said := out.b.String()
	out.mu.Unlock()
	if !strings.Contains(said, `{"do":"notice-shown","arg":"41"}`) {
		t.Errorf("the icon said %q", said)
	}
	inW.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the icon did not end with its pipe")
	}
}

func TestMenuAmpersand(t *testing.T) {
	// R-209: a phone named "A&B" shows as written, not as "AB" with B underlined.
	if got := menuText("Disconnect A&B…"); got != "Disconnect A&&B…" {
		t.Fatalf("%q", got)
	}
	s := tray.Snapshot{Lang: tray.LangEn, Devices: []tray.Device{{ID: "d1", Name: "A&B"}}, Now: time.Now()}
	items := tray.Menu(s)
	ids := map[uintptr]tray.Item{}
	next := uintptr(1)
	hm := buildMenu(items, ids, &next)
	defer user("DestroyMenu", hm)
	for pos, it := range items {
		if len(it.Children) == 0 || it.Children[0].Request == nil || it.Children[0].Request.Do != tray.DoRevoke {
			continue
		}
		sub := user("GetSubMenu", hm, uintptr(pos))
		var buf [128]uint16
		const mfByPosition = 0x400
		n := user("GetMenuStringW", sub, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), mfByPosition)
		if got := windows.UTF16ToString(buf[:n]); got != "Disconnect A&&B…" {
			t.Fatalf("menu text %q", got)
		}
		return
	}
	t.Fatal("no devices menu")
}
