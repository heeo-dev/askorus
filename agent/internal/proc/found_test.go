package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// R-243: a program installed after the start is found on Again; one found
// is kept; one that went away is looked for again.
func TestFoundAgain(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ai.exe")
	finds := 0
	f := NewFound(func() (string, error) {
		finds++
		if _, err := os.Stat(p); err != nil {
			return "", ErrNotFound
		}
		return p, nil
	})
	if f.Exe() != "" || f.Err() == nil {
		t.Fatal("found before it was there")
	}
	if f.Again() {
		t.Error("changed with nothing new")
	}
	os.WriteFile(p, []byte("x"), 0o755)
	if !f.Again() || f.Exe() != p || f.Err() != nil {
		t.Fatalf("not found after the install: %q %v", f.Exe(), f.Err())
	}
	n := finds
	if f.Again() || finds != n {
		t.Error("a program that is there was looked for again")
	}
	os.Remove(p)
	if !f.Again() || f.Err() == nil {
		t.Error("a program that went away is still found")
	}
}

// RefreshPath takes the absolute entries it does not have, at the end;
// never the current folder or a relative one.
func TestRefreshPath(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	t.Setenv("PATH", a)
	saved := SystemPath
	t.Cleanup(func() { SystemPath = saved })
	same := a + string(filepath.Separator)
	if runtime.GOOS == "windows" {
		same = strings.ToUpper(a)
	}
	SystemPath = func() []string { return []string{"", ".", "rel" + string(filepath.Separator) + "bin", same, b, b} }
	if !RefreshPath() {
		t.Fatal("nothing added")
	}
	if got, want := os.Getenv("PATH"), a+string(os.PathListSeparator)+b; got != want {
		t.Errorf("PATH %q, want %q", got, want)
	}
	if RefreshPath() {
		t.Error("added again")
	}
}

// PATH as it was is kept word for word, a trailing separator too; a folder
// with the list separator is never split into pieces (R-246).
func TestRefreshPathKeepsRaw(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	sep := string(os.PathListSeparator)
	old := a + sep
	t.Setenv("PATH", old)
	saved := SystemPath
	t.Cleanup(func() { SystemPath = saved })
	odd := filepath.Join(b, "odd"+sep+"dir")
	SystemPath = func() []string { return []string{b, odd} }
	if !RefreshPath() {
		t.Fatal("nothing added")
	}
	got := os.Getenv("PATH")
	if !strings.HasPrefix(got, old) {
		t.Fatalf("PATH %q lost %q", got, old)
	}
	for _, e := range filepath.SplitList(got) {
		if e != "" && !filepath.IsAbs(e) {
			t.Errorf("relative piece %q in %q", e, got)
		}
	}
	if runtime.GOOS != "windows" && strings.Contains(got, "odd") {
		t.Errorf("folder with %q added: %q", sep, got)
	}
}
