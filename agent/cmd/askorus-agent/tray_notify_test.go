package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// R-242: the balloons the icon tells by itself are told once, also over a
// restart of the agent: the record is in the agent folder.
func TestTrayToldOnce(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	update.WriteProgress(dir, update.Progress{From: "0.7.0", To: "0.7.1", State: update.ProgressDone, At: now.Add(-time.Minute)})
	s := tray.Snapshot{Lang: tray.LangEn, Now: now, Tailnet: tray.Tailnet{SignedIn: true, KeyExpiry: now.Add(3 * 24 * time.Hour)},
		Update: tray.Update{On: true, Can: true, Current: "0.7.1", Latest: "0.7.2", Newer: true}}
	d := &trayDeps{dir: dir}
	first := d.due(s)
	if len(first) != 3 {
		t.Fatalf("first: %+v", first)
	}
	if again := d.due(s); len(again) != 0 {
		t.Fatalf("again: %+v", again)
	}
	restarted := &trayDeps{dir: dir}
	if again := restarted.due(s); len(again) != 0 {
		t.Fatalf("after a restart: %+v", again)
	}
	// Check for updates said the next version itself: not told again.
	restarted.markTold(tray.NewerKey("0.7.3"), s)
	s.Update.Latest = "0.7.3"
	if again := (&trayDeps{dir: dir}).due(s); len(again) != 0 {
		t.Fatalf("answered already: %+v", again)
	}
	// A broken record is an empty one: told again, not stuck.
	os.WriteFile(filepath.Join(dir, trayToldFile), []byte("{"), 0o600)
	if again := (&trayDeps{dir: dir}).due(s); len(again) == 0 {
		t.Fatal("nothing told after the record broke")
	}
	b, _ := os.ReadFile(filepath.Join(dir, trayToldFile))
	if !strings.Contains(string(b), "newer:0.7.3") {
		t.Fatalf("record %s", b)
	}
}

// The host shows what is due while an icon is there: once, not on every
// tick, and with the real record.
func TestTrayHostTellsDue(t *testing.T) {
	var d *trayDeps
	r := newHostRig(t, false, func(h *trayHost) {
		d = &trayDeps{dir: h.dir}
		h.due = d.due
		h.snapshot = func() tray.Snapshot {
			return tray.Snapshot{Lang: tray.LangEn, SetupDone: true, Now: time.Now(),
				Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
		}
	})
	c := r.next(t)
	c.state(t)
	want := tray.Note(tray.LangEn, tray.NoteNewer, "1.0.1")
	if got := c.notes(300 * time.Millisecond); len(got) != 1 || got[0] != want {
		t.Fatalf("first icon: %+v", got)
	}
	c.die()
	c2 := r.next(t)
	c2.state(t)
	if got := c2.notes(300 * time.Millisecond); len(got) != 0 {
		t.Fatalf("the icon started again: %+v", got)
	}
}

// The record is the agent's own file: uninstall -all deletes it, and a
// copy being written too (self-install test 'uninstall-ui with the
// settings').
func TestTrayToldIsAnAgentFile(t *testing.T) {
	for _, name := range []string{trayToldFile, "." + trayToldFile + ".123"} {
		if file, _ := agentFile(name); !file {
			t.Errorf("%s is not an agent file", name)
		}
	}
}
