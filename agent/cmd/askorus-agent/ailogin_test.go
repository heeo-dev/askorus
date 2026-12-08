package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// loginAdapter is an AI with a sign-in command of its own.
type loginAdapter struct {
	name, exe string
	args      []string
}

func (a loginAdapter) Agent() string                         { return a.name }
func (a loginAdapter) Info(context.Context) core.AdapterInfo { return core.AdapterInfo{Agent: a.name} }
func (a loginAdapter) ListSessions(context.Context) (core.ListResult, error) {
	return core.ListResult{}, nil
}
func (a loginAdapter) LoginCommand() (string, []string, error) {
	if a.exe == "" {
		return "", nil, errors.New("not found")
	}
	return a.exe, a.args, nil
}

// plainAdapter has none (Antigravity).
type plainAdapter struct{ name string }

func (a plainAdapter) Agent() string                         { return a.name }
func (a plainAdapter) Info(context.Context) core.AdapterInfo { return core.AdapterInfo{Agent: a.name} }
func (a plainAdapter) ListSessions(context.Context) (core.ListResult, error) {
	return core.ListResult{}, nil
}

func exeIn(t *testing.T, dir, name string) string {
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		name += ".exe"
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// R-241: the sign-in the setup window starts (decision N): only for an AI
// the agent asks, with a sign-in of its own, that wants signing in now;
// the AI's own program with the adapter's fixed arguments, never a shell
// or a script.
func TestAILoginPlan(t *testing.T) {
	dir := t.TempDir()
	claude := exeIn(t, dir, "claude")
	codex := exeIn(t, dir, "codex")
	adapters := []core.Adapter{
		loginAdapter{"claude", claude, []string{"auth", "login"}},
		loginAdapter{"codex", codex, []string{"login"}},
		loginAdapter{"opencode", "", nil}, // not found
		plainAdapter{"agy"},
	}
	for _, c := range []struct {
		id, state string
		err       error // nil: planned
		exe       string
		args      []string
	}{
		{"claude", tray.AISignedOut, nil, claude, []string{"auth", "login"}},
		{"claude", tray.AIExpiring, nil, claude, []string{"auth", "login"}},
		{"codex", tray.AISignedOut, nil, codex, []string{"login"}},
		{"claude", tray.AIReady, errAISignedIn, "", nil},
		{"claude", tray.AIMissing, errAISignedIn, "", nil},
		{"claude", "", errAISignedIn, "", nil}, // not read yet
		{"agy", tray.AISignedOut, errAINoLogin, "", nil},
		{"bash", tray.AISignedOut, errAINoLogin, "", nil},
		{"", tray.AISignedOut, errAINoLogin, "", nil},
		{"Claude", tray.AISignedOut, errAINoLogin, "", nil},
	} {
		exe, args, err := aiLoginPlan(adapters, c.id, c.state)
		if !errors.Is(err, c.err) || exe != c.exe || !slices.Equal(args, c.args) {
			t.Errorf("%q %s: %q %q %v", c.id, c.state, exe, args, err)
		}
	}
	if _, _, err := aiLoginPlan(adapters, "opencode", tray.AISignedOut); err == nil {
		t.Error("an AI that was not found was planned")
	}
	// What the adapter gives is checked again: a script, a relative path
	// and a shell are never started.
	for _, exe := range []string{filepath.Join(dir, "claude.cmd"), "claude.exe", exeIn(t, dir, "cmd"), exeIn(t, dir, "powershell"), exeIn(t, dir, "pwsh"), exeIn(t, dir, "bash")} {
		os.WriteFile(filepath.Join(dir, "claude.cmd"), []byte("x"), 0o755)
		a := []core.Adapter{loginAdapter{"claude", exe, []string{"auth", "login"}}}
		if _, _, err := aiLoginPlan(a, "claude", tray.AISignedOut); err == nil {
			t.Errorf("%s was planned", exe)
		}
	}
}

// One window for each AI at a time; when it closes, the AIs are read again.
func TestAILoginOneWindow(t *testing.T) {
	dir := t.TempDir()
	claude := exeIn(t, dir, "claude")
	saved := aiLoginStart
	t.Cleanup(func() { aiLoginStart = saved })
	type started struct {
		exe  string
		args []string
	}
	var runs []started
	closeWin := make(chan struct{})
	aiLoginStart = func(exe string, args []string, dir string) (func(), error) {
		runs = append(runs, started{exe, args})
		return func() { <-closeWin }, nil
	}
	d := &trayDeps{adapters: []core.Adapter{loginAdapter{"claude", claude, []string{"auth", "login"}}}, again: make(chan struct{}, 1),
		ais: []tray.AI{{ID: "claude", State: tray.AISignedOut}}}
	if err := d.aiLogin("claude"); err != nil {
		t.Fatal(err)
	}
	if err := d.aiLogin("claude"); !errors.Is(err, errAILoginOpen) {
		t.Fatalf("a second window: %v", err)
	}
	if len(runs) != 1 || runs[0].exe != claude || !slices.Equal(runs[0].args, []string{"auth", "login"}) {
		t.Fatalf("started %+v", runs)
	}
	close(closeWin)
	select {
	case <-d.again:
	case <-time.After(5 * time.Second):
		t.Fatal("the AIs were not read again")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d.mu.Lock()
		open := d.logins["claude"]
		d.mu.Unlock()
		if !open {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the window stays counted as open")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := d.aiLogin("claude"); err != nil || len(runs) != 2 {
		t.Fatalf("after it closed: %v, %d", err, len(runs))
	}
	// A start that fails leaves no window counted.
	aiLoginStart = func(string, []string, string) (func(), error) { return nil, errors.New("no") }
	d.logins = nil
	if err := d.aiLogin("claude"); err == nil || d.logins["claude"] {
		t.Fatalf("a failed start: %v %v", err, d.logins)
	}
}
