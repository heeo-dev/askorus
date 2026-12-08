//go:build windows

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
	"github.com/heeo-dev/askorus/agent/internal/winshell"
)

// The second round of the #88 review: names of folders, the install's
// lock, the order of the steps and what is read before it is changed.

// holdOpen opens path so it cannot be deleted until the returned func.
func holdOpen(t *testing.T, path string) func() {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { windows.CloseHandle(h) }
}

// A short (8.3) name of the agent folder is that folder.
func TestAgentDirShortName(t *testing.T) {
	agent := filepath.Join(t.TempDir(), "a rather long folder name", "agent")
	writeAll(t, agent, config.FileName)
	in, _ := windows.UTF16PtrFromString(agent)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetShortPathName(in, &buf[0], uint32(len(buf)))
	short := windows.UTF16ToString(buf[:n])
	if err != nil || n == 0 || strings.EqualFold(short, agent) {
		t.Skip("no short names on this volume")
	}
	if err := agentDirDeletable(short); err != nil {
		t.Fatalf("%s: %v", short, err)
	}
	if !samePlace(realPlace(short), realPlace(agent)) || !overlap(short, filepath.Join(agent, "x")) {
		t.Fatalf("%s is %s, not %s", short, realPlace(short), realPlace(agent))
	}
}

// uninstall -all keeps agent.json, the ground to run it again, while a
// file of the agent stays; the next run deletes it.
func TestClearAgentFilesKeepsTheSettings(t *testing.T) {
	dir := t.TempDir()
	writeAll(t, dir, config.FileName, devices.FileName, "logs/agent.log")
	release := holdOpen(t, filepath.Join(dir, devices.FileName))
	_, err := clearAgentFiles(dir)
	release()
	if err == nil {
		t.Fatal("a file that stayed was not said")
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); err != nil {
		t.Fatal("the settings went before the rest")
	}
	if _, err := clearAgentFiles(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); err != nil {
		t.Fatal("the settings went with the files; they go last, by removeSettings")
	}
	if err := removeSettings(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the settings stay")
	}
}

// Settings › Apps with the settings: a file of the agent that cannot be
// deleted stops it before the program and the entry go.
func TestUninstallUIAllStopsOnAFileThatStays(t *testing.T) {
	r := newUIRig(t)
	agentRuns(t, false)
	t.Setenv(testUIChecksEnv, "1")
	writeAll(t, r.dir, "update.json")
	release := holdOpen(t, filepath.Join(r.dir, "update.json"))
	uninstallUICmd(r.dir)
	release()
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallStopped {
		t.Fatalf("said %v", s)
	}
	if _, err := os.Stat(r.target); err != nil {
		t.Fatal("the program went")
	}
	if there, own, _ := entryOwned(r.places, r.target); !there || !own {
		t.Fatal("the entry went")
	}
	if _, err := os.Stat(filepath.Join(r.dir, config.FileName)); err != nil {
		t.Fatal("the settings went")
	}
}

// R-234: Settings › Apps with the settings, and the program cannot be
// moved (another volume, a file held): agent.json stays, so the
// uninstall can be run again from the same folder; the next run removes
// it last.
func TestUninstallUIAllKeepsTheSettingsWhenTheMoveFails(t *testing.T) {
	r := newUIRig(t)
	agentRuns(t, false)
	t.Setenv(testUIChecksEnv, "1")
	r.moveFails = true
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallStopped {
		t.Fatalf("said %v", s)
	}
	if _, err := os.Stat(r.target); err != nil {
		t.Fatal("the program went")
	}
	if _, err := os.Stat(filepath.Join(r.dir, config.FileName)); err != nil {
		t.Fatal("the settings went before the program")
	}

	os.Remove(r.log)
	r.moveFails = false
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstalledAll {
		t.Fatalf("again: said %v", s)
	}
	if _, err := os.Stat(r.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the agent folder stays")
	}
}

// R-237: the uninstall from a terminal cannot remove what it made in the
// Start menu and the install folder (here the marker is held open): it
// stops and says so, and the paired phones and the settings stay, so it
// can be run again.
func TestUninstallStopsWhenTheShellStays(t *testing.T) {
	r := newUIRig(t)
	agentRuns(t, false)
	writeAll(t, r.dir, devices.FileName)
	marker := filepath.Join(filepath.Dir(r.target), shellMarker)
	if _, err := os.Stat(marker); err != nil {
		writeAll(t, filepath.Dir(r.target), shellMarker)
	}
	release := holdOpen(t, marker)
	err := uninstallCmd(r.dir, []string{"-yes", "-all"}, strings.NewReader(""), io.Discard)
	release()
	if err == nil {
		t.Fatal("went on though the marker stays")
	}
	for _, f := range []string{config.FileName, devices.FileName} {
		if _, err := os.Stat(filepath.Join(r.dir, f)); err != nil {
			t.Fatalf("%s went: %v", f, err)
		}
	}
	if err := uninstallCmd(r.dir, []string{"-yes", "-all"}, strings.NewReader(""), io.Discard); err != nil {
		t.Fatalf("again: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, config.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the settings stay after it could go on")
	}
}

// The uninstall from a terminal takes the install's lock: while another
// change holds it, nothing changes; once free it removes the shortcut and
// the entry under the lock and lets it go.
func TestUninstallTakesTheInstallLock(t *testing.T) {
	r := newUIRig(t)
	agentRuns(t, false)
	ld, err := installLockDir()
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := update.Lock(ld, os.Getppid(), func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	err = uninstallCmd(r.dir, []string{"-yes"}, strings.NewReader(""), io.Discard)
	unlock()
	if !errors.Is(err, errChangeBusy) || !r.installed() {
		t.Fatalf("under another's lock: %v, installed %v", err, r.installed())
	}
	if err := uninstallCmd(r.dir, []string{"-yes"}, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if there, _, _ := entryOwned(r.places, r.target); there {
		t.Fatal("the entry stays")
	}
	if update.LockHolder(ld) != 0 {
		t.Fatal("the lock stays")
	}
}

// R-232: while an agent before 0.7.0 updates to this version it holds
// only its agent folder's lock: the uninstall from a terminal and from
// Settings › Apps wait for it too, and leave the install's lock free.
func TestUninstallWaitsForAnOldAgentsUpdate(t *testing.T) {
	r := newUIRig(t)
	agentRuns(t, false)
	ld, _ := installLockDir()
	unlock, err := update.Lock(r.dir, os.Getppid(), func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	err = uninstallCmd(r.dir, []string{"-yes"}, strings.NewReader(""), io.Discard)
	if !errors.Is(err, errChangeBusy) || !r.installed() {
		unlock()
		t.Fatalf("terminal: %v, installed %v", err, r.installed())
	}
	uninstallUICmd(r.dir)
	unlock()
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayBusy || !r.installed() {
		t.Fatalf("Settings › Apps: said %v, installed %v", s, r.installed())
	}
	if update.LockHolder(ld) != 0 {
		t.Fatal("the install's lock stays")
	}
}

// Settings › Apps checks again under the lock, and holds it until the
// entry is gone.
func TestUninstallUIUnderTheLock(t *testing.T) {
	r := newUIRig(t)
	agentRuns(t, false)
	ld, _ := installLockDir()
	calls := 0
	installedSelf = func() (string, error) {
		calls++
		if calls > 2 { // the check under the lock
			return r.target, errNotInstalled
		}
		return r.target, nil
	}
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallRefused || !r.installed() {
		t.Fatalf("changed meanwhile: said %v, installed %v", s, r.installed())
	}
	if update.LockHolder(ld) != 0 {
		t.Fatal("the lock stays")
	}

	os.Remove(r.log)
	installedSelf = func() (string, error) { return r.target, nil }
	was := removeEntryLast
	t.Cleanup(func() { removeEntryLast = was })
	held := false
	removeEntryLast = func(p winshell.Places, exe string) error {
		held = update.LockHolder(ld) == os.Getpid()
		return was(p, exe)
	}
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstalled {
		t.Fatalf("said %v", s)
	}
	if !held {
		t.Fatal("the lock went before the entry")
	}
	if update.LockHolder(ld) != 0 {
		t.Fatal("the lock stays")
	}
}

// An agent folder inside the install folder through a junction is
// refused: deleting the install folder would take the settings along.
func TestUninstallUIRefusesAnOverlap(t *testing.T) {
	r := newUIRig(t)
	link := filepath.Join(t.TempDir(), "link")
	junction(t, link, filepath.Dir(r.target))
	agentDir := filepath.Join(link, "settings")
	if err := config.Save(agentDir, config.Default()); err != nil {
		t.Fatal(err)
	}
	uninstallUICmd(agentDir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallRefused || !r.installed() {
		t.Fatalf("said %v, installed %v", s, r.installed())
	}
	if _, err := os.Stat(filepath.Join(agentDir, config.FileName)); err != nil {
		t.Fatal("the settings went")
	}
}

// Putting the program back never replaces a file that came to the install
// path meanwhile; the program stays in the temp folder and it is said.
func TestRemoveInstallPutsBackWithoutReplacing(t *testing.T) {
	r := newUIRig(t)
	removeFolder = func(string) error {
		os.WriteFile(r.target, []byte("came meanwhile"), 0o755)
		return errors.New("a file is open")
	}
	err := removeInstall(r.target, r.dir)
	if err == nil {
		t.Fatal("no error")
	}
	if got := readFile(t, r.target); got != "came meanwhile" {
		t.Fatalf("replaced: %q", got)
	}
	moved, _ := filepath.Glob(filepath.Join(os.Getenv("TEMP"), "askorus-agent-removed-*.exe"))
	if len(moved) != 1 || readFile(t, moved[0]) != "installed" {
		t.Fatalf("the program: %v", moved)
	}
}

// The installed file is run (`version`) only when it is a plain file at the
// install place reached through no junction and a build of the agent's
// program; anything else counts as broken and is not run.
func TestProbeInstalled(t *testing.T) {
	testShell(t)
	target := installTarget()
	calls := 0
	wasSays, wasBuild := saysHidden, agentBuild
	t.Cleanup(func() { saysHidden, agentBuild = wasSays, wasBuild })
	saysHidden = func(string) (string, error) { calls++; return "askorus-agent 0.6.7", nil }
	if v, broken := probeInstalled(target); v != "" || broken {
		t.Fatalf("none: %q %v", v, broken)
	}
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("not a program"), 0o755)
	if v, broken := probeInstalled(target); v != "" || !broken || calls != 0 {
		t.Fatalf("not a build of the agent: %q %v, run %d", v, broken, calls)
	}
	agentBuild = func(string) bool { return true }
	if v, broken := probeInstalled(target); v != "0.6.7" || broken || calls != 1 {
		t.Fatalf("the agent: %q %v, run %d", v, broken, calls)
	}
	lad, elsewhere := t.TempDir(), t.TempDir()
	junction(t, filepath.Join(lad, "Programs"), elsewhere)
	t.Setenv("LOCALAPPDATA", lad)
	writeAll(t, elsewhere, filepath.Join("Askorus", "askorus-agent.exe"))
	if v, broken := probeInstalled(installTarget()); v != "" || !broken || calls != 1 {
		t.Fatalf("through a junction: %q %v, run %d", v, broken, calls)
	}
	os.Remove(target)
	os.Mkdir(target, 0o755)
	if _, broken := probeInstalled(target); !broken || calls != 1 {
		t.Fatal("a folder at the install path")
	}
}

// A development build is refused before the installed file is looked at
// or run.
func TestClickRefusesBeforeRunning(t *testing.T) {
	testShell(t)
	target := installTarget()
	writeAll(t, filepath.Dir(target), filepath.Base(target))
	calls := 0
	wasSays, wasBuild, wasOfficial := saysHidden, agentBuild, official
	t.Cleanup(func() { saysHidden, agentBuild, official = wasSays, wasBuild, wasOfficial })
	saysHidden = func(string) (string, error) { calls++; return "askorus-agent 0.6.7", nil }
	agentBuild = func(string) bool { return true }
	official = ""
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Port = 40000 + os.Getpid()%20000
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "ui.txt")
	t.Setenv(testUILogEnv, log)
	clickCmd(dir)
	if calls != 0 {
		t.Fatal("the installed file was run first")
	}
	if b, _ := os.ReadFile(log); !strings.HasPrefix(string(b), "say "+tray.SayDevBuild) {
		t.Fatalf("said %q", b)
	}
}

// A Run value that cannot be read is never replaced or removed, and one
// that is not text is another program's.
func TestAutostartReadErrors(t *testing.T) {
	testShell(t)
	exe, _ := ownExe()
	key, _ := hkcu(runKey, true)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	k.SetDWordValue(runValueName, 1)
	k.Close()
	dword := func() bool {
		k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		defer k.Close()
		v, _, err := k.GetIntegerValue(runValueName)
		return err == nil && v == 1
	}
	if err := autostartSetOwn(exe); !errors.Is(err, errAutostartOther) || !dword() {
		t.Fatalf("a value that is not text: %v", err)
	}
	if err := autostartRemoveOwn(); err != nil || !dword() {
		t.Fatalf("removed another's value: %v", err)
	}
	was := autostartRead
	t.Cleanup(func() { autostartRead = was })
	autostartRead = func() (string, bool, error) { return "", false, errors.New("access is denied") }
	if err := autostartSetOwn(exe); err == nil || !dword() {
		t.Fatal("set over a value that could not be read")
	}
	if err := autostartRemoveOwn(); err == nil || !dword() {
		t.Fatal("removed a value that could not be read")
	}
}

// An uninstall entry whose command is not text is another program's.
func TestEntryNotText(t *testing.T) {
	places := testShell(t)
	key, _ := places.Key(winshell.UninstallKey)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	k.SetDWordValue("UninstallString", 1)
	k.Close()
	exe := filepath.Join(t.TempDir(), "askorus-agent.exe")
	if there, own, err := entryOwned(places, exe); !there || own || err != nil {
		t.Fatalf("there %v, own %v, %v", there, own, err)
	}
	if err := writeShell(places, exe, false); !errors.Is(err, errShellOther) {
		t.Fatalf("written over: %v", err)
	}
}

// The installed agent's changes take the install's lock; another agent's
// take its own folder's.
func TestChangeLockDir(t *testing.T) {
	testShell(t)
	dir := t.TempDir()
	was := installedSelf
	t.Cleanup(func() { installedSelf = was })
	installedSelf = func() (string, error) { return "", errNotInstalled }
	if d, err := changeLockDir(dir); err != nil || d != dir {
		t.Fatalf("not installed: %s %v", d, err)
	}
	installedSelf = func() (string, error) { return installTarget(), nil }
	d, err := changeLockDir(dir)
	if err != nil || d != filepath.Join(os.Getenv("LOCALAPPDATA"), config.DirName, "install-lock") {
		t.Fatalf("installed: %s %v", d, err)
	}
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		t.Fatal("no lock folder")
	}
	t.Setenv("LOCALAPPDATA", "")
	if _, err := changeLockDir(dir); err == nil {
		t.Fatal("no LOCALAPPDATA")
	}
}

// R-255 (security check after #89): Settings › Apps' uninstall started as
// administrator changes nothing and says why, as serve and the click
// install refuse.
func TestUninstallUIRefusesAsAdministrator(t *testing.T) {
	r := newUIRig(t)
	was := uninstallElevated
	t.Cleanup(func() { uninstallElevated = was })
	uninstallElevated = func() bool { return true }
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallRefused || !r.installed() {
		t.Fatalf("said %v, installed %v", s, r.installed())
	}
	if _, err := os.Stat(filepath.Join(r.dir, config.FileName)); err != nil {
		t.Fatal("the settings went")
	}
}
