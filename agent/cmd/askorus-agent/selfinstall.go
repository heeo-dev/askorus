package main

import (
	"strings"

	"github.com/heeo-dev/askorus/agent/internal/update"
)

// The agent opened from Explorer (#59, plan part 29, PR-5): the downloaded
// exe installs itself; opened again, or opened where it is installed, it
// starts the agent or opens the setup window. The decision is here, apart
// from Windows, so it is tried on every OS; selfinstall_windows.go does it.

// clickFacts is what the agent opened with no argument knows.
type clickFacts struct {
	Elevated bool   // run as administrator
	Release  bool   // a release build (update.IsRelease)
	Here     bool   // this file is the installed agent
	Mine     string // this agent's version
	// Installed is the installed agent's version: "" when none is
	// installed, or when Broken.
	Installed string
	Broken    bool // an installed file that did not say its version
	Running   bool // an agent runs (its port's stop event is there)
}

// What the agent opened with no argument does.
type clickAct int

const (
	actElevated   clickAct = iota // say: open it with normal rights
	actDev                        // say: a development build does not install itself
	actInstall                    // the install window, then install
	actShowSetup                  // the running agent opens its setup window
	actStart                      // start the installed agent
	actOldInstall                 // the installed one cannot update itself: the install line
)

// selfInstallMin is the oldest installed agent a downloaded one leaves in
// place: from it on the agent updates itself through signed releases
// (#35). An older one is replaced with the install line (decision C).
const selfInstallMin = "0.5.0"

// installLine is the one line that installs or updates the agent from the
// latest release (README).
const installLine = "irm https://github.com/heeo-dev/askorus/releases/latest/download/install.ps1 | iex"

// decideClick is what to do, and whether this file is newer than the
// installed agent (said, never installed: decision C).
func decideClick(f clickFacts) (act clickAct, newer bool) {
	switch {
	case f.Elevated:
		return actElevated, false
	case !f.Release:
		return actDev, false
	case f.Here && f.Running:
		return actShowSetup, false
	case f.Here:
		return actStart, false
	case f.Installed == "" && !f.Broken:
		return actInstall, false
	case f.Broken || update.Newer(selfInstallMin, f.Installed):
		return actOldInstall, false
	}
	newer = update.Newer(f.Mine, f.Installed)
	if f.Running {
		return actShowSetup, newer
	}
	return actStart, newer
}

// saidVersion is the version in what `askorus-agent version` printed, or
// "" when it does not say one. A build of a branch says one too: such an
// installed agent is left as it is.
func saidVersion(said string) string {
	v, ok := strings.CutPrefix(strings.TrimSpace(said), "askorus-agent ")
	if !ok || v == "" || strings.ContainsAny(v, " \t\r\n") {
		return ""
	}
	return v
}

// announceEnv tells the serve that `start` runs, when the agent was started
// from Explorer or the Start menu, that its first icon says it runs (when
// the setup is done; else the setup window opens anyway).
const announceEnv = "ASKORUS_ANNOUNCE"

// shellMarker is the file in the install folder that says which version
// last wrote the Start menu shortcut and the uninstall entry (decision G):
// with none, the shortcut is made; with another version, only the entry is
// written again, so a shortcut the person deleted is not made again.
const shellMarker = "askorus-shell.txt"

// shellMinVersion is the first version that writes the Start menu shortcut
// and the Settings › Apps entry, and runs uninstall-ui behind the entry.
const shellMinVersion = "0.7.0"

// shellNext says what an agent at the install path does about the shortcut
// and the entry, given the marker it read (ok false: no marker).
func shellNext(marker string, ok bool, mine string) (entry, link bool) {
	switch {
	case !ok:
		return true, true
	case strings.TrimSpace(marker) != mine:
		return true, false
	}
	return false, false
}

// The hidden commands of Settings › Apps and of the shortcut's upkeep (not
// in the usage).
const (
	uninstallUIArg = "uninstall-ui"
	shellSyncArg   = "shell-sync"
)
