package main

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/update"
)

// An update on a bad day (#72): the line goes while the new program comes,
// or the drive has no room for it. Nothing changes, no part of a program
// is left, the agent goes on, and what is said tells why.

func badDayKept(t *testing.T, p *updatePC) {
	t.Helper()
	if p.program() != "agent 0.5.0" {
		t.Fatalf("the program is %q", p.program())
	}
	if _, err := os.Stat(update.Sibling(p.exe, runtime.GOOS, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("part of the new program was left")
	}
	if len(p.launches) != 0 {
		t.Fatalf("launches: %q", p.launches)
	}
}

func TestUpdateNowOnABadDay(t *testing.T) {
	for _, c := range []struct {
		name   string
		set    func(p *updatePC)
		en, ko string
	}{
		{"the line goes", func(p *updatePC) { p.cut = true }, "was cut off", "받다가 끊겨"},
		{"no room", func(*updatePC) { update.DiskMargin = 1 << 60 }, "not enough disk space", "디스크 공간이 모자라"},
	} {
		t.Run(c.name, func(t *testing.T) {
			saved := update.DiskMargin
			t.Cleanup(func() { update.DiskMargin = saved })
			p := newUpdatePC(t)
			p.running()
			c.set(p)
			out, err := p.run("now")
			if err == nil || !strings.Contains(err.Error(), c.en) || !strings.Contains(err.Error(), c.ko) || !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatalf("now: %v\n%s", err, out)
			}
			badDayKept(t, p)
			if !p.alive[111] || !p.up {
				t.Fatal("the running agent was stopped")
			}
			if pr, ok := update.ReadProgress(p.dir); ok {
				t.Fatalf("a record of an update that never began: %+v", pr)
			}
		})
	}
}

// From the phone: the hold on questions is let go, the record says the
// update was not taken and why, and the agent does not end.
func TestPhoneUpdaterOnABadDay(t *testing.T) {
	e := newPhoneEnv(t)
	e.cut = true
	w := &fakeWork{}
	if err := e.u.Start(e.phone, "0.5.1", w); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(w.held()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the hold was never let go")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if h := w.held(); !h[0] || h[1] {
		t.Fatalf("holds %v", h)
	}
	pr, _ := update.ReadProgress(e.dir)
	if pr.State != update.ProgressNotTaken || !strings.Contains(pr.Reason, "cut off") || !strings.Contains(pr.Reason, "끊겨") {
		t.Fatalf("progress: %+v", pr)
	}
	select {
	case <-e.ended:
		t.Fatal("the agent ended although nothing was taken")
	default:
	}
	badDayKept(t, e.updatePC)
	// The line is back: it can be tried again at once.
	e.mu.Lock()
	e.cut = false
	e.mu.Unlock()
	if err := e.u.Start(e.phone, "0.5.1", w); err != nil {
		t.Fatalf("again: %v", err)
	}
	<-e.ended
	<-e.done
	if e.program() != "agent 0.5.1" {
		t.Fatalf("the program is %q", e.program())
	}
}
