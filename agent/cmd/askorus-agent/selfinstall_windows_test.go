//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/early"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
	"github.com/heeo-dev/askorus/agent/internal/winshell"
)

// deleteKeyTree deletes an HKCU key with all under it.
func deleteKeyTree(path string) {
	if k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS); err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			deleteKeyTree(path + `\` + n)
		}
	}
	registry.DeleteKey(registry.CURRENT_USER, path)
}

// testShell gives the test a Start menu, a registry key and an install
// folder of its own: nothing of this PC's real install is touched.
func testShell(t *testing.T) winshell.Places {
	t.Helper()
	t.Setenv(noNodeEnv, "1")
	reg := winshell.TestPrefix + "ut-" + strconv.Itoa(os.Getpid()) + "-" + strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
	menu := filepath.Join(t.TempDir(), "Programs")
	t.Setenv(testRegEnv, reg)
	t.Setenv(testStartMenuEnv, menu)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Cleanup(func() {
		deleteKeyTree(strings.TrimSuffix(reg, `\`))
		registry.DeleteKey(registry.CURRENT_USER, strings.TrimSuffix(winshell.TestPrefix, `\`)) // only when empty
	})
	p, err := shellPlaces()
	if err != nil {
		t.Fatal(err)
	}
	if p.Programs != menu || p.RegPrefix != reg {
		t.Fatalf("places %+v", p)
	}
	return p
}

// junction makes link a junction to target (no administrator needed).
func junction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("no junction: %v %s", err, out)
	}
	t.Cleanup(func() { os.Remove(link) })
}

// A test run never reaches this user's Start menu or registry: without
// places of its own it has none, and a key outside the test one is refused.
func TestShellPlacesInTests(t *testing.T) {
	t.Setenv(noNodeEnv, "1")
	t.Setenv(testRegEnv, "")
	t.Setenv(testStartMenuEnv, t.TempDir())
	if _, err := shellPlaces(); err == nil {
		t.Fatal("a test run without a registry key of its own got places")
	}
	t.Setenv(testRegEnv, `Software\Microsoft\Windows`)
	if _, err := shellPlaces(); err == nil {
		t.Fatal("a key outside the test one was taken")
	}
	t.Setenv(testRegEnv, winshell.TestPrefix+`..\..\Microsoft`)
	if _, err := shellPlaces(); err == nil {
		t.Fatal("a key climbing out of the test one was taken")
	}
	if k, err := hkcu(runKey, true); err == nil {
		t.Fatalf("the Run key of a refused test key: %q", k)
	}
}

// #88 review: a test run without a test key never writes this user's Run
// value or PATH, and a build that does not take test places (a release)
// ignores the test key: there a run without the node writes nothing.
func TestHkcuTestRuns(t *testing.T) {
	t.Setenv(noNodeEnv, "1")
	t.Setenv(testRegEnv, "")
	if k, err := hkcu(runKey, false); err != nil || k != runKey {
		t.Fatalf("reading in a test run: %q %v", k, err)
	}
	for _, key := range []string{runKey, envKey} {
		if _, err := hkcu(key, true); err == nil {
			t.Fatalf("a test run without a test key may write %s", key)
		}
	}
	t.Setenv(testRegEnv, winshell.TestPrefix+"x")
	if k, err := hkcu(runKey, true); err != nil || !strings.HasPrefix(k, winshell.TestPrefix) {
		t.Fatalf("test key: %q %v", k, err)
	}
	was := testSeams
	t.Cleanup(func() { testSeams = was })
	testSeams = ""
	if _, err := hkcu(runKey, true); err == nil {
		t.Fatal("a release build took the test key")
	}
	if _, err := shellPlaces(); err == nil {
		t.Fatal("a release build took the test Start menu")
	}
	t.Setenv(noNodeEnv, "")
	if k, err := hkcu(runKey, true); err != nil || k != runKey {
		t.Fatalf("a real run: %q %v", k, err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func stubSays(t *testing.T, said string, err error) {
	t.Helper()
	was := saysHidden
	t.Cleanup(func() { saysHidden = was })
	saysHidden = func(string) (string, error) { return said, err }
}

func noStaged(t *testing.T, folder string) {
	t.Helper()
	if m, _ := filepath.Glob(filepath.Join(folder, "askorus-agent.install-*.exe")); len(m) > 0 {
		t.Fatalf("staged copies left: %v", m)
	}
}

// PR-5: the downloaded file installs itself as a new file (no mark of the
// internet, decision T), with PATH, start at sign-in, the shortcut and the
// entry, under the update lock; a second time it replaces nothing
// (decision C).
func TestSelfInstall(t *testing.T) {
	places := testShell(t)
	stubSays(t, "askorus-agent "+version, nil)
	ui := clickUI{lang: tray.LangEn}

	src := filepath.Join(t.TempDir(), "askorus-agent.exe")
	if err := os.WriteFile(src, []byte("the agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := installTarget()
	folder := filepath.Dir(target)
	if !strings.HasPrefix(target, os.Getenv("LOCALAPPDATA")) {
		t.Fatalf("target %s", target)
	}
	partly, err := selfInstall(src, target, true, true, ui)
	if err != nil || len(partly) > 0 {
		t.Fatalf("install: %v %v", err, partly)
	}
	if got := readFile(t, target); got != "the agent" {
		t.Fatalf("installed %q", got)
	}
	if _, err := os.Stat(target + ":Zone.Identifier"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the mark of the internet came along: %v", err)
	}
	noStaged(t, folder)
	if got := autostartGet(); got != autostartCommand(target) {
		t.Fatalf("Run value %q", got)
	}
	if !userPathHas(folder) {
		t.Fatal("not on the test PATH")
	}
	e, ok, _ := places.ReadEntry()
	if !ok || e.Uninstall != entryCommand(target) || e.Version != version || e.Folder != folder {
		t.Fatalf("entry %+v %v", e, ok)
	}
	l, err := winshell.ReadLink(places.LinkPath())
	if err != nil || !strings.EqualFold(l.Target, target) || l.Args != "start" || !l.Minimized {
		t.Fatalf("shortcut %+v %v", l, err)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(folder, shellMarker))); got != version {
		t.Fatalf("marker %q", got)
	}
	if ld, _ := installLockDir(); update.LockHolder(ld) != 0 {
		t.Fatal("the install's lock stays")
	}

	// Decision C: installed already, nothing is replaced.
	if err := os.WriteFile(src, []byte("a newer agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := selfInstall(src, target, true, true, ui); err == nil {
		t.Fatal("installed over the installed agent")
	}
	if got := readFile(t, target); got != "the agent" {
		t.Fatalf("replaced: %q", got)
	}
	noStaged(t, folder)

	// Another update holds the lock: busy, nothing done.
	t.Setenv("LOCALAPPDATA", t.TempDir())
	other := installTarget()
	ld, _ := installLockDir()
	unlock, err := update.Lock(ld, os.Getppid(), func(int) bool { return true }) // a process that runs
	if err != nil {
		t.Fatal(err)
	}
	if _, err := selfInstall(src, other, true, true, ui); !errors.Is(err, update.ErrBusy) {
		t.Fatalf("under another's lock: %v", err)
	}
	unlock()

	// A copy that does not say the version leaves nothing behind.
	stubSays(t, "", errors.New("broken"))
	if _, err := selfInstall(src, other, false, false, ui); err == nil {
		t.Fatal("a copy that did not run was installed")
	}
	if _, err := os.Stat(filepath.Dir(other)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the failed install left its folder: %v", err)
	}
}

// #88 review: a failed install removes only its own copy, never the
// updater's askorus-agent.new.exe, and the move never replaces a file.
func TestSelfInstallOwnCopy(t *testing.T) {
	testShell(t)
	stubSays(t, "", errors.New("broken"))
	src := filepath.Join(t.TempDir(), "a.exe")
	os.WriteFile(src, []byte("the agent"), 0o755)
	target := installTarget()
	folder := filepath.Dir(target)
	os.MkdirAll(folder, 0o755)
	updaters := update.Sibling(target, "windows", "new")
	os.WriteFile(updaters, []byte("checked by the updater"), 0o755)
	if _, err := selfInstall(src, target, false, false, clickUI{lang: tray.LangEn}); err == nil {
		t.Fatal("installed")
	}
	if got := readFile(t, updaters); got != "checked by the updater" {
		t.Fatalf("the updater's file: %q", got)
	}
	noStaged(t, folder)

	a, b := filepath.Join(folder, "a"), filepath.Join(folder, "b")
	os.WriteFile(a, []byte("a"), 0o644)
	os.WriteFile(b, []byte("b"), 0o644)
	if err := moveNoReplace(a, b); err == nil {
		t.Fatal("moved over a file")
	}
	if readFile(t, b) != "b" || readFile(t, a) != "a" {
		t.Fatal("a file changed")
	}
}

// #88 review: two installs at once: one installs, the other replaces
// nothing, and no copy is left.
func TestSelfInstallAtOnce(t *testing.T) {
	testShell(t)
	stubSays(t, "askorus-agent "+version, nil)
	target := installTarget()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		src := filepath.Join(t.TempDir(), "a.exe")
		os.WriteFile(src, []byte("agent "+strconv.Itoa(i)), 0o755)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = selfInstall(src, target, false, false, clickUI{lang: tray.LangEn})
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("both or neither installed: %v", errs)
	}
	won := 0
	if errs[0] != nil {
		won = 1
	}
	if got := readFile(t, target); got != "agent "+strconv.Itoa(won) {
		t.Fatalf("installed %q, the winner was %d", got, won)
	}
	noStaged(t, filepath.Dir(target))
}

// #88 review: the Run value and the shortcut and entry of another program
// are left as they are.
func TestSelfInstallLeavesOthers(t *testing.T) {
	places := testShell(t)
	stubSays(t, "askorus-agent "+version, nil)
	other := `"C:\Other\askorus-agent.exe" start`
	key, _ := hkcu(runKey, true)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	k.SetStringValue(runValueName, other)
	k.Close()
	if err := places.WriteEntry(winshell.Entry{Name: "x", Uninstall: `"C:\Other\askorus-agent.exe" uninstall-ui`}); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "a.exe")
	os.WriteFile(src, []byte("the agent"), 0o755)
	target := installTarget()
	partly, err := selfInstall(src, target, true, false, clickUI{lang: tray.LangKo})
	if err != nil || len(partly) != 2 {
		t.Fatalf("install: %v %q", err, partly)
	}
	if !strings.HasPrefix(partly[0], tray.InstallStep(tray.LangKo, tray.StepAutostart)+": ") || strings.Contains(partly[0], "start at sign-in") {
		t.Fatalf("not said in Korean only: %q", partly[0])
	}
	if autostartGet() != other {
		t.Fatalf("Run value %q", autostartGet())
	}
	if e, _, _ := places.ReadEntry(); e.Name != "x" {
		t.Fatalf("entry %+v", e)
	}
	// Uninstall leaves them too.
	if err := removeEntryOwned(places, target); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := places.ReadEntry(); !ok {
		t.Fatal("another program's entry was removed")
	}
	if err := autostartRemoveOwn(); err != nil || autostartGet() != other {
		t.Fatalf("another program's Run value: %v %q", err, autostartGet())
	}
	exe, _ := ownExe()
	autostartSet(exe)
	if err := autostartRemoveOwn(); err != nil || autostartGet() != "" {
		t.Fatalf("its own Run value stays: %v %q", err, autostartGet())
	}
}

func TestRunValueFor(t *testing.T) {
	exe := `C:\Users\x\AppData\Local\Programs\Askorus\askorus-agent.exe`
	for v, want := range map[string]bool{
		`"` + exe + `" start`:                    true,
		`"` + strings.ToUpper(exe) + `" start`:   true,
		`"` + exe + `" serve`:                    false,
		`"` + exe + `"`:                          false,
		exe + ` start`:                           false,
		`"C:\Other\askorus-agent.exe" start`:     false,
		`"` + exe + `" start & calc`:             false,
		``:                                       false,
		`"` + exe + `" start --unsafe-something`: false,
		` "` + exe + `"  start `:                 true,
		`"` + exe:                                false,
		`"` + filepath.Dir(exe) + `" start`:      false,
	} {
		if got := runValueFor(v, exe); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

// #88 review: only the agent at the install path, reached through no
// junction, counts as installed.
func TestInstalledAt(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real", "Programs", "Askorus")
	os.MkdirAll(real, 0o755)
	exe := filepath.Join(real, "askorus-agent.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	if err := installedAt(exe, exe); err != nil {
		t.Fatalf("the installed agent: %v", err)
	}
	if err := installedAt(exe, ""); err == nil {
		t.Fatal("no install path")
	}
	if err := installedAt(filepath.Join(root, "Downloads", "askorus-agent.exe"), exe); err == nil {
		t.Fatal("a downloaded file")
	}
	// A junction on the way: the folder or one above it.
	link := filepath.Join(root, "link")
	junction(t, link, filepath.Join(root, "real"))
	via := filepath.Join(link, "Programs", "Askorus", "askorus-agent.exe")
	if err := installedAt(via, via); err == nil {
		t.Fatal("reached through a junction above")
	}
	folderLink := filepath.Join(root, "Askorus-link")
	junction(t, folderLink, real)
	via = filepath.Join(folderLink, "askorus-agent.exe")
	if err := installedAt(via, via); err == nil {
		t.Fatal("the install folder is a junction")
	}
}

// #88 review: an install folder reached through a junction is not
// installed into.
func TestSelfInstallRefusesAJunction(t *testing.T) {
	testShell(t)
	stubSays(t, "askorus-agent "+version, nil)
	lad := t.TempDir()
	elsewhere := t.TempDir()
	junction(t, filepath.Join(lad, "Programs"), elsewhere)
	t.Setenv("LOCALAPPDATA", lad)
	src := filepath.Join(t.TempDir(), "a.exe")
	os.WriteFile(src, []byte("x"), 0o755)
	if _, err := selfInstall(src, installTarget(), false, false, clickUI{lang: tray.LangEn}); err == nil {
		t.Fatal("installed through a junction")
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatalf("written elsewhere: %v", entries)
	}
}

// uiRig is an installed agent in test places for uninstall-ui.
type uiRig struct {
	places        winshell.Places
	target, dir   string
	log           string
	moveFails     bool
	removeFails   bool
	removeAttempt int
}

func newUIRig(t *testing.T) *uiRig {
	t.Helper()
	r := &uiRig{places: testShell(t)}
	r.target = installTarget()
	os.MkdirAll(filepath.Dir(r.target), 0o755)
	os.WriteFile(r.target, []byte("installed"), 0o755)
	if err := writeShell(r.places, r.target, true); err != nil {
		t.Fatal(err)
	}
	autostartSet(r.target)
	r.dir = filepath.Join(t.TempDir(), "agent")
	cfg := config.Default()
	cfg.Port = 40000 + os.Getpid()%20000
	if err := config.Save(r.dir, cfg); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	r.log = filepath.Join(t.TempDir(), "ui.txt")
	t.Setenv(testUILogEnv, r.log)
	t.Setenv(testUIAnswerEnv, "ok")
	t.Setenv(testUIChecksEnv, "0")
	was := []any{installedSelf, uninstallAutostart, uninstallJudgeCleanup, moveAside, removeFolder}
	t.Cleanup(func() {
		installedSelf = was[0].(func() (string, error))
		uninstallAutostart = was[1].(func() error)
		uninstallJudgeCleanup = was[2].(func(context.Context, config.Config, string) error)
		moveAside = was[3].(func(string, string) error)
		removeFolder = was[4].(func(string) error)
	})
	installedSelf = func() (string, error) { return r.target, nil }
	// What autostartRemoveOwn does when this program is the installed one.
	uninstallAutostart = func() error {
		if runValueFor(autostartGet(), r.target) {
			return autostartRemove()
		}
		return nil
	}
	uninstallJudgeCleanup = func(context.Context, config.Config, string) error { return nil }
	realMove, realRemove := moveAside, removeFolder
	moveAside = func(a, b string) error {
		if r.moveFails {
			return errors.New("another volume")
		}
		return realMove(a, b)
	}
	removeFolder = func(p string) error {
		r.removeAttempt++
		if r.removeFails {
			return errors.New("a file is open")
		}
		return realRemove(p)
	}
	return r
}

func (r *uiRig) said(t *testing.T) []string {
	t.Helper()
	b, _ := os.ReadFile(r.log)
	var kinds []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if k, ok := strings.CutPrefix(l, "say "); ok {
			kinds = append(kinds, strings.Fields(k)[0])
		}
	}
	return kinds
}

// installed says the program, its entry and its Run value are all there.
func (r *uiRig) installed() bool {
	_, err := os.Stat(r.target)
	there, own, _ := entryOwned(r.places, r.target)
	return err == nil && there && own && runValueFor(autostartGet(), r.target)
}

// #88 review: uninstall-ui changes nothing it cannot finish: busy, a move
// to the temp folder on another volume, a folder that cannot be deleted;
// the entry stays so it can be run again.
func TestUninstallUIStops(t *testing.T) {
	r := newUIRig(t)
	ld, _ := installLockDir()
	unlock, err := update.Lock(ld, os.Getppid(), func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	uninstallUICmd(r.dir)
	unlock()
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayBusy || !r.installed() {
		t.Fatalf("busy: said %v, installed %v", s, r.installed())
	}

	os.Remove(r.log)
	r.moveFails = true
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallStopped {
		t.Fatalf("move fails: said %v", s)
	}
	if _, err := os.Stat(r.target); err != nil {
		t.Fatal("the program went though it could not be moved")
	}
	if there, own, _ := entryOwned(r.places, r.target); !there || !own {
		t.Fatal("the entry went though the program stays")
	}
	if r.removeAttempt != 0 {
		t.Fatal("the folder was deleted though the program could not be moved")
	}

	os.Remove(r.log)
	r.moveFails, r.removeFails = false, true
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallStopped {
		t.Fatalf("folder stays: said %v", s)
	}
	if got := readFile(t, r.target); got != "installed" {
		t.Fatalf("the program was not put back: %q", got)
	}
	if there, _, _ := entryOwned(r.places, r.target); !there {
		t.Fatal("the entry went though the program stays")
	}
	if update.LockHolder(ld) != 0 {
		t.Fatal("the lock stays")
	}
}

// uninstall-ui changes nothing for a file that is not the installed agent,
// nor with an agent folder it may not delete.
func TestUninstallUIRefuses(t *testing.T) {
	r := newUIRig(t)
	installedSelf = func() (string, error) { return r.target, errNotInstalled }
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallRefused || !r.installed() {
		t.Fatalf("not installed: said %v", s)
	}
	installedSelf = func() (string, error) { return r.target, nil }

	os.Remove(r.log)
	os.Remove(filepath.Join(r.dir, config.FileName)) // a folder not shown to be the agent's
	t.Setenv(testUIChecksEnv, "1")
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstallRefused || !r.installed() {
		t.Fatalf("folder not the agent's: said %v, installed %v", s, r.installed())
	}
	if _, err := os.Stat(r.dir); err != nil {
		t.Fatal("the folder was deleted")
	}
}

// The uninstall keeps the settings unless asked, and removes the entry
// last.
func TestUninstallUI(t *testing.T) {
	r := newUIRig(t)
	uninstallUICmd(r.dir)
	if s := r.said(t); len(s) != 1 || s[0] != tray.SayUninstalled {
		t.Fatalf("said %v", s)
	}
	if _, err := os.Stat(filepath.Dir(r.target)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the install folder stays")
	}
	if there, _, _ := entryOwned(r.places, r.target); there {
		t.Fatal("the entry stays")
	}
	if there, _, _ := linkOwned(r.places, r.target); there {
		t.Fatal("the shortcut stays")
	}
	if autostartGet() != "" {
		t.Fatal("the Run value stays")
	}
	if _, err := os.Stat(filepath.Join(r.dir, config.FileName)); err != nil {
		t.Fatal("the settings went")
	}
	moved, _ := filepath.Glob(filepath.Join(os.Getenv("TEMP"), "askorus-agent-removed-*.exe"))
	if len(moved) != 1 {
		t.Fatalf("moved %v", moved)
	}

	r2 := newUIRig(t)
	t.Setenv(testUIChecksEnv, "1")
	uninstallUICmd(r2.dir)
	if s := r2.said(t); len(s) != 1 || s[0] != tray.SayUninstalledAll {
		t.Fatalf("all: said %v", s)
	}
	if _, err := os.Stat(r2.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the agent folder stays")
	}
}

// Opened from the Start menu with no agent running, start tells the agent
// it starts to say it runs; from a terminal it does not.
func TestStartFromClick(t *testing.T) {
	was := early.Launch
	t.Cleanup(func() { early.Launch = was })
	t.Setenv(announceEnv, "")
	port := 40000 + os.Getpid()%20000
	early.Launch = ""
	if startFromClick(t.TempDir(), port) || os.Getenv(announceEnv) != "" {
		t.Fatal("a start from a terminal was taken as one from the Start menu")
	}
	early.Launch = early.LaunchShortcut
	if startFromClick(t.TempDir(), port) || os.Getenv(announceEnv) != "1" {
		t.Fatalf("from the Start menu: announce %q", os.Getenv(announceEnv))
	}
}

// A message says an error of the agent in the person's language only.
func TestErrText(t *testing.T) {
	err := fail("in English", "한국어로")
	if errText(tray.LangKo, err) != "한국어로" || errText(tray.LangEn, err) != "in English" {
		t.Fatal("not one language")
	}
	if errText(tray.LangKo, errors.New("plain")) != "plain" {
		t.Fatal("a plain error")
	}
}

// #88 review: a junction named as the agent folder is not deleted, even
// when the folder it reaches is the agent's.
func TestAgentDirDeletableJunction(t *testing.T) {
	real := filepath.Join(t.TempDir(), "agent")
	os.MkdirAll(real, 0o700)
	os.WriteFile(filepath.Join(real, config.FileName), []byte("{}"), 0o600)
	link := filepath.Join(t.TempDir(), "agent-link")
	junction(t, link, real)
	if err := agentDirDeletable(link); err == nil {
		t.Fatal("a junction may be deleted")
	}
}

// #88 review: shell-sync writes the entry and the shortcut only for the
// verified install, only in an official build, and under the update lock,
// so it never runs at the same time as an uninstall or an update.
func TestShellSync(t *testing.T) {
	places := testShell(t)
	target := installTarget()
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("installed"), 0o755)
	dir := filepath.Join(t.TempDir(), "agent")
	os.MkdirAll(dir, 0o700)
	t.Setenv("ASKORUS_AGENT_DIR", dir)
	wasOfficial, wasSelf := official, installedSelf
	t.Cleanup(func() { official, installedSelf = wasOfficial, wasSelf })
	official = "1"
	installedSelf = func() (string, error) { return target, nil }
	written := func() bool {
		there, own, _ := entryOwned(places, target)
		return there && own
	}

	official = ""
	if err := shellSyncCmd(dir); err != nil || written() {
		t.Fatalf("a plain build wrote the entry: %v", err)
	}
	official = "1"
	installedSelf = func() (string, error) { return "", errNotInstalled }
	if err := shellSyncCmd(dir); err != nil || written() {
		t.Fatalf("a file that is not the installed one wrote the entry: %v", err)
	}
	installedSelf = func() (string, error) { return target, nil }
	ld, _ := installLockDir()
	unlock, err := update.Lock(ld, os.Getppid(), func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	err = shellSyncCmd(dir)
	unlock()
	if err != nil || written() {
		t.Fatalf("written while an uninstall or update held the lock: %v", err)
	}
	// R-232: an agent before 0.7.0 updates to this one under its agent
	// folder's lock alone; until update-finish has taken it, nothing is
	// written.
	unlock, err = update.Lock(dir, os.Getppid(), func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	err = shellSyncCmd(dir)
	unlock()
	if err != nil || written() {
		t.Fatalf("written while an older agent's update held the agent folder's lock: %v", err)
	}
	if update.LockHolder(ld) != 0 {
		t.Fatal("the install's lock stays after the agent folder's was busy")
	}
	if err := shellSyncCmd(dir); err != nil || !written() {
		t.Fatalf("not written when free: %v", err)
	}
	if update.LockHolder(ld) != 0 || update.LockHolder(dir) != 0 {
		t.Fatal("a lock stays")
	}
}

// R-259 (security check after #89): the program an uninstall moved to the
// temp folder is deleted at the next serve or install; nothing else there
// is, and a folder with the name stays.
func TestCleanRemoved(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	left := filepath.Join(tmp, removedPrefix+"123.exe")
	other := filepath.Join(tmp, "askorus-agent.exe")
	dirLike := filepath.Join(tmp, removedPrefix+"9.exe")
	os.WriteFile(left, []byte("MZ"), 0o755)
	os.WriteFile(other, []byte("MZ"), 0o755)
	os.Mkdir(dirLike, 0o755)
	cleanRemoved()
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the removed program stayed: %v", err)
	}
	for _, p := range []string{other, dirLike} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s went", p)
		}
	}
	// removeInstall names what it leaves so that cleanRemoved finds it.
	r := newUIRig(t)
	if err := removeInstall(r.target, r.dir); err != nil {
		t.Fatal(err)
	}
	if found, _ := filepath.Glob(filepath.Join(os.TempDir(), removedPrefix+"*.exe")); len(found) != 1 {
		t.Fatalf("left %v", found)
	}
	cleanRemoved()
	if found, _ := filepath.Glob(filepath.Join(os.TempDir(), removedPrefix+"*.exe")); len(found) != 0 {
		t.Fatalf("still %v", found)
	}
}
