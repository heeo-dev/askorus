package update

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The PC loses power while the program is swapped (#72): the program that
// swaps is ended between two steps, with real files and a real running
// agent, and whatever it left must still start an agent: at every moment
// a program is at the install path, the old one or the new one.

const (
	powerCutEnv = "ASKORUS_TEST_POWER_CUT" // mode|exe|step: the child that swaps
	sleeperEnv  = "ASKORUS_TEST_SLEEPER"   // the child that plays the running agent
)

// TestPowerCutChild is not a test of its own: TestPowerCutWhileSwapping
// runs the test program with it to swap, or put back, and stop at a step.
func TestPowerCutChild(t *testing.T) {
	spec := os.Getenv(powerCutEnv)
	if spec == "" {
		t.Skip("run by TestPowerCutWhileSwapping")
	}
	parts := strings.SplitN(spec, "|", 3)
	mode, exe, stop := parts[0], parts[1], parts[2]
	reached := exe + ".reached"
	swapStep = func(step string) {
		if step == stop {
			os.WriteFile(reached, []byte(step), 0o600)
			time.Sleep(time.Hour) // ended here by the test
		}
	}
	var err error
	if mode == "swap" {
		_, err = Swap(exe, Sibling(exe, runtime.GOOS, "new"), runtime.GOOS)
	} else {
		err = Restore(exe, Sibling(exe, runtime.GOOS, "prev"), runtime.GOOS)
	}
	os.WriteFile(exe+".finished", []byte(errString(err)), 0o600)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// TestPowerCutSleeper plays the agent that runs while its program is swapped.
func TestPowerCutSleeper(t *testing.T) {
	if os.Getenv(sleeperEnv) == "" {
		t.Skip("run by TestPowerCutWhileSwapping")
	}
	time.Sleep(time.Minute)
}

func TestPowerCutWhileSwapping(t *testing.T) {
	if testing.Short() {
		t.Skip("starts programs")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prog, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	// The old and the new agent: this test program, told apart by a byte
	// at the end (a program still runs with it).
	oldProg, newProg := append(bytes.Clone(prog), 'O'), append(bytes.Clone(prog), 'N')
	for _, c := range []struct {
		mode, step string
	}{
		{"swap", "swap: prev linked"},
		{"restore", "restore: failed linked"},
	} {
		t.Run(c.mode+" "+c.step, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "askorus-agent"+ext(runtime.GOOS))
			if c.mode == "swap" {
				// The old agent at exe runs; the new one waits as .new.
				os.WriteFile(exe, oldProg, 0o755)
				os.WriteFile(Sibling(exe, runtime.GOOS, "new"), newProg, 0o755)
				running := exec.Command(exe, "-test.run=^TestPowerCutSleeper$")
				running.Env = append(os.Environ(), sleeperEnv+"=1")
				if err := running.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { running.Process.Kill(); running.Wait() })
			} else {
				// The new agent at exe did not come up; the old one is .prev.
				os.WriteFile(exe, newProg, 0o755)
				os.WriteFile(Sibling(exe, runtime.GOOS, "prev"), oldProg, 0o755)
			}
			child := exec.Command(self, "-test.run=^TestPowerCutChild$")
			child.Env = append(os.Environ(), powerCutEnv+"="+c.mode+"|"+exe+"|"+c.step)
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			if !waitFile(t, exe+".reached", exe+".finished") {
				child.Process.Kill()
				t.Fatalf("the child never reached %q", c.step)
			}
			if b, err := os.ReadFile(exe + ".finished"); err == nil {
				t.Fatalf("the child ended without reaching %q: %s", c.step, b)
			}
			// The power goes.
			child.Process.Kill()
			child.Wait()

			// The PC starts again: there is an agent to start, the old or the new.
			b, err := os.ReadFile(exe)
			if err != nil {
				t.Fatalf("after a power cut at %q no program is at the install path: %v", c.step, err)
			}
			if !bytes.Equal(b, oldProg) && !bytes.Equal(b, newProg) {
				t.Fatalf("after a power cut at %q the program at the install path is neither agent", c.step)
			}
			if out, err := exec.Command(exe, "-test.run=^$").CombinedOutput(); err != nil {
				t.Fatalf("the program left at the install path does not start: %v %s", err, out)
			}
		})
	}
}

// waitFile waits up to 30 seconds for any of paths to appear.
func waitFile(t *testing.T, paths ...string) bool {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				return true
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// After a power cut the pid in the lock left behind may be another
// program's: a lock older than LockStale is taken over all the same (#72).
// A fresh one with a running pid is not.
func TestLockLeftByAPowerCut(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, lockFile)
	running := func(int) bool { return true } // the pid is some other program's now
	os.WriteFile(path, []byte("4242\n"), 0o600)
	if _, err := Lock(dir, 100, running); !errors.Is(err, ErrBusy) {
		t.Fatalf("a fresh lock with a running pid: %v", err)
	}
	old := time.Now().Add(-LockStale - time.Minute)
	os.Chtimes(path, old, old)
	unlock, err := Lock(dir, 100, running)
	if err != nil {
		t.Fatalf("a lock left before the power cut: %v", err)
	}
	if LockHolder(dir) != 100 {
		t.Fatalf("the lock is %d's", LockHolder(dir))
	}
	unlock()
	if LockHolder(dir) != 0 {
		t.Fatal("the lock was not let go")
	}
}
