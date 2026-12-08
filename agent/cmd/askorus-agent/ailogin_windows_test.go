//go:build windows

package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// R-241: the sign-in's command line is the argument array, quoted so the
// program reads each argument back as it was; no shell is in between, so
// & | ^ % and quotes are only letters.
func TestConsoleLine(t *testing.T) {
	exe := `C:\Program Files\AI\claude.exe`
	for _, args := range [][]string{
		{"auth", "login"},
		{"login"},
		{"a b", `"quoted"`, `x&y|z^w`, "%PATH%", `back\slash\`, "", "<in>out"},
	} {
		line := consoleLine(exe, args)
		back, err := windows.DecomposeCommandLine(line)
		if err != nil || !slices.Equal(back, append([]string{exe}, args...)) {
			t.Errorf("%q -> %q -> %q %v", args, line, back, err)
		}
	}
}

const aiLoginChildEnv = "ASKORUS_TEST_AILOGIN_CHILD"

// TestAILoginConsoleChild is the program the next test starts: it writes
// down its arguments and whether it has a console window of its own.
func TestAILoginConsoleChild(t *testing.T) {
	out := os.Getenv(aiLoginChildEnv)
	if out == "" {
		t.Skip("started by TestAILoginOpensAConsole only")
	}
	r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	b, _ := json.Marshal(map[string]any{"args": flag.Args(), "console": r != 0})
	os.WriteFile(out, b, 0o600)
}

// The sign-in window really opens: a console of its own, with the
// arguments as they were. It shows a window on the screen, so it runs
// only with ASKORUS_TEST_UI=1; it starts this test program, not an AI.
func TestAILoginOpensAConsole(t *testing.T) {
	if os.Getenv("ASKORUS_TEST_UI") != "1" {
		t.Skip("opens a console window: set ASKORUS_TEST_UI=1")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "child.json")
	t.Setenv(aiLoginChildEnv, out)
	args := []string{"-test.run=^TestAILoginConsoleChild$", "--", "auth", "a b", `x&y|z`, `"q"`}
	wait, err := startInConsole(exe, args, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("the window did not end")
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Args    []string
		Console bool
	}
	json.Unmarshal(b, &got)
	if !got.Console || !slices.Equal(got.Args, []string{"auth", "a b", `x&y|z`, `"q"`}) {
		t.Errorf("%s", b)
	}
}
