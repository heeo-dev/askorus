//go:build windows

package winshell

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// testPlaces are a temp Start menu folder and a test key of their own,
// deleted at the end: the tests never touch the real ones.
func testPlaces(t *testing.T) Places {
	t.Helper()
	p := Places{Programs: filepath.Join(t.TempDir(), "Programs"), RegPrefix: fmt.Sprintf(`%sut-%d-%d`, TestPrefix, os.Getpid(), time.Now().UnixNano())}
	t.Cleanup(func() {
		deleteTree(t, p.RegPrefix)
		// The common parent goes too when no other test uses it.
		_ = registry.DeleteKey(registry.CURRENT_USER, strings.TrimSuffix(TestPrefix, `\`))
	})
	return p
}

func deleteTree(t *testing.T, path string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return
	}
	if err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			deleteTree(t, path+`\`+n)
		}
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !errors.Is(err, registry.ErrNotExist) {
		t.Errorf("deleting the test key %s: %v", path, err)
	}
}

func TestLinkRoundTrip(t *testing.T) {
	p := testPlaces(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := Link{Target: exe, Args: "start", Dir: filepath.Dir(exe), Description: "Askorus PC 에이전트", Minimized: true}
	if err := WriteLink(p.LinkPath(), want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadLink(p.LinkPath())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("read back %+v, want %+v", got, want)
	}
	// Written again over itself, a plain one.
	want.Minimized, want.Args = false, ""
	if err := WriteLink(p.LinkPath(), want); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadLink(p.LinkPath()); got != want {
		t.Fatalf("rewritten %+v, want %+v", got, want)
	}
	if _, err := ReadLink(filepath.Join(p.Programs, "none.lnk")); err == nil {
		t.Fatal("a missing shortcut was read")
	}
}

func TestEntry(t *testing.T) {
	p := testPlaces(t)
	if _, ok, err := p.ReadEntry(); ok || err != nil {
		t.Fatal("an entry before writing")
	}
	e := Entry{Name: "Askorus PC agent", Version: "0.7.0", Publisher: "Askorus", Folder: `C:\x`, Icon: `C:\x\a.exe`,
		Uninstall: `"C:\x\a.exe" uninstall-ui`, URL: "https://github.com/heeo-dev/askorus", SizeKB: 30000}
	if err := p.WriteEntry(e); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := p.ReadEntry(); !ok || err != nil || got != e {
		t.Fatalf("read %+v %v", got, ok)
	}
	// It is under the test key, not the real one.
	key, _ := p.Key(UninstallKey)
	if k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE); err != nil {
		t.Fatalf("not under the test key: %v", err)
	} else {
		k.Close()
	}
	if err := p.RemoveEntry(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := p.ReadEntry(); ok || err != nil {
		t.Fatal("the entry stays")
	}
	if err := p.RemoveEntry(); err != nil {
		t.Fatalf("removing no entry: %v", err)
	}
}

// A test prefix outside the test place is refused, so a mistake cannot
// write the real keys.
func TestKeyRefusesOtherPrefixes(t *testing.T) {
	for _, bad := range []string{`Software\Microsoft`, `Software\Askorus-testx\a`, TestPrefix + `..\..\Microsoft`} {
		if _, err := (Places{RegPrefix: bad}).Key(UninstallKey); err == nil {
			t.Errorf("%q taken", bad)
		}
		if err := (Places{RegPrefix: bad}).WriteEntry(Entry{}); err == nil {
			t.Errorf("%q: an entry was written", bad)
		}
	}
	if k, err := (Places{}).Key(UninstallKey); err != nil || k != UninstallKey {
		t.Fatalf("the real key: %q %v", k, err)
	}
}
