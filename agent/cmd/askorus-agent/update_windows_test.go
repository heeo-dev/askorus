package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/update"
)

// oldAgentHandsOver does what an agent before 0.7.0 does before it starts
// update-finish: the new program in place, the record, and the lock in its
// agent folder handed to update-finish (this test's pid). The install's
// lock it does not know. installedSelf says the program is the installed
// agent, as it is after the swap.
func oldAgentHandsOver(t *testing.T, p *updatePC) (installLock string) {
	t.Helper()
	wasSelf := installedSelf
	t.Cleanup(func() { installedSelf = wasSelf })
	installedSelf = func() (string, error) { return p.exe, nil }
	ld, err := installLockDir()
	if err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(filepath.Dir(p.exe), "staged.exe")
	if err := os.WriteFile(staged, []byte("agent 0.5.1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := update.Swap(p.exe, staged, runtime.GOOS); err != nil {
		t.Fatal(err)
	}
	if err := update.WriteProgress(p.dir, update.Progress{From: "0.6.7", To: "0.7.0", State: update.ProgressSwapped, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := update.Lock(p.dir, os.Getpid(), func(int) bool { return true }); err != nil {
		t.Fatal(err)
	}
	return ld
}

// R-232: an agent before 0.7.0 hands update-finish only its agent folder's
// lock. update-finish takes the install's too: while the new agent is on
// trial both are held, so its shell-sync, an uninstall or an install of
// this version waits; the shortcut and the entry are written under both
// once it has taken; nothing is removed; both go at the end.
func TestUpdateFinishFromAnOldAgentTakesBothLocks(t *testing.T) {
	p := newUpdatePC(t)
	ld := oldAgentHandsOver(t, p)
	me := os.Getpid()
	both := func() bool { return update.LockHolder(ld) == me && update.LockHolder(p.dir) == me }
	var onTrial, atSync []bool
	launch := updateLaunch
	updateLaunch = func(exe string, args []string, dir, log string) (int, error) {
		if args[0] == "serve" {
			onTrial = append(onTrial, both())
		}
		return launch(exe, args, dir, log)
	}
	updateShellSync = func() error { atSync = append(atSync, both()); return nil }
	wasBack := updateShellBack
	t.Cleanup(func() { updateShellBack = wasBack })
	backs := 0
	updateShellBack = func(string, string) error { backs++; return nil }

	if err := updateFinishCmd(p.dir, []string{"111", "0.6.7", "0.7.0", "1"}); err != nil {
		t.Fatal(err)
	}
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressDone {
		t.Fatalf("progress: %+v", pr)
	}
	if len(onTrial) != 1 || !onTrial[0] {
		t.Fatalf("the new agent ran on trial without both locks held: %v", onTrial)
	}
	if len(atSync) != 1 || !atSync[0] {
		t.Fatalf("the shortcut and the entry were written without both locks: %v", atSync)
	}
	if backs != 0 {
		t.Fatal("an update that took removed the shortcut and the entry")
	}
	if update.LockHolder(ld) != 0 || update.LockHolder(p.dir) != 0 {
		t.Fatal("a lock stays after the update")
	}
}

// R-232: the new version did not come up and the update went back to a
// version before 0.7.0: what the new version may have written (the
// shortcut, the marker, the entry) is removed, as that version has no
// uninstall-ui behind the entry.
func TestUpdateFinishBackToAnOldAgentRemovesTheEntry(t *testing.T) {
	p := newUpdatePC(t)
	oldAgentHandsOver(t, p)
	p.comesUp = func(prog []byte) bool { return string(prog) != "agent 0.5.1" }
	wasBack := updateShellBack
	t.Cleanup(func() { updateShellBack = wasBack })
	var backs []string
	updateShellBack = func(exe, from string) error {
		if !samePlace(exe, p.exe) {
			t.Errorf("removed for %s", exe)
		}
		backs = append(backs, from)
		return nil
	}
	if err := updateFinishCmd(p.dir, []string{"111", "0.6.7", "0.7.0", "1"}); err != nil {
		t.Fatal(err)
	}
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressRolledBack {
		t.Fatalf("progress: %+v", pr)
	}
	if len(backs) != 1 || backs[0] != "0.6.7" {
		t.Fatalf("removed %v", backs)
	}
	if p.synced != 0 {
		t.Fatal("written for an update that did not take")
	}
}

// R-232: settleProgress counts an update as under way while a running
// program holds either lock: an agent before 0.7.0 holds only its agent
// folder's.
func TestSettleProgressSeesTheOldAgentsLock(t *testing.T) {
	p := newUpdatePC(t)
	wasSelf := installedSelf
	t.Cleanup(func() { installedSelf = wasSelf })
	installedSelf = func() (string, error) { return p.exe, nil }
	ld, err := installLockDir()
	if err != nil {
		t.Fatal(err)
	}
	p.alive[500] = true
	staged := update.Sibling(p.exe, runtime.GOOS, "new")
	for _, held := range []string{p.dir, ld} {
		os.WriteFile(filepath.Join(held, "update.lock"), []byte("500"), 0o600)
		os.WriteFile(staged, []byte("agent 0.5"), 0o755)
		update.WriteProgress(p.dir, update.Progress{From: "0.6.7", To: "0.7.0", State: update.ProgressFinishing, At: time.Now()})
		version = "0.7.0"
		settleProgress(p.dir)
		if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressFinishing {
			t.Errorf("%s held: settled under way: %+v", held, pr)
		}
		if _, err := os.Stat(staged); err != nil {
			t.Errorf("%s held: the program an update under way downloads was removed", held)
		}
		os.Remove(filepath.Join(held, "update.lock"))
	}
	if update.LockHolder(ld) != 0 || update.LockHolder(p.dir) != 0 {
		t.Fatal("settleProgress kept a lock")
	}
	settleProgress(p.dir)
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressDone {
		t.Errorf("free: %+v", pr)
	}
	if _, err := os.Stat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Error("left behind with no update under way")
	}
}

// R-232: after going back to a version before 0.7.0 the install's own
// shortcut, marker and entry go; going back to 0.7.0 or later, or a
// program that is not at the install place, changes nothing.
func TestShellAfterRollback(t *testing.T) {
	places := testShell(t)
	target := installTarget()
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("installed"), 0o755)
	if err := writeShell(places, target, true); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(filepath.Dir(target), shellMarker)
	there := func() (entry, link, mark bool) {
		entry, _, _ = entryOwned(places, target)
		link, _, _ = linkOwned(places, target)
		_, err := os.Stat(marker)
		return entry, link, err == nil
	}
	elsewhere := filepath.Join(t.TempDir(), "askorus-agent.exe")
	os.WriteFile(elsewhere, []byte("dev"), 0o755)
	for _, c := range []struct{ exe, from string }{{target, "0.7.0"}, {target, "0.7.1"}, {target, "dev"}, {elsewhere, "0.6.7"}} {
		if err := shellAfterRollback(c.exe, c.from); err != nil {
			t.Fatal(err)
		}
		if e, l, m := there(); !e || !l || !m {
			t.Fatalf("%s from %s removed: entry %v, link %v, marker %v", c.exe, c.from, e, l, m)
		}
	}
	if err := shellAfterRollback(target, "0.6.7"); err != nil {
		t.Fatal(err)
	}
	if e, l, m := there(); e || l || m {
		t.Fatalf("back to 0.6.7 left: entry %v, link %v, marker %v", e, l, m)
	}
}
