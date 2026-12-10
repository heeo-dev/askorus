package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/adapter/claude"
	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// aiLookupOnly makes the AI lookup see path and nothing of this PC
// (R-262): every folder the adapters fall back to when an AI is not on
// PATH points at an empty temporary folder (agy in %LOCALAPPDATA%\agy\bin,
// an npm prefix in %APPDATA%, ~/.local/bin), and the trayDeps the tests
// build keep this PATH (keepPath) instead of reading the PC's own from the
// registry, which found the AIs installed on it.
func aiLookupOnly(t *testing.T, path string) {
	t.Helper()
	t.Setenv("PATH", path)
	for _, k := range []string{
		"HOME",         // the usual folders of macOS and Linux
		"USERPROFILE",  // os.UserHomeDir on Windows
		"LOCALAPPDATA", // agy's installer folder on Windows
		"APPDATA",      // npm's global folder on Windows
		"CODEX_HOME", "CLAUDE_CONFIG_DIR",
	} {
		t.Setenv(k, t.TempDir())
	}
}

// keepPath is a trayDeps.refreshPath that leaves the test's PATH alone.
func keepPath() bool { return false }

// R-243: an AI installed from the setup window while the agent runs is
// found when the window reads the AIs again, by the same adapters the
// asks use (#89 review). Before, the adapters looked once at the start and
// the AI stayed 'not found' until a restart.
func TestTrayFindsAnAIInstalledLater(t *testing.T) {
	bin := t.TempDir()
	aiLookupOnly(t, bin)
	asks := append([]core.Adapter{claude.New(claude.Options{ClaudeDir: t.TempDir()})}, askOnlyAdapters(config.Config{}, false)...)
	d := &trayDeps{adapters: asks, refreshPath: keepPath} // the same adapters, as serve gives them
	state := func(id string) string {
		for _, a := range d.adapters {
			if a.Agent() == id {
				return trayAI(a.Info(context.Background())).State
			}
		}
		return ""
	}
	d.refind()
	for _, id := range []string{"claude", "codex", "opencode"} {
		if st := state(id); st != tray.AIMissing {
			t.Fatalf("%s before the install: %s", id, st)
		}
	}
	claudeExe, codexExe := exeIn(t, bin, "claude"), exeIn(t, bin, "codex")
	d.refind()
	for id, exe := range map[string]string{"claude": claudeExe, "codex": codexExe} {
		for _, a := range asks {
			if a.Agent() != id {
				continue
			}
			got, _, err := a.(core.LoginStarter).LoginCommand()
			if err != nil || filepath.Clean(got) != exe {
				t.Errorf("%s after the install: %q %v", id, got, err)
			}
			for _, n := range a.Info(context.Background()).Notices {
				if n == id+"_not_found" {
					t.Errorf("%s is still not found", id)
				}
			}
		}
	}
	if st := state("opencode"); st != tray.AIMissing {
		t.Errorf("opencode, not installed: %s", st)
	}
}

// The setup window asks the agent to read the AIs when it is shown
// (ai-read); shown again and again, it reads once a while.
func TestTrayAIRead(t *testing.T) {
	h := newTrayHost(t.TempDir(), quietLogger())
	now := time.Now()
	h.now = func() time.Time { return now }
	r := tray.Request{Do: tray.DoAIRead}
	if r.Check() != nil || (tray.Request{Do: tray.DoAIRead, Arg: "x"}).Check() == nil {
		t.Fatal("ai-read takes nothing")
	}
	if why := h.take(r); why != "" {
		t.Fatal(why)
	}
	h.release(r)
	if why := h.take(r); why == "" {
		t.Fatal("read again at once")
	}
	now = now.Add(trayReadGap)
	if why := h.take(r); why != "" {
		t.Fatal(why)
	}
	h.release(r)
	reads := 0
	w := trayWork{readAIs: func() { reads++ }}
	do, got := actRig(t, w)
	do(r)
	if ms := got(); len(ms) != 0 || reads != 1 {
		t.Fatalf("told %+v, %d reads", ms, reads)
	}
}

// The sign-in and the asks find an AI the same way, and never in the
// current folder or a relative PATH entry (#89 review).
func TestAIFoundOnlyOnAbsolutePath(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	exeIn(t, cwd, "claude")
	exeIn(t, cwd, "codex")
	os.Mkdir(filepath.Join(cwd, "rel"), 0o755)
	exeIn(t, filepath.Join(cwd, "rel"), "opencode")
	aiLookupOnly(t, strings.Join([]string{".", "rel", ""}, string(os.PathListSeparator)))
	asks := append([]core.Adapter{claude.New(claude.Options{ClaudeDir: t.TempDir()})}, askOnlyAdapters(config.Config{}, false)...)
	d := &trayDeps{adapters: asks, refreshPath: keepPath}
	d.refind()
	for _, a := range asks {
		if ls, ok := a.(core.LoginStarter); ok {
			if exe, _, err := ls.LoginCommand(); err == nil {
				t.Errorf("%s found at %q", a.Agent(), exe)
			}
		}
	}
}
