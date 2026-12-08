//go:build windows

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// tray show lets the agent's icon process come to the front: it finds the
// agent's children of the agent's own program and no other (#86 review).
func TestTrayChildren(t *testing.T) {
	if os.Getenv("ASKORUS_TEST_SLEEP_CHILD") == "1" {
		time.Sleep(20 * time.Second)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	same := exec.Command(exe, "-test.run=^TestTrayChildren$")
	same.Env = append(os.Environ(), "ASKORUS_TEST_SLEEP_CHILD=1")
	if err := same.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { same.Process.Kill(); same.Wait() }()
	// Another program, as an AI would be: it waits for its input.
	other := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "pause")
	in, err := other.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	other.Stdout = io.Discard
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); other.Process.Kill(); other.Wait() }()
	kids := trayChildren(os.Getpid())
	if !slices.Contains(kids, uint32(same.Process.Pid)) || slices.Contains(kids, uint32(other.Process.Pid)) {
		t.Fatalf("children %v: want %d, not %d", kids, same.Process.Pid, other.Process.Pid)
	}
	if k := trayChildren(0); k != nil {
		t.Fatalf("children of no agent: %v", k)
	}
}
