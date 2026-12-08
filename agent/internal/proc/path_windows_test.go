//go:build windows

package proc

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// A REG_SZ PATH is taken as written; only REG_EXPAND_SZ is expanded, as
// Windows does (R-247).
func TestExpandPathOnlyExpandSZ(t *testing.T) {
	t.Setenv("ASKORUS_TEST_PATHVAR", `C:\expanded`)
	v := `%ASKORUS_TEST_PATHVAR%\bin`
	if got := expandPath(v, registry.SZ); got != v {
		t.Errorf("REG_SZ expanded to %q", got)
	}
	if got, want := expandPath(v, registry.EXPAND_SZ), `C:\expanded\bin`; got != want {
		t.Errorf("REG_EXPAND_SZ %q, want %q", got, want)
	}
}

// A folder with ';' is added in quotes, read back as one absolute entry,
// and PATH as it was (its quoted entry too) is kept word for word (R-246).
func TestRefreshPathQuotesSemicolon(t *testing.T) {
	base := t.TempDir()
	old := `"` + filepath.Join(base, "old;dir") + `";` + filepath.Join(base, "x")
	t.Setenv("PATH", old)
	saved := SystemPath
	t.Cleanup(func() { SystemPath = saved })
	semi := filepath.Join(base, "new;dir")
	SystemPath = func() []string { return []string{semi, filepath.Join(base, "old;dir"), `C:\bad"quote`} }
	if !RefreshPath() {
		t.Fatal("nothing added")
	}
	got := os.Getenv("PATH")
	if want := old + `;"` + semi + `"`; got != want {
		t.Fatalf("PATH %q, want %q", got, want)
	}
	list := filepath.SplitList(got)
	if len(list) != 3 || list[2] != semi {
		t.Fatalf("read back %q", list)
	}
	for _, e := range list {
		if !filepath.IsAbs(e) {
			t.Errorf("relative piece %q", e)
		}
	}
	if RefreshPath() {
		t.Error("added again")
	}
}

// An open quote in PATH would swallow what is added: nothing is (R-246).
func TestRefreshPathOpenQuote(t *testing.T) {
	old := `"C:\open;C:\x`
	t.Setenv("PATH", old)
	saved := SystemPath
	t.Cleanup(func() { SystemPath = saved })
	SystemPath = func() []string { return []string{t.TempDir()} }
	if RefreshPath() || os.Getenv("PATH") != old {
		t.Errorf("PATH changed to %q", os.Getenv("PATH"))
	}
}
