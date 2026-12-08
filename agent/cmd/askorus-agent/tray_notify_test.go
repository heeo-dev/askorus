package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	checked(t, restarted, tray.NewerKey("0.7.3"))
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

// R-248: a balloon the icon took but did not say it showed (Windows did
// not take it, or the icon ended first) is not in the record: the next
// icon tells it (#89 second review).
func TestTrayHostRecordsOnlyAnswered(t *testing.T) {
	r := newHostRig(t, false, func(h *trayHost) {
		d := &trayDeps{dir: h.dir}
		h.due = d.due
		h.snapshot = func() tray.Snapshot {
			return tray.Snapshot{Lang: tray.LangEn, SetupDone: true, Now: time.Now(),
				Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
		}
		spawn, n := h.spawn, 0
		h.spawn = func() (trayChild, error) {
			c, err := spawn()
			if n++; n == 1 {
				c.(*fakeChild).noAck.Store(true) // the first icon never answers
			}
			return c, err
		}
	})
	c := r.next(t)
	c.state(t)
	if got := c.notes(300 * time.Millisecond); len(got) != 1 {
		t.Fatalf("first icon: %+v", got)
	}
	if _, ok := loadTold(r.h.dir)[tray.NewerKey("1.0.1")]; ok {
		t.Fatal("recorded with no answer")
	}
	c.die()
	c2 := r.next(t)
	c2.state(t)
	if got := c2.notes(300 * time.Millisecond); len(got) != 1 {
		t.Fatalf("the next icon: %+v", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, ok := loadTold(r.h.dir)[tray.NewerKey("1.0.1")]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not recorded after the answer")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The record is the agent's own file: uninstall -all deletes it, its lock
// and a copy being written too (self-install test 'uninstall-ui with the
// settings').
func TestTrayToldIsAnAgentFile(t *testing.T) {
	for _, name := range []string{trayToldFile, trayToldLock, "." + trayToldFile + ".123"} {
		if file, _ := agentFile(name); !file {
			t.Errorf("%s is not an agent file", name)
		}
	}
}

// shown is what d tells in s, every balloon reaching the icon and shown.
func shown(d *trayDeps, s tray.Snapshot) []tray.Notice {
	out, answers := sent(d, s)
	for _, f := range answers {
		f(true)
	}
	return out
}

// sent is what d tells in s, every balloon reaching the icon, and the
// icon's answers to call.
func sent(d *trayDeps, s tray.Snapshot) ([]tray.Notice, []func(bool)) {
	var out []tray.Notice
	var answers []func(bool)
	d.due(s, func(n tray.Notice, answer func(bool)) bool {
		out = append(out, n)
		answers = append(answers, answer)
		return true
	})
	return out, answers
}

// checked is Check for updates telling key, and the icon showing it.
func checked(t *testing.T, d *trayDeps, key string) {
	t.Helper()
	ok, answer := d.reserve(key)
	if !ok {
		t.Fatalf("%s is on its way", key)
	}
	if answer != nil {
		answer(true)
	}
}

// R-244: a balloon that did not reach the icon (the pipe broke) is not
// put in the record: it is told the next time (#89 review).
func TestTrayToldOnlyWhenShown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := tray.Snapshot{Lang: tray.LangEn, Now: now, Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
	d := &trayDeps{dir: dir}
	tries := 0
	d.due(s, func(tray.Notice, func(bool)) bool { tries++; return false })
	if tries != 1 {
		t.Fatalf("%d tries", tries)
	}
	other, answers := sent(&trayDeps{dir: dir}, s)
	if len(other) != 1 {
		t.Fatalf("after a restart: %+v", other)
	}
	answers[0](false)
	// Sent, and the icon says it was not shown: told the next time.
	got, answers := sent(d, s)
	if len(got) != 1 {
		t.Fatalf("the same agent: %+v", got)
	}
	answers[0](false)
	if got := shown(d, s); len(got) != 1 {
		t.Fatalf("after no answer: %+v", got)
	}
}

// R-248, R-249: a balloon sent is marked as being sent, in the record,
// and recorded as shown only on the icon's answer (#89 second and third
// review). While it waits it is not told again, by this agent or another
// one on the folder; with no answer within trayToldWait it is; an old
// sending's "not shown" does not take the new one's mark away, and a late
// "shown" counts.
func TestTrayToldOnAnswer(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := tray.Snapshot{Lang: tray.LangEn, Now: now, Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
	d := &trayDeps{dir: dir}
	got, answers := sent(d, s)
	if len(got) != 1 {
		t.Fatalf("first: %+v", got)
	}
	if _, ok := loadTold(dir)[tray.NewerKey("1.0.1")]; ok {
		t.Fatal("recorded before the answer")
	}
	if again, _ := sent(d, s); len(again) != 0 {
		t.Fatalf("told again while the answer is awaited: %+v", again)
	}
	if again, _ := sent(&trayDeps{dir: dir}, s); len(again) != 0 {
		t.Fatalf("another agent while the answer is awaited: %+v", again)
	}
	later := s
	later.Now = now.Add(trayToldWait + time.Second)
	again, answers2 := sent(d, later)
	if len(again) != 1 {
		t.Fatalf("after the wait: %+v", again)
	}
	answers[0](false) // the first sending's answer, late
	if again, _ := sent(&trayDeps{dir: dir}, later); len(again) != 0 {
		t.Fatalf("an old answer took the new mark away: %+v", again)
	}
	answers2[0](true)
	if _, ok := loadTold(dir)[tray.NewerKey("1.0.1")]; !ok {
		t.Fatal("not recorded on the answer")
	}
	if again := shown(&trayDeps{dir: dir}, later); len(again) != 0 {
		t.Fatalf("after the answer: %+v", again)
	}
}

// R-252: shown by the icon but not written (the disk refused): not shown
// again, written the next time (#89 third review).
func TestTrayToldShownNotWritten(t *testing.T) {
	dir := t.TempDir()
	s := tray.Snapshot{Lang: tray.LangEn, Now: time.Now(), Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
	d := &trayDeps{dir: dir}
	got, answers := sent(d, s)
	if len(got) != 1 {
		t.Fatalf("first: %+v", got)
	}
	saved := writeTold
	t.Cleanup(func() { writeTold = saved })
	writeTold = func(string, []byte) error { return errors.New("disk full") }
	answers[0](true)
	if _, ok := loadTold(dir)[tray.NewerKey("1.0.1")]; ok {
		t.Fatal("written although the disk refused")
	}
	writeTold = saved
	if again, _ := sent(d, s); len(again) != 0 {
		t.Fatalf("shown again: %+v", again)
	}
	r := loadRecord(dir)
	if _, ok := r.Told[tray.NewerKey("1.0.1")]; !ok || len(r.Sending) != 0 {
		t.Fatalf("record %+v", r)
	}
}

// R-248: an AI's ended sign-in is told again when unanswered: the sign-in
// the record had stays until the answer.
func TestTrayToldSignedOutOnAnswer(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := tray.Snapshot{Lang: tray.LangEn, Now: now, AIs: []tray.AI{{ID: "codex", State: tray.AIReady}}}
	d := &trayDeps{dir: dir}
	shown(d, s) // signed in: no balloon, the record knows it
	s.AIs[0].State = tray.AISignedOut
	got, answers := sent(d, s)
	if len(got) != 1 {
		t.Fatalf("signed out: %+v", got)
	}
	if _, ok := loadTold(dir)["ai-ready:codex"]; !ok {
		t.Fatal("the sign-in left the record before the answer")
	}
	// Another agent on the folder sees it is on its way.
	if got := shown(&trayDeps{dir: dir}, s); len(got) != 0 {
		t.Fatalf("another agent while it is on its way: %+v", got)
	}
	answers[0](false)
	if got := shown(&trayDeps{dir: dir}, s); len(got) != 1 {
		t.Fatalf("after no answer: %+v", got)
	}
	seen := loadTold(dir)
	if _, ok := seen["ai-ready:codex"]; ok {
		t.Fatalf("record after the answer %v", seen)
	}
	if got := shown(&trayDeps{dir: dir}, s); len(got) != 0 {
		t.Fatalf("told twice: %+v", got)
	}
}

// R-252: Check for updates and the balloon of its own share one mark for
// the new version (#89 third review): no two balloons for it at once, and
// once the icon showed the answer the version is not told again by itself.
func TestTrayCheckSharesTheMark(t *testing.T) {
	dir := t.TempDir()
	d := &trayDeps{dir: dir}
	w := trayWork{
		updateWhy: func() string { return "" },
		check: func(context.Context) (update.Found, error) {
			return update.Found{Current: "1.0.0", Latest: "1.0.1", Newer: true}, nil
		},
		reserve: d.reserve,
	}
	s := tray.Snapshot{Lang: tray.LangEn, Now: time.Now(), Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
	do, outs := actRigOut(t, w)
	do(tray.Request{Do: tray.DoUpdateCheck})
	got := outs()
	if len(got) != 1 || got[0].m.Notice == nil || got[0].m.Notice.Text != noteText(tray.NoteNewer, "1.0.1") || got[0].answer == nil {
		t.Fatalf("told %+v", got)
	}
	if again, _ := sent(d, s); len(again) != 0 {
		t.Fatalf("the balloon of its own while the answer is on its way: %+v", again)
	}
	got[0].answer(true)
	if _, ok := loadTold(dir)[tray.NewerKey("1.0.1")]; !ok {
		t.Fatal("not recorded on the answer")
	}
	if again, _ := sent(d, s); len(again) != 0 {
		t.Fatalf("told by itself after the answer: %+v", again)
	}

	// The other way: the balloon of its own is on its way, so the check
	// adds none; not shown, the next check tells it.
	dir2 := t.TempDir()
	d2 := &trayDeps{dir: dir2}
	w.reserve = d2.reserve
	do2, outs2 := actRigOut(t, w)
	own, answers := sent(d2, s)
	if len(own) != 1 {
		t.Fatalf("own: %+v", own)
	}
	do2(tray.Request{Do: tray.DoUpdateCheck})
	if got := outs2(); len(got) != 0 {
		t.Fatalf("the check doubled it: %+v", got)
	}
	answers[0](false)
	do2(tray.Request{Do: tray.DoUpdateCheck})
	if got := outs2(); len(got) != 1 {
		t.Fatalf("the check after no answer: %+v", got)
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
	checked(t, other, tray.NewerKey("1.0.1"))
	checked(t, d, tray.NewerKey("1.0.2"))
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

// R-249: the record is read again before each decision, so what another
// agent told meanwhile is not told twice (#89 second review).
func TestTrayToldReadBeforeDeciding(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := tray.Snapshot{Lang: tray.LangEn, Now: now}
	d := &trayDeps{dir: dir}
	shown(d, s) // has read the record: empty
	s.Update = tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}
	if got := shown(&trayDeps{dir: dir}, s); len(got) != 1 {
		t.Fatalf("the other agent: %+v", got)
	}
	if got := shown(d, s); len(got) != 0 {
		t.Fatalf("told twice: %+v", got)
	}
}

// R-249: changes of the record wait for its lock: agents writing at once
// lose nothing, and one that cannot get the lock writes nothing.
func TestTrayToldLock(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			checked(t, &trayDeps{dir: dir}, fmt.Sprintf("pair:%d", i))
		}()
	}
	wg.Wait()
	if got := loadTold(dir); len(got) != 8 {
		t.Fatalf("record %v", got)
	}
	unlock, err := lockTold(dir)
	if err != nil {
		t.Fatal(err)
	}
	saved := trayToldLockWait
	trayToldLockWait = 100 * time.Millisecond
	t.Cleanup(func() { trayToldLockWait = saved })
	checked(t, &trayDeps{dir: dir}, "pair:locked")
	if _, ok := loadTold(dir)["pair:locked"]; ok {
		t.Fatal("written while another held the lock")
	}
	unlock()
	checked(t, &trayDeps{dir: dir}, "pair:locked")
	if _, ok := loadTold(dir)["pair:locked"]; !ok {
		t.Fatal("not written after the lock was let go")
	}
}

// The record of the older form (only what was told) is read as it is.
func TestTrayToldOldRecord(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := `{"newer:1.0.1": "` + now.Format(time.RFC3339Nano) + `"}`
	if err := os.WriteFile(filepath.Join(dir, trayToldFile), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := tray.Snapshot{Lang: tray.LangEn, Now: now, Update: tray.Update{On: true, Can: true, Current: "1.0.0", Latest: "1.0.1", Newer: true}}
	if got := shown(&trayDeps{dir: dir}, s); len(got) != 0 {
		t.Fatalf("told again: %+v", got)
	}
}
