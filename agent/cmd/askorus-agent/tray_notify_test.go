package main

import (
	"bytes"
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
	first := shown(d, s)
	if len(first) != 3 {
		t.Fatalf("first: %+v", first)
	}
	if again := shown(d, s); len(again) != 0 {
		t.Fatalf("again: %+v", again)
	}
	restarted := &trayDeps{dir: dir}
	if again := shown(restarted, s); len(again) != 0 {
		t.Fatalf("after a restart: %+v", again)
	}
	// Check for updates said the next version itself: not told again.
	restarted.markTold(tray.NewerKey("0.7.3"), s)
	s.Update.Latest = "0.7.3"
	if again := shown(&trayDeps{dir: dir}, s); len(again) != 0 {
		t.Fatalf("answered already: %+v", again)
	}
	// A broken record is an empty one: told again, not stuck.
	os.WriteFile(filepath.Join(dir, trayToldFile), []byte("{"), 0o600)
	if again := shown(&trayDeps{dir: dir}, s); len(again) == 0 {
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

// shown is what d tells in s, every balloon reaching the icon.
func shown(d *trayDeps, s tray.Snapshot) []tray.Notice {
	var out []tray.Notice
	d.due(s, func(n tray.Notice) bool { out = append(out, n); return true })
	return out
}

// R-244: a balloon that did not reach the icon (the pipe broke) is not
// put in the record: it is told the next time (#89 review).
func TestTrayToldOnlyWhenShown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := tray.Snapshot{Lang: tray.LangEn, Now: now, Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
	d := &trayDeps{dir: dir}
	tries := 0
	d.due(s, func(tray.Notice) bool { tries++; return false })
	if tries != 1 {
		t.Fatalf("%d tries", tries)
	}
	if got := shown(&trayDeps{dir: dir}, s); len(got) != 1 {
		t.Fatalf("after a restart: %+v", got)
	}
	if got := shown(d, s); len(got) != 1 {
		t.Fatalf("the same agent: %+v", got)
	}
}

// R-244: the record keeps what another agent wrote meanwhile; one too
// large or broken is started again.
func TestTrayToldFile(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := tray.Snapshot{Lang: tray.LangEn, Now: now}
	d := &trayDeps{dir: dir}
	shown(d, s) // read the record: empty
	// The other agent tells about 1.0.1 meanwhile.
	other := &trayDeps{dir: dir}
	other.markTold(tray.NewerKey("1.0.1"), s)
	d.markTold(tray.NewerKey("1.0.2"), s)
	got := loadTold(dir)
	for _, v := range []string{"1.0.1", "1.0.2"} {
		if _, ok := got[tray.NewerKey(v)]; !ok {
			t.Errorf("%s lost: %v", v, got)
		}
	}
	for name, b := range map[string][]byte{"too large": bytes.Repeat([]byte(" "), trayToldMax+1), "broken": []byte("{\"a\":"), "not an object": []byte("[1]")} {
		os.WriteFile(filepath.Join(dir, trayToldFile), b, 0o600)
		if seen := loadTold(dir); len(seen) != 0 {
			t.Errorf("%s: %v", name, seen)
		}
		s.Update = tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.3", Newer: true}
		if got := shown(&trayDeps{dir: dir}, s); len(got) != 1 {
			t.Errorf("%s: told %+v", name, got)
		}
		if fi, _ := os.Stat(filepath.Join(dir, trayToldFile)); fi == nil || fi.Size() > 1000 {
			t.Errorf("%s: not started again", name)
		}
	}
}
