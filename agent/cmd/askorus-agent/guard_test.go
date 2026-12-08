package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/devices"
)

// #88 review: uninstall -all deletes the agent folder only when it is the
// agent's: never an empty or relative path, a drive's root, the home
// folder or one holding it, a link, or a folder without agent.json.
func TestAgentDirDeletable(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	root := "/"
	if runtime.GOOS == "windows" {
		root = filepath.VolumeName(home) + `\`
	}
	ok := filepath.Join(t.TempDir(), "agent")
	os.MkdirAll(ok, 0o700)
	os.WriteFile(filepath.Join(ok, config.FileName), []byte("{}"), 0o600)
	notAgent := t.TempDir()
	os.WriteFile(filepath.Join(notAgent, "photo.jpg"), []byte("x"), 0o600)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(ok, link); err != nil {
		link = "" // no symbolic links for this user (Windows without developer mode)
	}
	for _, c := range []struct {
		name, dir string
		ok        bool
	}{
		{"empty", "", false},
		{"relative", "Askorus", false},
		{"root", root, false},
		{"home", home, false},
		{"above home", filepath.Dir(home), false},
		{"no agent.json", notAgent, false},
		{"the agent's", ok, true},
		{"not there", filepath.Join(t.TempDir(), "gone"), true},
	} {
		if err := agentDirDeletable(c.dir); (err == nil) != c.ok {
			t.Errorf("%s (%s): %v", c.name, c.dir, err)
		}
	}
	if link != "" {
		if err := agentDirDeletable(link); err == nil {
			t.Error("a link to the agent's folder may be deleted")
		}
	}
}

// uninstall -all refuses such a folder before it changes anything.
func TestUninstallAllRefusesAFolderNotTheAgents(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep.txt")
	os.WriteFile(keep, []byte("x"), 0o600)
	if err := uninstallCmd(dir, []string{"-yes", "-all"}, nil, os.Stderr); err == nil {
		t.Fatal("uninstall -all took a folder without agent.json")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("a file of the folder was deleted")
	}
}

func TestInside(t *testing.T) {
	a := filepath.Join(t.TempDir(), "a")
	for _, c := range []struct {
		p, d string
		in   bool
	}{
		{a, a, true},
		{filepath.Join(a, "b"), a, true},
		{a + "b", a, false},
		{filepath.Dir(a), a, false},
		{"", a, false},
	} {
		if inside(c.p, c.d) != c.in {
			t.Errorf("%q in %q: %v", c.p, c.d, !c.in)
		}
	}
}

// dirLink makes link a link to the folder target: a junction on Windows
// (no administrator needed), a symbolic link elsewhere.
func dirLink(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Skipf("no junction: %v %s", err, out)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Skipf("no link: %v", err)
	}
	t.Cleanup(func() { os.Remove(link) })
}

func writeAll(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// #88 review (second round): uninstall -all deletes the agent's own files
// and folders only. A file or folder it did not make stays and is said; a
// folder of the list that is a link loses only the link, never what it
// reaches.
func TestClearAgentFiles(t *testing.T) {
	dir := t.TempDir()
	writeAll(t, dir, config.FileName, devices.FileName, pidFile, "update.json", "."+config.FileName+".123",
		"update.lock.77.tmp", "logs/agent.log", nodeDir+"/key", "test-tray/shown.txt", "notes.txt", "mine/photo.jpg")
	outside := t.TempDir()
	writeAll(t, outside, "keep.jpg")
	dirLink(t, filepath.Join(dir, "uploads"), outside)
	left, err := clearAgentFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(left, []string{"mine", "notes.txt"}) {
		t.Fatalf("left %v", left)
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	// agent.json is not in the list: it goes last of all, by
	// removeSettings, after the program and the entry (#88 review).
	if !slices.Equal(names, []string{config.FileName, "mine", "notes.txt"}) {
		t.Fatalf("in the folder: %v", names)
	}
	if err := removeSettings(dir); err != nil {
		t.Fatal(err)
	}
	if err := removeSettings(dir); err != nil {
		t.Fatalf("again: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the settings stay")
	}
	if _, err := os.Stat(filepath.Join(outside, "keep.jpg")); err != nil {
		t.Fatal("deleted through a link")
	}
	if _, err := clearAgentFiles(filepath.Join(t.TempDir(), "gone")); err != nil {
		t.Fatalf("a folder that is not there: %v", err)
	}
}

// uninstall -all says what it left and keeps the folder with it; the
// agent's files are gone.
func TestUninstallAllLeavesOthers(t *testing.T) {
	agentRuns(t, false)
	dir := filepath.Join(t.TempDir(), "agent")
	writeAll(t, dir, "logs/agent.log", "notes.txt")
	os.WriteFile(filepath.Join(dir, config.FileName), []byte(`{"port": 8799}`), 0o600)
	var out bytes.Buffer
	if err := uninstallCmd(dir, []string{"-yes", "-all"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "notes.txt") {
		t.Fatalf("not said: %s", out.String())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "notes.txt" {
		t.Fatalf("in the folder: %v", entries)
	}
}

// #88 review (second round): a folder named another way is where it really
// is: a junction or link above it, the \?\ form, a trailing separator and
// another case; the agent folder and the install folder that hold one
// another through a link overlap.
func TestAgentDirAliases(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	agent := filepath.Join(real, "agent")
	writeAll(t, agent, config.FileName)
	link := filepath.Join(root, "link")
	dirLink(t, link, real)
	// macOS reaches its temp folders through a link of the system's, so a
	// link above the folder is refused on Windows only.
	if err := agentDirDeletable(filepath.Join(link, "agent")); (err == nil) == (runtime.GOOS == "windows") {
		t.Fatalf("an agent folder reached through a link above it: %v", err)
	}
	if !overlap(filepath.Join(link, "agent"), filepath.Join(real, "agent", "Programs")) || !overlap(link, agent) {
		t.Fatal("no overlap through the link")
	}
	if overlap(filepath.Join(root, "a"), filepath.Join(root, "b")) {
		t.Fatal("two folders overlap")
	}
	if runtime.GOOS != "windows" {
		return
	}
	for _, p := range []string{`\\?\` + agent, agent + `\`, strings.ToUpper(agent)} {
		if err := agentDirDeletable(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		if !samePlace(realPlace(p), realPlace(agent)) {
			t.Errorf("%s is %s, not %s", p, realPlace(p), realPlace(agent))
		}
	}
	if !overlap(`\\?\`+agent+`\`, strings.ToUpper(filepath.Join(agent, "x"))) {
		t.Error("two names of one folder do not overlap")
	}
}

// #88 review (second round): a stop that could not be asked for while the
// agent runs is an error, so uninstall does not go on.
func TestShutdownNotConfirmed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, config.FileName), []byte(`{"port": 8799}`), 0o600)
	was := stopSignal
	t.Cleanup(func() { stopSignal = was })
	stopSignal = func(int) error { return errors.New("no event") }
	agentRuns(t, true)
	if err := shutdownCmd(dir, io.Discard); err == nil {
		t.Fatal("a stop that was not asked for was taken as done")
	}
	if err := uninstallCmd(dir, []string{"-yes", "-all"}, strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("uninstall went on with the agent running")
	}
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); err != nil {
		t.Fatal("the settings went")
	}
	agentRuns(t, false)
	if err := shutdownCmd(dir, io.Discard); err != nil {
		t.Fatalf("not running: %v", err)
	}
}
