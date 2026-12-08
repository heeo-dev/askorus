package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// parentHandsOver is an updater of 0.7.0 or later (pid parent) that holds
// both locks and hands them over once update-finish says it takes over;
// with keep it never does.
func parentHandsOver(t *testing.T, p *updatePC, install string, keep bool) (parent int) {
	t.Helper()
	parent = os.Getppid()
	p.mu.Lock()
	p.alive[parent] = true
	p.mu.Unlock()
	for _, d := range []string{install, p.dir} {
		if _, err := update.Lock(d, parent, func(int) bool { return true }); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { update.ReleaseLock(d, parent) })
	}
	if keep {
		return parent
	}
	go func() {
		for range 400 {
			if pr, ok := update.ReadProgress(p.dir); ok && pr.State != update.ProgressSwapped {
				for _, d := range []string{install, p.dir} {
					update.TransferLock(d, parent, os.Getpid())
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return parent
}

// R-235: an update between versions of 0.7.0 or later. update-finish does
// not wait for the install's lock its parent holds (the parent hands both
// over only after the takeover is said): it says it takes over at once,
// and goes on only with both locks its own.
func TestUpdateFinishFromANewAgentSaysAtOnce(t *testing.T) {
	p := newUpdatePC(t)
	ld := oldAgentHandsOver(t, p)
	update.ReleaseLock(p.dir, os.Getpid()) // this parent holds both itself
	parentHandsOver(t, p, ld, false)
	was := updateWaitLock
	t.Cleanup(func() { updateWaitLock = was })
	updateWaitLock = 2 * time.Second
	me := os.Getpid()
	var onTrial []bool
	launch := updateLaunch
	updateLaunch = func(exe string, args []string, dir, log string) (int, error) {
		if args[0] == "serve" {
			onTrial = append(onTrial, update.LockHolder(ld) == me && update.LockHolder(p.dir) == me)
		}
		return launch(exe, args, dir, log)
	}
	began := time.Now()
	said := make(chan time.Duration, 1)
	go func() {
		for range 600 {
			if pr, ok := update.ReadProgress(p.dir); ok && pr.State != update.ProgressSwapped {
				said <- time.Since(began)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	if err := updateFinishCmd(p.dir, []string{"111", "0.7.0", "0.7.1", "1"}); err != nil {
		t.Fatal(err)
	}
	if d := <-said; d > time.Second {
		t.Fatalf("the takeover was said after %v", d)
	}
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressDone {
		t.Fatalf("progress: %+v", pr)
	}
	if len(onTrial) != 1 || !onTrial[0] {
		t.Fatalf("on trial without both locks: %v", onTrial)
	}
}

// R-235: another change holds the install's lock while an agent before
// 0.7.0 hands over: update-finish does not say it takes over, so the old
// agent puts its program back; nothing is changed here.
func TestUpdateFinishWithoutTheInstallsLockTakesNothingOver(t *testing.T) {
	p := newUpdatePC(t)
	ld := oldAgentHandsOver(t, p)
	p.alive[777] = true
	if _, err := update.Lock(ld, 777, func(int) bool { return true }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { update.ReleaseLock(ld, 777) })
	was := updateWaitLock
	t.Cleanup(func() { updateWaitLock = was })
	updateWaitLock = 300 * time.Millisecond
	err := updateFinishCmd(p.dir, []string{"111", "0.6.7", "0.7.0", "1"})
	if err == nil {
		t.Fatal("went on without the install's lock")
	}
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressSwapped {
		t.Fatalf("said it takes over: %+v", pr)
	}
	if len(p.launches) != 0 || p.synced != 0 || p.program() != "agent 0.5.1" {
		t.Fatalf("changed: launches %q, synced %d, program %q", p.launches, p.synced, p.program())
	}
	if update.LockHolder(ld) != 777 {
		t.Fatal("the other change's lock was taken")
	}
}

// R-239: after the takeover was said the locks are not all this
// program's: the parent kept them, or another change got the install's
// while it was handed over. update-finish changes nothing (no trial, no
// putting back, no removing), says why and ends: only who holds every lock
// puts anything back.
func TestUpdateFinishWithoutTheLocksChangesNothing(t *testing.T) {
	for _, thief := range []bool{false, true} {
		p := newUpdatePC(t)
		ld := oldAgentHandsOver(t, p)
		update.ReleaseLock(p.dir, os.Getpid())
		parent := parentHandsOver(t, p, ld, true)
		if thief {
			// The parent hands over the agent folder's; the install's went
			// to another change on the way.
			p.alive[777] = true
			go func() {
				for range 400 {
					if pr, ok := update.ReadProgress(p.dir); ok && pr.State != update.ProgressSwapped {
						update.TransferLock(ld, parent, 777)
						update.TransferLock(p.dir, parent, os.Getpid())
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
		}
		was, wasBack := updateWaitLock, updateShellBack
		updateWaitLock = 300 * time.Millisecond
		backs := 0
		updateShellBack = func(string, string) error { backs++; return nil }
		err := updateFinishCmd(p.dir, []string{"111", "0.7.0", "0.7.1", "1"})
		updateWaitLock, updateShellBack = was, wasBack
		if err == nil || !strings.Contains(err.Error(), "locks") {
			t.Fatalf("thief %v: %v", thief, err)
		}
		if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressFinishing {
			t.Fatalf("thief %v: the record changed: %+v", thief, pr)
		}
		if p.program() != "agent 0.5.1" || backs != 0 || p.synced != 0 || len(p.launches) != 0 {
			t.Fatalf("thief %v: program %q, removed %d, synced %d, launches %q", thief, p.program(), backs, p.synced, p.launches)
		}
		if h := update.LockHolder(p.dir); h == os.Getpid() {
			t.Fatalf("thief %v: the agent folder's lock was kept", thief)
		}
		if thief && update.LockHolder(ld) != 777 {
			t.Fatal("the other change's lock was taken")
		}
		update.ReleaseLock(ld, 777)
	}
}

// fakeHelper makes the new program of handOver one that says it takes
// over and ends at once (pid 900): what happens to the locks is the
// parent's alone.
func fakeHelper(p *updatePC) {
	updateLaunch = func(exe string, args []string, dir, log string) (int, error) {
		p.mu.Lock()
		p.launches = append(p.launches, strings.Join(args, " "))
		p.mu.Unlock()
		if args[0] == updateFinishArg {
			update.WriteProgress(dir, update.Progress{From: args[2], To: args[3], State: update.ProgressFinishing, At: updateNow()})
		}
		return 900, nil
	}
}

// R-239: handing a lock over fails half way (here the agent folder's, a
// disk error). The parent does not end as if it had: once the new program
// has ended it takes back what it gave, holds every lock again and puts
// the old program back.
func TestHandOverFailingHalfWayPutsBackUnderTheLocks(t *testing.T) {
	p := newUpdatePC(t)
	wasSelf, wasTransfer := installedSelf, updateTransfer
	t.Cleanup(func() { installedSelf, updateTransfer = wasSelf, wasTransfer })
	installedSelf = func() (string, error) { return p.exe, nil }
	ld, _ := installLockDir()
	fakeHelper(p)
	updateTransfer = func(dir string, from, to int) error {
		if dir == p.dir {
			return errors.New("the disk is full")
		}
		return update.TransferLock(dir, from, to)
	}
	out, err := p.run("now")
	if err == nil || errors.Is(err, errHandOverUnsettled) {
		t.Fatalf("now: %v %s", err, out)
	}
	if p.program() != "agent 0.5.0" {
		t.Fatalf("the program is %q", p.program())
	}
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressNotTaken || !strings.Contains(pr.Reason, "handed over") {
		t.Fatalf("progress: %+v", pr)
	}
	if update.LockHolder(ld) != 0 || update.LockHolder(p.dir) != 0 {
		t.Fatal("a lock stays")
	}
}

// R-239: the install's lock went to another change while it was handed
// over: neither program holds every lock, so nothing more is written. The
// new program stays in place, and the record is left for the next start.
func TestHandOverWithTheInstallsLockElsewhereWritesNothing(t *testing.T) {
	p := newUpdatePC(t)
	wasSelf, wasTransfer := installedSelf, updateTransfer
	t.Cleanup(func() { installedSelf, updateTransfer = wasSelf, wasTransfer })
	installedSelf = func() (string, error) { return p.exe, nil }
	ld, _ := installLockDir()
	fakeHelper(p)
	p.alive[777] = true
	updateTransfer = func(dir string, from, to int) error {
		if dir == ld {
			update.TransferLock(dir, from, 777)
			return update.ErrBusy
		}
		return update.TransferLock(dir, from, to)
	}
	t.Cleanup(func() { update.ReleaseLock(ld, 777) })
	_, err := p.run("now")
	if !errors.Is(err, errHandOverUnsettled) {
		t.Fatalf("now: %v", err)
	}
	if p.program() != "agent 0.5.1" {
		t.Fatalf("written without the install's lock: the program is %q", p.program())
	}
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressFinishing {
		t.Fatalf("the record changed: %+v", pr)
	}
	if update.LockHolder(ld) != 777 || update.LockHolder(p.dir) != 0 {
		t.Fatalf("locks: install %d, agent folder %d", update.LockHolder(ld), update.LockHolder(p.dir))
	}
}

// R-236: the old version did not come up again either: what the new one
// wrote goes all the same, right after its file went back.
func TestUpdateFinishFailingBothWaysRemovesTheEntry(t *testing.T) {
	p := newUpdatePC(t)
	oldAgentHandsOver(t, p)
	p.comesUp = func([]byte) bool { return false }
	wasBack := updateShellBack
	t.Cleanup(func() { updateShellBack = wasBack })
	backs := 0
	updateShellBack = func(string, string) error { backs++; return nil }
	updateFinishCmd(p.dir, []string{"111", "0.6.7", "0.7.0", "1"})
	if pr, _ := update.ReadProgress(p.dir); pr.State != update.ProgressFailed {
		t.Fatalf("progress: %+v", pr)
	}
	if backs != 1 {
		t.Fatalf("removed %d times", backs)
	}
}

// R-238: one folder named twice, by case or through a junction, is locked
// once, and the install's lock named as the agent folder is one lock.
func TestLockAllNamesOneFolderOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agent")
	os.MkdirAll(dir, 0o700)
	link := filepath.Join(t.TempDir(), "link")
	junction(t, link, dir)
	unlock, err := lockAll(dir, strings.ToUpper(dir), link)
	if err != nil {
		t.Fatalf("busy with itself: %v", err)
	}
	if update.LockHolder(dir) != os.Getpid() {
		t.Fatal("not locked")
	}
	unlock()
	if update.LockHolder(dir) != 0 {
		t.Fatal("the lock stays")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	wasSelf := installedSelf
	t.Cleanup(func() { installedSelf = wasSelf })
	installedSelf = func() (string, error) { return "x", nil }
	ld, _ := installLockDir()
	if locks, err := changeLocks(strings.ToUpper(ld)); err != nil || len(locks) != 1 {
		t.Fatalf("locks %v, %v", locks, err)
	}
}
