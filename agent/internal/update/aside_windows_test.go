//go:build windows

package update

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const holdEnv = "ASKORUS_TEST_HOLD_PREV"

// TestHoldPrevHelper is the process that runs from a prev program in
// TestSwapMovesARunningPrevAside: it waits until its input closes.
func TestHoldPrevHelper(t *testing.T) {
	if os.Getenv(holdEnv) != "1" {
		t.Skip("run by TestSwapMovesARunningPrevAside")
	}
	io.Copy(io.Discard, os.Stdin)
}

// The real case, without stand-ins (#59 probe, R-201): a process runs from
// askorus-agent.prev.exe, so Windows refuses to remove it but lets it be
// renamed. The update goes on with it moved aside, and once the process
// has ended the next update removes it. Before, the second update after a
// pair or setup left open in a terminal failed until that ended.
func TestSwapMovesARunningPrevAside(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "askorus-agent.exe")
	prev := Sibling(exe, "windows", "prev")
	if err := os.WriteFile(prev, body, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, []byte("agent 0.7.1"), 0o755)

	cmd := exec.Command(prev, "-test.run=^TestHoldPrevHelper$")
	cmd.Env = append(os.Environ(), holdEnv+"=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	end := func() {
		if !ended {
			in.Close()
			cmd.Wait()
			ended = true
		}
	}
	t.Cleanup(end)
	if err := os.Remove(prev); err == nil {
		t.Fatal("Windows removed a program a process runs from; this test sees nothing")
	}

	staged := Sibling(exe, "windows", "new")
	os.WriteFile(staged, []byte("agent 0.7.2"), 0o755)
	if _, err := Swap(exe, staged, "windows"); err != nil {
		t.Fatalf("Swap with a process on prev: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "agent 0.7.2" {
		t.Fatalf("the program is %q", b)
	}
	if b, _ := os.ReadFile(prev); string(b) != "agent 0.7.1" {
		t.Fatalf("prev is %q", b)
	}
	list := Aside(exe, "windows")
	if len(list) != 1 {
		t.Fatalf("Aside = %q", list)
	}
	// Still running: a swap now leaves it.
	os.WriteFile(staged, []byte("agent 0.7.3"), 0o755)
	if _, err := Swap(exe, staged, "windows"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(list[0]); err != nil {
		t.Fatal("removed a program a process still runs from (or it vanished)")
	}

	end()
	os.WriteFile(staged, []byte("agent 0.7.4"), 0o755)
	if _, err := Swap(exe, staged, "windows"); err != nil {
		t.Fatal(err)
	}
	if left := Aside(exe, "windows"); len(left) != 0 {
		t.Fatalf("left aside after the process ended: %q", left)
	}
	if b, _ := os.ReadFile(exe); string(b) != "agent 0.7.4" {
		t.Fatalf("the program is %q", b)
	}
}
