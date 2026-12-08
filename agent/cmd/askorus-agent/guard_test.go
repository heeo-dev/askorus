package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/config"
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
