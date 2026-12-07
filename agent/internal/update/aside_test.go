package update

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A prev that cannot be removed (on Windows: a process still runs from it,
// such as a terminal's pair started before the last update) is moved aside
// and the update goes on; the next update that works removes it (#59
// probe, R-201). Without this the second update after such a process was
// refused for good.
func TestSwapMovesAStuckPrevAside(t *testing.T) {
	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "askorus-agent"+ext(goos))
			prev := Sibling(exe, goos, "prev")
			stuck := map[string]bool{prev: true}
			savedRemove, savedNow := removeFile, asideNow
			removeFile = func(name string) error {
				if stuck[name] {
					return errors.New("Access is denied.")
				}
				return os.Remove(name)
			}
			asideNow = func() time.Time { return time.Date(2026, 12, 7, 12, 30, 5, 123456789, time.UTC) }
			t.Cleanup(func() { removeFile, asideNow = savedRemove, savedNow })

			os.WriteFile(exe, []byte("agent 0.7.1"), 0o755)
			os.WriteFile(prev, []byte("agent 0.7.0, still running"), 0o755)
			staged := Sibling(exe, goos, "new")
			os.WriteFile(staged, []byte("agent 0.7.2"), 0o755)
			// The process goes on running from it under its new name, so the
			// swap that put it aside cannot remove it either.
			aside := Sibling(exe, goos, "prev-20261207T123005.123456789")
			stuck[aside] = true
			got, err := Swap(exe, staged, goos)
			if err != nil || got != prev {
				t.Fatalf("Swap = %s, %v", got, err)
			}
			if b, _ := os.ReadFile(aside); string(b) != "agent 0.7.0, still running" {
				t.Fatalf("put aside: %q", b)
			}
			if b, _ := os.ReadFile(exe); string(b) != "agent 0.7.2" {
				t.Fatalf("the program is %q", b)
			}
			if b, _ := os.ReadFile(prev); string(b) != "agent 0.7.1" {
				t.Fatalf("prev is %q", b)
			}
			if list := Aside(exe, goos); len(list) != 1 || list[0] != aside {
				t.Fatalf("Aside = %q", list)
			}

			// It has ended by the next update, which removes it.
			delete(stuck, prev)
			delete(stuck, aside)
			os.WriteFile(staged, []byte("agent 0.7.3"), 0o755)
			if _, err := Swap(exe, staged, goos); err != nil {
				t.Fatal(err)
			}
			if list := Aside(exe, goos); len(list) != 0 {
				t.Fatalf("left aside: %q", list)
			}
			if b, _ := os.ReadFile(prev); string(b) != "agent 0.7.2" {
				t.Fatalf("prev is %q", b)
			}
		})
	}
}

// When prev can be neither removed nor moved aside, nothing changes.
func TestSwapStopsWhenPrevCannotGo(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "askorus-agent.exe")
	prev := Sibling(exe, "windows", "prev")
	savedRemove, savedWait := removeFile, renameWait
	removeFile = func(string) error { return errors.New("Access is denied.") }
	renameWait = 0
	t.Cleanup(func() { removeFile, renameWait = savedRemove, savedWait })
	os.WriteFile(exe, []byte("old"), 0o755)
	os.Mkdir(prev, 0o755) // a folder by that name cannot be renamed over by a file, nor removed here
	os.WriteFile(filepath.Join(prev, "x"), nil, 0o644)
	os.Mkdir(Sibling(exe, "windows", "prev-20261207T000000.000000000"), 0o755)
	os.WriteFile(filepath.Join(Sibling(exe, "windows", "prev-20261207T000000.000000000"), "y"), nil, 0o644)
	savedNow := asideNow
	asideNow = func() time.Time { return time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { asideNow = savedNow })
	staged := Sibling(exe, "windows", "new")
	os.WriteFile(staged, []byte("new"), 0o755)
	if _, err := Swap(exe, staged, "windows"); err == nil {
		t.Fatal("swapped although prev could not go")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatalf("the program is %q", b)
	}
}

// The pattern of Aside matches only what Swap puts aside.
func TestAsideNames(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "askorus-agent.exe")
	for _, n := range []string{"askorus-agent.exe", "askorus-agent.prev.exe", "askorus-agent.new.exe", "askorus-agent.failed.exe", "askorus-agent.prev-20261207T000000.000000000.exe", "other.prev-1.exe"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	if list := Aside(exe, "windows"); len(list) != 1 || filepath.Base(list[0]) != "askorus-agent.prev-20261207T000000.000000000.exe" {
		t.Fatalf("Aside = %q", list)
	}
}

// R-203: Aside and the clean-up after a good swap find the programs put
// aside in a folder whose path has [ and ] (a glob found none of them).
func TestAsideInAFolderWithBrackets(t *testing.T) {
	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "Askorus [x]")
			if err := os.MkdirAll(filepath.Join(dir, "askorus-agent.prev-dir"+ext(goos)), 0o755); err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(dir, "askorus-agent"+ext(goos))
			old := filepath.Join(dir, "askorus-agent.prev-20261207T000000.000000000"+ext(goos))
			for _, f := range []string{exe, old, filepath.Join(dir, "askorus-agent.prev-"+ext(goos))} {
				if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if list := Aside(exe, goos); len(list) != 1 || list[0] != old {
				t.Fatalf("Aside = %q, want only %q", list, old)
			}
			removeAside(exe, goos)
			if _, err := os.Stat(old); !os.IsNotExist(err) {
				t.Fatalf("the program put aside is still there: %v", err)
			}
			if list := Aside(exe, goos); len(list) != 0 {
				t.Fatalf("after the clean-up Aside = %q", list)
			}
		})
	}
}
