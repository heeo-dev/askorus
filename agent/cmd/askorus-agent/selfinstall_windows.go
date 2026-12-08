//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/adapter/claude"
	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/early"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/tray/win"
	"github.com/heeo-dev/askorus/agent/internal/update"
	"github.com/heeo-dev/askorus/agent/internal/winshell"
)

// The agent opened from Explorer installs itself, and Settings › Apps
// uninstalls it (#59, plan part 29, PR-5). See selfinstall.go for the
// decision.

// The test seams, taken only in a test run (ASKORUS_TEST_NO_TAILNET=1).
// The self-install IT gives every place a test one of its own, so nothing
// of this PC's real install is touched: the install folder through
// LOCALAPPDATA, the registry through a key under HKCU\Software\Askorus-test
// and the Start menu through a folder.
const (
	testRegEnv       = "ASKORUS_TEST_REG_ROOT"
	testStartMenuEnv = "ASKORUS_TEST_START_MENU"
	// The windows' answers: ok or cancel (none: cancel), and the check
	// boxes as 1 and 0 in order (none: as the window has them). What the
	// windows and messages said goes to the file of testUILogEnv.
	testUIAnswerEnv = "ASKORUS_TEST_UI_ANSWER"
	testUIChecksEnv = "ASKORUS_TEST_UI_CHECKS"
	testUILogEnv    = "ASKORUS_TEST_UI_LOG"
)

func inTestRun() bool { return os.Getenv(noNodeEnv) == "1" }

// shellPlaces is where the shortcut and the uninstall entry go: this
// user's in a real run; in a test run only the test ones, and none when
// the test did not give them.
func shellPlaces() (winshell.Places, error) {
	if !inTestRun() {
		return winshell.Default()
	}
	reg, menu := os.Getenv(testRegEnv), os.Getenv(testStartMenuEnv)
	if reg == "" || menu == "" {
		return winshell.Places{}, errors.New("a test run has no Start menu or registry of its own")
	}
	p := winshell.Places{Programs: menu, RegPrefix: reg}
	if _, err := p.Key(""); err != nil {
		return winshell.Places{}, err
	}
	return p, nil
}

// installTarget is where the agent is installed (part 27).
func installTarget() string {
	return update.InstallPath("windows", os.Getenv, "")
}

// ownExe is this program's file.
func ownExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

// saysHidden is update.Says without a console window: the agent opened
// from Explorer has no console, so a console program it runs would get a
// window of its own.
var saysHidden = func(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// clickUI shows the windows and messages; a test run answers from its
// environment and writes what was shown to a file.
type clickUI struct{ lang string }

func (u clickUI) log(line string) {
	p := os.Getenv(testUILogEnv)
	if p == "" {
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, strings.ReplaceAll(line, "\n", " | "))
}

// ask shows a form; the check boxes and whether OK was pressed.
func (u clickUI) ask(v tray.FormView) ([]bool, bool) {
	if !inTestRun() {
		return win.Form(v)
	}
	u.log("form " + v.Title)
	checks := make([]bool, len(v.Checks))
	for i, c := range v.Checks {
		checks[i] = c.On
	}
	if s := os.Getenv(testUIChecksEnv); s != "" {
		for i := range checks {
			checks[i] = i < len(s) && s[i] == '1'
		}
	}
	return checks, os.Getenv(testUIAnswerEnv) == "ok"
}

// say shows the message of kind.
func (u clickUI) say(kind string, warn bool, args ...any) {
	title, text := tray.InstallSay(u.lang, kind, args...)
	if !inTestRun() {
		win.Message(title, text, warn)
		return
	}
	u.log("say " + kind + " " + text)
}

// clickCmd is the agent opened with no argument from Explorer (early
// relaunched it without its console window).
func clickCmd(dir string) error {
	ui := clickUI{lang: uiLang()}
	cfg, err := config.Load(dir)
	if err != nil {
		ui.say(tray.SayFailed, true, err.Error())
		return nil
	}
	exe, err := ownExe()
	if err != nil {
		ui.say(tray.SayFailed, true, err.Error())
		return nil
	}
	target := installTarget()
	f := clickFacts{Elevated: claude.SelfElevated(), Release: update.IsRelease(version), Mine: version,
		Here: update.SamePath("windows", exe, target), Running: agentRunning(cfg.Port)}
	if !f.Here && target != "" {
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			said, _ := saysHidden(target)
			f.Installed = saidVersion(said)
			f.Broken = f.Installed == ""
		}
	}
	act, newer := decideClick(f)
	switch act {
	case actElevated:
		ui.say(tray.SayElevated, true)
	case actDev:
		ui.say(tray.SayDevBuild, false, version)
	case actOldInstall:
		if inTestRun() {
			ui.log("clipboard " + installLine) // not this PC's clipboard
		} else {
			_ = clipboardWrite(installLine)
		}
		if f.Broken {
			ui.say(tray.SayBrokenInstall, true, target, installLine)
		} else {
			ui.say(tray.SayOldInstall, true, f.Installed, installLine)
		}
	case actShowSetup:
		if err := signalShowSetup(dir, cfg.Port); err != nil {
			ui.say(tray.SayRunning, false)
		}
	case actStart:
		run := exe
		if !f.Here {
			run = target
		}
		if err := startHidden(dir, cfg.Port, run); err != nil {
			ui.say(tray.SayFailed, true, err.Error())
			return nil
		}
	case actInstall:
		installFlow(dir, cfg.Port, exe, target, ui)
	}
	if newer {
		ui.say(tray.SayNewerFile, false, version, f.Installed)
	}
	return nil
}

// startHidden starts exe's serve in the background as `start` does, and
// tells it it was started from Explorer (announceEnv). The window it opens
// may come to the front: this program is the one the person works in.
func startHidden(dir string, port int, exe string) error {
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o700); err != nil {
		return err
	}
	const asfwAny = ^uint32(0)
	allowForeground(asfwAny)
	os.Setenv(announceEnv, "1")
	defer os.Unsetenv(announceEnv)
	out := filepath.Join(dir, "logs", "background.out")
	pid, err := startDetached(exe, []string{"serve"}, dir, out)
	if err != nil {
		return err
	}
	if !waitRunning(port, true, 15*time.Second) {
		return fail("the agent (pid %d) did not start; see %s", "에이전트(pid %d)가 켜지지 않았습니다. %s를 보세요", pid, out)
	}
	return nil
}

// installFlow asks, installs and starts the installed agent.
func installFlow(dir string, port int, exe, target string, ui clickUI) {
	if target == "" {
		ui.say(tray.SayInstallFailed, true, "LOCALAPPDATA")
		return
	}
	checks, ok := ui.ask(tray.InstallForm(ui.lang, filepath.Dir(target)))
	if !ok {
		return
	}
	partly, err := selfInstall(dir, exe, target, checks[tray.InstallCheckAutostart], checks[tray.InstallCheckPath])
	switch {
	case errors.Is(err, update.ErrBusy):
		ui.say(tray.SayBusy, true)
		return
	case err != nil:
		ui.say(tray.SayInstallFailed, true, err.Error())
		return
	}
	if err := startHidden(dir, port, target); err != nil {
		ui.say(tray.SayStartFailed, true, err.Error())
		return
	}
	if len(partly) > 0 {
		ui.say(tray.SayInstallPartly, true, strings.Join(partly, "\n"))
		return
	}
	ui.say(tray.SayInstalled, false)
}

// selfInstall copies this program to target and sets up what install.ps1
// sets up. The program is written as a new file, so the mark of the
// internet on the downloaded one does not come along (decision T). It
// never replaces an installed agent (decision C). Until the program is in
// place a failure leaves nothing behind; after it, the steps that did not
// work are returned and the agent is installed.
func selfInstall(dir, exe, target string, autostart, onPath bool) (partly []string, err error) {
	places, err := shellPlaces()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	unlock, err := update.Lock(dir, os.Getpid(), updatePID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	folder := filepath.Dir(target)
	_, statErr := os.Stat(folder)
	madeFolder := errors.Is(statErr, os.ErrNotExist)
	if _, err := os.Stat(target); err == nil {
		return nil, fmt.Errorf("%s is there already", target)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	staged := update.Sibling(target, "windows", "new")
	undo := func() {
		os.Remove(staged)
		if madeFolder {
			os.Remove(folder) // only when empty
		}
	}
	if err := copyNew(exe, staged); err != nil {
		undo()
		return nil, err
	}
	said, _ := saysHidden(staged)
	if saidVersion(said) != version {
		undo()
		return nil, fmt.Errorf("the copy in %s did not say version %s (%q)", folder, version, said)
	}
	if err := os.Rename(staged, target); err != nil {
		undo()
		return nil, err
	}
	// The order of install.ps1: PATH, then start at sign-in; then what
	// only this way of installing makes at once (decision G).
	if onPath {
		if _, err := userPathAdd(folder); err != nil {
			partly = append(partly, "PATH: "+err.Error())
		}
	}
	if autostart {
		if err := autostartSet(target); err != nil {
			partly = append(partly, "autostart: "+err.Error())
		}
	}
	if err := writeShell(places, target, true); err != nil {
		partly = append(partly, "Start menu: "+err.Error())
	}
	return partly, nil
}

// copyNew writes src's content to dst, a file that must not be there yet.
func copyNew(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

// writeShell writes the uninstall entry of the agent at exe and, when link,
// the Start menu shortcut, then the marker (decision G).
func writeShell(places winshell.Places, exe string, link bool) error {
	folder := filepath.Dir(exe)
	var size uint32
	if st, err := os.Stat(exe); err == nil {
		size = uint32((st.Size() + 1023) / 1024)
	}
	if err := places.WriteEntry(winshell.Entry{
		Name: "Askorus PC agent", Version: version, Publisher: "Askorus", Folder: folder, Icon: exe,
		Uninstall: `"` + exe + `" ` + uninstallUIArg, URL: "https://github.com/heeo-dev/askorus", SizeKB: size,
	}); err != nil {
		return err
	}
	if link {
		if err := os.MkdirAll(places.Programs, 0o755); err != nil {
			return err
		}
		// Started minimized, the console window of `start` does not come
		// up before early takes it away.
		if err := winshell.WriteLink(places.LinkPath(), winshell.Link{Target: exe, Args: "start", Dir: folder,
			Description: "Askorus PC agent", Minimized: true}); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(folder, shellMarker), []byte(version+"\n"), 0o644)
}

// shellSyncCmd is run by serve when the agent at the install path has not
// written its shortcut and entry yet (an update brought it, or the one-line
// install): it writes them as decision G says. A command of its own, so
// serve does not load the shell's DLLs (they bring user32 along).
func shellSyncCmd() error {
	exe, err := ownExe()
	if err != nil {
		return err
	}
	if !update.IsRelease(version) || !update.SamePath("windows", exe, installTarget()) {
		return nil
	}
	places, err := shellPlaces()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), shellMarker))
	entry, link := shellNext(string(b), err == nil, version)
	if !entry {
		return nil
	}
	return writeShell(places, exe, link)
}

// shellSyncLater starts shell-sync when it has something to do; serve calls
// it once.
func shellSyncLater(logger interface{ Warn(string, ...any) }) {
	exe, err := ownExe()
	if err != nil || !update.IsRelease(version) || !update.SamePath("windows", exe, installTarget()) {
		return
	}
	if _, err := shellPlaces(); err != nil {
		return
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), shellMarker))
	if entry, _ := shellNext(string(b), err == nil, version); !entry {
		return
	}
	cmd := exec.Command(exe, shellSyncArg)
	cmd.SysProcAttr = detachedAttr()
	if err := cmd.Start(); err != nil {
		logger.Warn("the Start menu shortcut was not made", "err", err.Error())
		return
	}
	go cmd.Wait()
}

// uninstallShell removes the shortcut and the uninstall entry when this
// program is the installed one (uninstall from a terminal too).
func uninstallShell() error {
	exe, err := ownExe()
	if err != nil || !update.SamePath("windows", exe, installTarget()) {
		return nil
	}
	places, err := shellPlaces()
	if err != nil {
		return nil // a test run without places of its own
	}
	return removeShell(places)
}

func removeShell(places winshell.Places) error {
	err := places.RemoveEntry()
	if e := os.Remove(places.LinkPath()); e != nil && !errors.Is(e, os.ErrNotExist) && err == nil {
		err = e
	}
	return err
}

// uninstallUICmd is Settings › Apps' uninstall (decision M): it asks, stops
// the agent, does uninstall's work (with -all when asked), removes the
// shortcut and the entry, moves the running program to the temp folder and
// deletes the install folder.
func uninstallUICmd(dir string) error {
	ui := clickUI{lang: uiLang()}
	exe, err := ownExe()
	if err != nil {
		ui.say(tray.SayFailed, true, err.Error())
		return nil
	}
	target := installTarget()
	here := update.SamePath("windows", exe, target)
	places, err := shellPlaces()
	if err != nil {
		ui.say(tray.SayFailed, true, err.Error())
		return nil
	}
	checks, ok := ui.ask(tray.UninstallForm(ui.lang, filepath.Dir(target)))
	if !ok {
		return nil
	}
	all := checks[tray.UninstallCheckAll]
	if _, err := os.Stat(dir); err == nil {
		unlock, err := update.Lock(dir, os.Getpid(), updatePID)
		if errors.Is(err, update.ErrBusy) {
			ui.say(tray.SayBusy, true)
			return nil
		}
		if err == nil {
			defer unlock()
		}
	}
	var left []string
	if all {
		var out bytes.Buffer
		if err := uninstallCmd(dir, []string{"-yes", "-all"}, strings.NewReader(""), &out); err != nil {
			left = append(left, err.Error())
		}
	} else if err := uninstallKeep(dir); err != nil {
		left = append(left, err.Error())
	}
	if err := removeShell(places); err != nil {
		left = append(left, err.Error())
	}
	if here {
		left = append(left, removeInstall(exe, dir)...)
	}
	switch {
	case len(left) > 0:
		ui.say(tray.SayUninstallLeft, true, strings.Join(left, "\n"))
	case all:
		ui.say(tray.SayUninstalledAll, false)
	default:
		ui.say(tray.SayUninstalled, false, dir)
	}
	return nil
}

// uninstallKeep is uninstall's work that keeps the settings, the paired
// phones and the Tailscale sign-in: the agent stops, and it no longer
// starts at sign-in or is on PATH.
func uninstallKeep(dir string) error {
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if agentRunning(cfg.Port) {
		if err := shutdownCmd(dir, io.Discard); err != nil {
			return err
		}
	}
	if err := uninstallAutostart(); err != nil {
		return err
	}
	if folder, err := exeDir(); err == nil && userPathHas(folder) {
		if _, err := uninstallPath(folder); err != nil {
			return err
		}
	}
	return nil
}

// removeInstall moves the running program out of the install folder (a
// running program can be renamed on its volume, #35) and deletes the
// folder; what it could not do is returned. The agent's own folder is
// never inside it, but if it were, the folder stays.
func removeInstall(exe, dir string) []string {
	folder := filepath.Dir(exe)
	if rel, err := filepath.Rel(folder, dir); err == nil && !strings.HasPrefix(rel, "..") {
		return []string{folder}
	}
	gone := filepath.Join(os.TempDir(), fmt.Sprintf("askorus-agent-removed-%d.exe", time.Now().UnixNano()))
	if err := os.Rename(exe, gone); err != nil {
		return []string{exe}
	}
	if err := os.RemoveAll(folder); err != nil {
		return []string{folder}
	}
	return nil
}

// startFromClick is start opened from the Start menu or Explorer: with the
// agent running it opens the setup window; else the agent it starts says
// it runs (true: start has nothing more to do).
func startFromClick(dir string, port int) bool {
	if early.Launch != early.LaunchClick && early.Launch != early.LaunchShortcut {
		return false
	}
	if agentRunning(port) {
		if err := signalShowSetup(dir, port); err != nil {
			clickUI{lang: uiLang()}.say(tray.SayRunning, false)
		}
		return true
	}
	os.Setenv(announceEnv, "1")
	return false
}

// clickFailed shows what went wrong to a person who opened the agent with
// no terminal; false when there is a terminal to print it.
func clickFailed(err error) bool {
	if early.Launch != early.LaunchClick && early.Launch != early.LaunchShortcut {
		return false
	}
	var b bytes.Buffer
	printError(&b, err)
	clickUI{lang: uiLang()}.say(tray.SayFailed, true, strings.TrimSpace(b.String()))
	return true
}
