//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/heeo-dev/askorus/agent/internal/early"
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
	if k, err := hkcu(runKey); err == nil {
		t.Fatalf("the Run key of a refused test key: %q", k)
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

// PR-5: the downloaded file installs itself as a new file (no mark of the
// internet, decision T), with PATH, start at sign-in, the shortcut and the
// entry, under the update lock; a second time it replaces nothing
// (decision C).
func TestSelfInstall(t *testing.T) {
	places := testShell(t)
	says := saysHidden
	t.Cleanup(func() { saysHidden = says })
	saysHidden = func(string) (string, error) { return "askorus-agent " + version, nil }

	src := filepath.Join(t.TempDir(), "askorus-agent.exe")
	if err := os.WriteFile(src, []byte("the agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	target := installTarget()
	folder := filepath.Dir(target)
	if !strings.HasPrefix(target, os.Getenv("LOCALAPPDATA")) {
		t.Fatalf("target %s", target)
	}
	partly, err := selfInstall(dir, src, target, true, true)
	if err != nil || len(partly) > 0 {
		t.Fatalf("install: %v %v", err, partly)
	}
	if got := readFile(t, target); got != "the agent" {
		t.Fatalf("installed %q", got)
	}
	if _, err := os.Stat(target + ":Zone.Identifier"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the mark of the internet came along: %v", err)
	}
	if _, err := os.Stat(update.Sibling(target, "windows", "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the staged copy stays")
	}
	if got := autostartGet(); got != autostartCommand(target) {
		t.Fatalf("Run value %q", got)
	}
	if !userPathHas(folder) {
		t.Fatal("not on the test PATH")
	}
	e, ok := places.ReadEntry()
	if !ok || e.Uninstall != `"`+target+`" uninstall-ui` || e.Version != version || e.Folder != folder {
		t.Fatalf("entry %+v %v", e, ok)
	}
	l, err := winshell.ReadLink(places.LinkPath())
	if err != nil || !strings.EqualFold(l.Target, target) || l.Args != "start" || !l.Minimized {
		t.Fatalf("shortcut %+v %v", l, err)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(folder, shellMarker))); got != version {
		t.Fatalf("marker %q", got)
	}
	if update.LockHolder(dir) != 0 {
		t.Fatal("the update lock stays")
	}

	// Decision C: installed already, nothing is replaced.
	if err := os.WriteFile(src, []byte("a newer agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := selfInstall(dir, src, target, true, true); err == nil {
		t.Fatal("installed over the installed agent")
	}
	if got := readFile(t, target); got != "the agent" {
		t.Fatalf("replaced: %q", got)
	}

	// Another update holds the lock: busy, nothing done.
	t.Setenv("LOCALAPPDATA", t.TempDir())
	other := installTarget()
	unlock, err := update.Lock(dir, os.Getppid(), func(int) bool { return true }) // a process that runs
	if err != nil {
		t.Fatal(err)
	}
	if _, err := selfInstall(dir, src, other, true, true); !errors.Is(err, update.ErrBusy) {
		t.Fatalf("under another's lock: %v", err)
	}
	unlock()

	// A copy that does not say the version leaves nothing behind.
	saysHidden = func(string) (string, error) { return "", errors.New("broken") }
	if _, err := selfInstall(dir, src, other, false, false); err == nil {
		t.Fatal("a copy that did not run was installed")
	}
	if _, err := os.Stat(filepath.Dir(other)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the failed install left its folder: %v", err)
	}

	// Uninstall's part of the shell: both go.
	if err := removeShell(places); err != nil {
		t.Fatal(err)
	}
	if _, ok := places.ReadEntry(); ok {
		t.Fatal("the entry stays")
	}
	if _, err := os.Stat(places.LinkPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the shortcut stays")
	}
	if err := removeShell(places); err != nil {
		t.Fatalf("removing again: %v", err)
	}
}

// Decision M: the running program goes to the temp folder and the install
// folder is deleted; a folder holding the agent's own folder stays.
func TestRemoveInstall(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	folder := filepath.Join(t.TempDir(), "Askorus")
	exe := filepath.Join(folder, "askorus-agent.exe")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(exe, []byte("x"), 0o755)
	os.WriteFile(filepath.Join(folder, shellMarker), []byte("1\n"), 0o644)
	if left := removeInstall(exe, t.TempDir()); left != nil {
		t.Fatalf("left %v", left)
	}
	if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the install folder stays")
	}
	moved, _ := filepath.Glob(filepath.Join(tmp, "askorus-agent-removed-*.exe"))
	if len(moved) != 1 {
		t.Fatalf("moved %v", moved)
	}

	os.MkdirAll(filepath.Join(folder, "data"), 0o755)
	os.WriteFile(exe, []byte("x"), 0o755)
	if left := removeInstall(exe, filepath.Join(folder, "data")); len(left) != 1 {
		t.Fatalf("a folder with the agent's own in it: left %v", left)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatal("the program was moved though its folder stays")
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
