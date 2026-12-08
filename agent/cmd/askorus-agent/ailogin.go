package main

// An AI's own sign-in from the setup window's AI step (#59, decision N):
// the agent starts the real executable the adapter found, with the
// adapter's fixed arguments, in a terminal window of its own, without a
// shell. The person signs in there; nothing of the sign-in passes through
// the agent, and the agent reads no sign-in file.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/proc"
	"github.com/heeo-dev/askorus/agent/internal/tray"
)

var (
	// errAINoLogin: the AI has no sign-in the agent starts (Antigravity,
	// whose terms are on hold, or an AI the agent does not ask).
	errAINoLogin = errors.New("no sign-in the agent starts for this AI")
	// errAISignedIn: the AI is not one that wants signing in now.
	errAISignedIn = errors.New("the AI does not want signing in now")
	// errAILoginOpen: its sign-in window is open already.
	errAILoginOpen = errors.New("its sign-in window is open already")
)

// aiLoginStart starts exe with args in a terminal window of its own, from
// dir, and returns a wait for its end. Replaced in tests.
var aiLoginStart = startInConsole

// aiLoginPlan is what aiLogin would start for the AI id in state st: the
// adapter's exe and arguments, checked. A shell is never started: the exe
// is the AI's own program (proc.CheckExe: not a script, on Windows an
// .exe), never cmd.exe or PowerShell.
func aiLoginPlan(adapters []core.Adapter, id, st string) (string, []string, error) {
	if !slices.Contains(tray.AIIDs, id) {
		return "", nil, errAINoLogin
	}
	if st != tray.AISignedOut && st != tray.AIExpiring {
		return "", nil, errAISignedIn
	}
	i := slices.IndexFunc(adapters, func(a core.Adapter) bool { return a.Agent() == id })
	if i < 0 {
		return "", nil, errAINoLogin
	}
	ls, ok := adapters[i].(core.LoginStarter)
	if !ok {
		return "", nil, errAINoLogin
	}
	exe, args, err := ls.LoginCommand()
	if err != nil {
		return "", nil, err
	}
	if err := proc.CheckExe(exe); err != nil {
		return "", nil, err
	}
	if shellLike(exe) {
		return "", nil, proc.ErrScript
	}
	return exe, args, nil
}

// shellLike says whether exe is a shell: never started for a sign-in.
func shellLike(exe string) bool {
	switch strings.ToLower(strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))) {
	case "cmd", "powershell", "pwsh", "sh", "bash", "zsh", "wsl", "conhost", "wt":
		return true
	}
	return false
}

// aiLogin starts the sign-in of the AI id, when the agent sees it wants
// one; at most one window for each AI. When the window closes, the AIs'
// states are read again.
func (d *trayDeps) aiLogin(id string) error {
	d.mu.Lock()
	st := ""
	for _, a := range d.ais {
		if a.ID == id {
			st = a.State
		}
	}
	busy := d.logins[id]
	d.mu.Unlock()
	exe, args, err := aiLoginPlan(d.adapters, id, st)
	if err != nil {
		return err
	}
	if busy {
		return errAILoginOpen
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	d.mu.Lock()
	if d.logins == nil {
		d.logins = map[string]bool{}
	}
	if d.logins[id] {
		d.mu.Unlock()
		return errAILoginOpen
	}
	d.logins[id] = true
	d.mu.Unlock()
	wait, err := aiLoginStart(exe, args, home)
	if err != nil {
		d.mu.Lock()
		delete(d.logins, id)
		d.mu.Unlock()
		return err
	}
	go func() {
		wait()
		d.mu.Lock()
		delete(d.logins, id)
		d.mu.Unlock()
		d.readAIsSoon()
	}()
	return nil
}
