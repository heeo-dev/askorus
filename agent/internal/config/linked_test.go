package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// linkDir makes link a link to the folder target: a junction on Windows
// (no administrator needed), a symbolic link elsewhere.
func linkDir(t *testing.T, link, target string) {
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

// R-233: the cleanups of the photos, the made pictures and the photo runs
// ask Linked first; a link or a junction, or on Windows one on the way,
// counts.
func TestLinked(t *testing.T) {
	root := t.TempDir()
	plain := filepath.Join(root, "plain")
	elsewhere := filepath.Join(root, "elsewhere")
	for _, d := range []string{plain, filepath.Join(elsewhere, "in")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	linkDir(t, link, elsewhere)
	if Linked(plain) || Linked(filepath.Join(plain, "not", "yet")) {
		t.Error("a plain folder counts as linked")
	}
	if !Linked(link) || !Linked(link+string(filepath.Separator)) {
		t.Error("a link does not count as linked")
	}
	if got := Linked(filepath.Join(link, "in")); got != (runtime.GOOS == "windows") {
		t.Errorf("a folder beyond a link: linked = %v", got)
	}
}

// R-233: the media folders keep their own name as it is, so a link there
// is still seen (on macOS the folder above is given by its real path).
func TestMediaFolderKeepsItsLink(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	agent := filepath.Join(root, "agent")
	if err := os.MkdirAll(agent, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASKORUS_AGENT_DIR", agent)
	for name, folder := range map[string]func(string) (string, error){"uploads": UploadsFolder, "made": MadeFolder} {
		linkDir(t, filepath.Join(agent, name), elsewhere)
		got, err := folder(agent)
		if err != nil || got != filepath.Join(agent, name) {
			t.Errorf("%s folder = %q, %v", name, got, err)
		}
		if !Linked(got) {
			t.Errorf("%s folder %q does not count as linked", name, got)
		}
	}
}
