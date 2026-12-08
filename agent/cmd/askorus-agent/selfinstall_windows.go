//go:build windows

package main

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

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
// decision and guard.go for what is checked first.

// The test places, taken only when selfTest says so (a test binary, or a
// build of the self-install IT, run without the Tailscale node). The IT
// gives every place a test one of its own, so nothing of this PC's real
// install is touched: the install folder through LOCALAPPDATA, the
// registry through a key under HKCU\Software\Askorus-test and the Start
// menu through a folder.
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

// shellPlaces is where the shortcut and the uninstall entry go: this
// user's in a real run. A test run (no Tailscale node) gets only the test
// places, and none when its build does not take them or the test did not
// give them.
func shellPlaces() (winshell.Places, error) {
	if os.Getenv(noNodeEnv) != "1" {
		return winshell.Default()
	}
	reg, menu := os.Getenv(testRegEnv), os.Getenv(testStartMenuEnv)
	if !selfTest() || reg == "" || menu == "" {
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

// reparsePoint reports whether path is a junction, a symbolic link or
// another reparse point.
func reparsePoint(path string) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	a, err := windows.GetFileAttributes(p)
	return err == nil && a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// finalPath is the path Windows reaches path by, with every junction and
// link on the way followed.
func finalPath(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	s := windows.UTF16ToString(buf[:n])
	if rest, ok := strings.CutPrefix(s, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(s, `\\?\`), nil
}

// Why an agent is not taken as the installed one.
var (
	errNoInstallPlace = fail("LOCALAPPDATA is not set, so there is no install folder", "LOCALAPPDATA가 없어 설치 폴더를 알 수 없습니다")
	errNotInstalled   = fail("this file is not the installed Askorus agent; uninstall that one from Settings › Apps",
		"이 파일은 설치된 Askorus가 아닙니다. 설치된 Askorus는 '설정 › 앱'에서 지우세요")
	errLinkedInstall = fail("the install folder is reached through a junction or a link, so Askorus does not change it",
		"설치 폴더가 정션이나 링크를 거쳐 다른 곳을 가리켜 Askorus가 바꾸지 않습니다")
)

// installedAt is nil when exe is the agent installed at target: target is
// known, exe is that file, and neither it nor any folder on its way is a
// junction or a link. It is checked before the install's entries are
// changed (#88 review).
func installedAt(exe, target string) error {
	if target == "" {
		return errNoInstallPlace
	}
	if !sameFile(exe, target) {
		return errNotInstalled
	}
	if _, err := os.Lstat(target); err != nil {
		return err
	}
	// A junction or a link anywhere on the way, or another name for the
	// folder (a short name, a substituted drive).
	if linkedOnTheWay(target) || !samePlace(realPlace(target), longPath(target)) {
		return errLinkedInstall
	}
	return nil
}

// installedSelf is the install path when this program is the installed
// agent (installedAt); tests replace it.
var installedSelf = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	target := installTarget()
	return target, installedAt(exe, target)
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

// errText is err in lang: an error the agent words itself is said in that
// language only (#88 review).
func errText(lang string, err error) string {
	var be biError
	if errors.As(err, &be) {
		if lang == tray.LangKo {
			return be.ko
		}
		return be.en
	}
	return err.Error()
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
	if !selfTest() {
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
	if !selfTest() {
		win.Message(title, text, warn)
		return
	}
	u.log("say " + kind + " " + text)
}

// step is a step's name and what went wrong, in the UI's language.
func (u clickUI) step(step string, err error) string {
	return tray.InstallStep(u.lang, step) + ": " + errText(u.lang, err)
}

// clickCmd is the agent opened with no argument from Explorer (early
// relaunched it without its console window).
func clickCmd(dir string) error {
	ui := clickUI{lang: uiLang()}
	cfg, err := config.Load(dir)
	if err != nil {
		ui.say(tray.SayFailed, true, errText(ui.lang, err))
		return nil
	}
	exe, err := ownExe()
	if err != nil {
		ui.say(tray.SayFailed, true, errText(ui.lang, err))
		return nil
	}
	target := installTarget()
	f := clickFacts{Elevated: claude.SelfElevated(), Release: releaseBuild(), Mine: version,
		Here: target != "" && sameFile(exe, target), Running: agentRunning(cfg.Port)}
	// An administrator or a development build is refused before the install
	// place is looked at: an agent run as administrator never runs a file a
	// normal user can write (#88 review).
	if act, _ := decideClick(f); act != actElevated && act != actDev && !f.Here && target != "" {
		f.Installed, f.Broken = probeInstalled(target)
	}
	act, newer := decideClick(f)
	switch act {
	case actElevated:
		ui.say(tray.SayElevated, true)
	case actDev:
		ui.say(tray.SayDevBuild, false, version)
	case actOldInstall:
		if selfTest() {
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
			ui.say(tray.SayFailed, true, errText(ui.lang, err))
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

// agentMainPath is the agent's program in its Go build info.
const agentMainPath = "github.com/heeo-dev/askorus/agent/cmd/askorus-agent"

// agentBuild reports whether the file at path is a build of the agent's
// program, read from its Go build info without running it.
var agentBuild = func(path string) bool {
	bi, err := buildinfo.ReadFile(path)
	return err == nil && bi.Path == agentMainPath
}

// probeInstalled is the version of the agent installed at target, and
// whether a file there is broken; "", false when none is there. A release
// build keeps its version in no place that can be read without running it
// (-trimpath leaves -ldflags out of the build info), so the file is run
// (`version`, no window) but only when it is a plain file at the install
// place, reached through no junction, link or other name, and a build of
// the agent's program; anything else counts as broken, is not run and is
// left as it is (#88 review).
func probeInstalled(target string) (installed string, broken bool) {
	fi, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil || !fi.Mode().IsRegular() || reparsePoint(target) ||
		linkedOnTheWay(target) || !samePlace(realPlace(target), longPath(target)) || !agentBuild(target) {
		return "", true
	}
	said, _ := saysHidden(target)
	v := saidVersion(said)
	return v, v == ""
}

// installLockDir is the folder of the install's lock. Every change to the
// install at the install place takes the update lock there, whatever
// agent folder its agent has: the self-install, the update of the
// installed agent, the uninstall from a terminal or from Settings › Apps
// and shell-sync (#88 review). It is under LOCALAPPDATA, as the install is.
func installLockDir() (string, error) {
	lad := os.Getenv("LOCALAPPDATA")
	if lad == "" {
		return "", errNoInstallPlace
	}
	d := filepath.Join(lad, config.DirName, "install-lock")
	return d, os.MkdirAll(d, 0o700)
}

// changeLockDir is the folder of the lock a change by this program takes:
// the install's when it is the installed agent, else its agent folder (a
// development or second agent, which changes no install).
func changeLockDir(dir string) (string, error) {
	if _, err := installedSelf(); err != nil {
		return dir, nil
	}
	return installLockDir()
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
		ui.say(tray.SayInstallFailed, true, errText(ui.lang, errNoInstallPlace))
		return
	}
	checks, ok := ui.ask(tray.InstallForm(ui.lang, filepath.Dir(target)))
	if !ok {
		return
	}
	partly, err := selfInstall(exe, target, checks[tray.InstallCheckAutostart], checks[tray.InstallCheckPath], ui)
	switch {
	case errors.Is(err, update.ErrBusy):
		ui.say(tray.SayBusy, true)
		return
	case err != nil:
		ui.say(tray.SayInstallFailed, true, errText(ui.lang, err))
		return
	}
	if err := startHidden(dir, port, target); err != nil {
		ui.say(tray.SayStartFailed, true, errText(ui.lang, err))
		return
	}
	if len(partly) > 0 {
		ui.say(tray.SayInstallPartly, true, strings.Join(partly, "\n"))
		return
	}
	ui.say(tray.SayInstalled, false)
}

// moveNoReplace renames from to to, and fails when to is there: Go's
// os.Rename replaces it on Windows.
func moveNoReplace(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(f, t, 0)
}

// stageCopy writes src's content to a new file of its own in folder (a
// name no other install or update uses) and returns its path.
func stageCopy(src, folder string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(folder, "askorus-agent.install-*.exe")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(out.Name())
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

// selfInstall copies this program to target and sets up what install.ps1
// sets up, under the install's lock (installLockDir). The program is written as a new file, so
// the mark of the internet on the downloaded one does not come along
// (decision T): a copy of its own that is checked to run and then moved in
// place without replacing anything, so what was checked is what is
// installed and an installed agent is never replaced (decision C, #88
// review). Until the program is in place a failure leaves nothing behind;
// after it, the steps that did not work are returned and the agent is
// installed.
func selfInstall(exe, target string, autostart, onPath bool, ui clickUI) (partly []string, err error) {
	places, err := shellPlaces()
	if err != nil {
		return nil, err
	}
	lockDir, err := installLockDir()
	if err != nil {
		return nil, err
	}
	unlock, err := update.Lock(lockDir, os.Getpid(), updatePID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	cleanRemoved()
	folder := filepath.Dir(target)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return nil, fail("%s is there already", "%s가 이미 있습니다", target)
	}
	// Nothing is made through a junction on the way: the folders that are
	// there are checked before the missing ones are made.
	if linkedOnTheWay(folder) {
		return nil, errLinkedInstall
	}
	_, statErr := os.Lstat(folder)
	madeFolder := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	undoFolder := func() {
		if madeFolder {
			os.Remove(folder) // only when empty
		}
	}
	if linkedOnTheWay(folder) || !samePlace(realPlace(folder), longPath(folder)) {
		undoFolder()
		return nil, errLinkedInstall
	}
	staged, err := stageCopy(exe, folder)
	if err != nil {
		undoFolder()
		return nil, err
	}
	undo := func() {
		os.Remove(staged) // its own name: never another's file
		undoFolder()
	}
	said, _ := saysHidden(staged)
	if saidVersion(said) != version {
		undo()
		return nil, fail("the copy in %s did not say version %s (%q)", "%s의 복사본이 버전 %s를 말하지 않았습니다 (%q)", folder, version, said)
	}
	if err := moveNoReplace(staged, target); err != nil {
		undo()
		return nil, err
	}
	// The order of install.ps1: PATH, then start at sign-in; then what
	// only this way of installing makes at once (decision G).
	if onPath {
		if _, err := userPathAdd(folder); err != nil {
			partly = append(partly, ui.step(tray.StepPath, err))
		}
	}
	if autostart {
		if err := autostartSetOwn(target); err != nil {
			partly = append(partly, ui.step(tray.StepAutostart, err))
		}
	}
	if err := writeShell(places, target, true); err != nil {
		partly = append(partly, ui.step(tray.StepShell, err))
	}
	return partly, nil
}

// errShellOther: the Start menu shortcut or the uninstall entry is there
// and belongs to another program; it is left.
var errShellOther = fail("the Start menu shortcut or the Settings › Apps entry belongs to another program; it was left as it is",
	"시작 메뉴 바로 가기나 '설정 › 앱' 항목이 다른 프로그램의 것이라 그대로 두었습니다")

// entryCommand is the uninstall entry's command for the agent at exe.
func entryCommand(exe string) string { return `"` + exe + `" ` + uninstallUIArg }

// entryOwned says whether the uninstall entry is there, and whether it
// uninstalls the agent at exe. An entry that cannot be read is an error,
// never taken for none (#88 review).
func entryOwned(places winshell.Places, exe string) (there, own bool, err error) {
	e, ok, err := places.ReadEntry()
	if err != nil || !ok {
		return ok, false, err
	}
	rest, ok := strings.CutPrefix(e.Uninstall, `"`)
	if !ok {
		return true, false, nil
	}
	p, args, ok := strings.Cut(rest, `"`)
	return true, ok && strings.TrimSpace(args) == uninstallUIArg && sameFile(p, exe), nil
}

// linkOwned says whether the shortcut is there, and whether it starts the
// agent at exe. A shortcut that cannot be looked at is an error; one that
// cannot be read is there and not the agent's.
func linkOwned(places winshell.Places, exe string) (there, own bool, err error) {
	if _, err := os.Lstat(places.LinkPath()); errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	} else if err != nil {
		return false, false, err
	}
	l, err := winshell.ReadLink(places.LinkPath())
	return true, err == nil && sameFile(l.Target, exe), nil
}

// writeShell writes the uninstall entry of the agent at exe and, when link,
// the Start menu shortcut, then the marker (decision G). An entry or a
// shortcut of another program, or one that cannot be read, is left as it
// is (#88 review).
func writeShell(places winshell.Places, exe string, link bool) error {
	folder := filepath.Dir(exe)
	if there, own, err := entryOwned(places, exe); err != nil {
		return err
	} else if there && !own {
		return errShellOther
	}
	if link {
		if there, own, err := linkOwned(places, exe); err != nil {
			return err
		} else if there && !own {
			return errShellOther
		}
	}
	var size uint32
	if st, err := os.Stat(exe); err == nil {
		size = uint32((st.Size() + 1023) / 1024)
	}
	if err := places.WriteEntry(winshell.Entry{
		Name: "Askorus PC agent", Version: version, Publisher: "Askorus", Folder: folder, Icon: exe,
		Uninstall: entryCommand(exe), URL: "https://github.com/heeo-dev/askorus", SizeKB: size,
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

// removeLinkOwned removes the shortcut when it starts the agent at exe.
func removeLinkOwned(places winshell.Places, exe string) error {
	if there, own, err := linkOwned(places, exe); err != nil || !there || !own {
		return err
	}
	return os.Remove(places.LinkPath())
}

// removeEntryOwned removes the uninstall entry when it is the agent's at
// exe.
func removeEntryOwned(places winshell.Places, exe string) error {
	if there, own, err := entryOwned(places, exe); err != nil || !there || !own {
		return err
	}
	return places.RemoveEntry()
}

// shellSyncCmd is run by serve when the agent at the install path has not
// written its shortcut and entry yet (an update brought it, or the one-line
// install): it writes them as decision G says. A command of its own, so
// serve does not load the shell's DLLs (they bring user32 along). It
// writes only as the installed agent and under the install's lock, so it
// never runs with an install, an update or an uninstall (#88 review). When
// the lock is busy it does nothing: an install or an uninstall writes or
// removes them itself, and an update has update-finish write them once it
// has taken (shellSyncHeld).
func shellSyncCmd(dir string) error {
	if !releaseBuild() {
		return nil
	}
	if _, err := installedSelf(); err != nil {
		return nil
	}
	// Both locks: while an agent before 0.7.0 updates to this one it holds
	// the agent folder's, and this version is not taken yet (#88 review).
	locks, err := changeLocks(dir)
	if err != nil {
		return nil
	}
	unlock, err := lockAll(locks...)
	if err != nil {
		return nil
	}
	defer unlock()
	return shellSyncHeld()
}

// shellSyncHeld is shell-sync's work for a caller that holds the install's
// lock: shell-sync, and update-finish once the update has taken. It checks
// again, under the lock, that this program is the installed agent.
func shellSyncHeld() error {
	if !releaseBuild() {
		return nil
	}
	target, err := installedSelf()
	if err != nil {
		return nil
	}
	places, err := shellPlaces()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(target), shellMarker))
	entry, link := shellNext(string(b), err == nil, version)
	if !entry {
		return nil
	}
	return writeShell(places, target, link)
}

// shellAfterRollback removes the shortcut, the marker and the uninstall
// entry of the install at exe once an update went back to from, a version
// before shellMinVersion: that version does not run uninstall-ui, so the
// entry would not work, and the shortcut would say a version that is gone
// (#88 review). Only the install's own at the install place go. The caller
// (update-finish) holds the locks.
func shellAfterRollback(exe, from string) error {
	if !update.Newer(shellMinVersion, from) {
		return nil
	}
	if t := installTarget(); t == "" || !samePlace(realPlace(exe), realPlace(t)) {
		return nil
	}
	places, err := shellPlaces()
	if err != nil {
		return nil // a test run without places of its own
	}
	if err := removeLinkOwned(places, exe); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(filepath.Dir(exe), shellMarker)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return removeEntryOwned(places, exe)
}

// shellSyncLater starts shell-sync when it has something to do; serve calls
// it once. Its log line names no folder.
func shellSyncLater(logger interface{ Warn(string, ...any) }) {
	exe, err := ownExe()
	if err != nil || !releaseBuild() || installTarget() == "" || !sameFile(exe, installTarget()) {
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
		logger.Warn("the Start menu shortcut was not made")
		return
	}
	go cmd.Wait()
}

// shellByUI says uninstall-ui removes the shortcut and the entry itself, in
// its own order (the entry last).
var shellByUI bool

// uninstallShell removes the shortcut, the marker and the uninstall entry
// when this program is the installed agent (uninstall from a terminal,
// which holds the install's lock then).
func uninstallShell() error {
	if shellByUI {
		return nil
	}
	target, err := installedSelf()
	if err != nil {
		return nil // not the installed agent: they are not its
	}
	places, err := shellPlaces()
	if err != nil {
		return nil // a test run without places of its own
	}
	if err := removeLinkOwned(places, target); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(filepath.Dir(target), shellMarker)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return removeEntryOwned(places, target)
}

// errAgentDirInInstall: the agent folder and the install folder are one or
// hold each other, so deleting the one would delete the other.
func errAgentDirInInstall(dir string) error {
	return fail("the agent folder %s and the install folder hold one another", "에이전트 폴더 %s와 설치 폴더가 서로를 담고 있습니다", dir)
}

// errUninstallUIElevated: Settings › Apps' uninstall was started as
// administrator (Run as administrator on the uninstall command).
var errUninstallUIElevated = fail("it was started as administrator. Uninstall Askorus again from Settings › Apps, not as administrator",
	"관리자 권한으로 시작했습니다. 설정 › 앱에서 다시 제거하세요(관리자 권한으로 실행 말고)")

// uninstallUICmd is Settings › Apps' uninstall (decision M). It changes
// nothing unless this program is the installed agent, its agent folder and
// the install folder do not hold each other (where they really are) and,
// with the box ticked, the agent's files may be deleted. Under the
// install's lock, checked again there and held to the end, it stops the
// agent and does uninstall's work (with all when asked: the agent's files,
// agent.json last), removes the shortcut, moves the running program to the
// temp folder, deletes the install folder and removes the uninstall entry
// last. A step that fails stops it there, so what is left can be
// uninstalled again (#88 review).
func uninstallUICmd(dir string) error {
	ui := clickUI{lang: uiLang()}
	refuse := func(err error) error {
		ui.say(tray.SayUninstallRefused, true, errText(ui.lang, err))
		return nil
	}
	// As administrator nothing is looked at or changed (security check
	// after #89): the window says to uninstall from Settings › Apps again.
	if uninstallElevated() {
		return refuse(errUninstallUIElevated)
	}
	check := func(all bool) (string, error) {
		target, err := installedSelf()
		if err != nil {
			return "", err
		}
		if overlap(dir, filepath.Dir(target)) {
			return "", errAgentDirInInstall(dir)
		}
		if all {
			if err := agentDirDeletable(dir); err != nil {
				return "", err
			}
		}
		return target, nil
	}
	target, err := check(false)
	if err != nil {
		return refuse(err)
	}
	places, err := shellPlaces()
	if err != nil {
		return refuse(err)
	}
	checks, ok := ui.ask(tray.UninstallForm(ui.lang, filepath.Dir(target)))
	if !ok {
		return nil
	}
	all := checks[tray.UninstallCheckAll]
	if _, err := check(all); err != nil {
		return refuse(err)
	}
	stopped := func(step string, err error) error {
		ui.say(tray.SayUninstallStopped, true, ui.step(step, err))
		return nil
	}
	locks, err := changeLocks(dir)
	if err != nil {
		return stopped(tray.StepLock, err)
	}
	unlock, err := lockAll(locks...)
	if errors.Is(err, update.ErrBusy) {
		ui.say(tray.SayBusy, true)
		return nil
	}
	if err != nil {
		return stopped(tray.StepLock, err)
	}
	defer unlock()
	// What was checked may have changed while the window was open.
	if t, err := check(all); err != nil || !samePlace(t, target) {
		if err == nil {
			err = errNotInstalled
		}
		return refuse(err)
	}
	shellByUI = true
	defer func() { shellByUI = false }()
	if all {
		var out bytes.Buffer
		err = uninstallRun(dir, uninstallOpts{yes: true, held: true}, strings.NewReader(""), &out)
	} else {
		err = uninstallKeep(dir)
	}
	if err != nil {
		return stopped(tray.StepStop, err)
	}
	var left []string
	if all {
		if left, err = clearAgentFiles(dir); err != nil {
			return stopped(tray.StepSettings, err)
		}
	}
	if err := removeLinkOwned(places, target); err != nil {
		return stopped(tray.StepShortcut, err)
	}
	if err := removeInstall(target, dir); err != nil {
		return stopped(tray.StepProgram, err)
	}
	if err := removeEntryLast(places, target); err != nil {
		ui.say(tray.SayUninstallLeft, true, ui.step(tray.StepEntry, err))
		return nil
	}
	if all {
		// The settings go last of all: until the program and the entry are
		// gone they are the ground to run the uninstall again (#88 review).
		if err := removeSettings(dir); err != nil {
			ui.say(tray.SayUninstallLeft, true, ui.step(tray.StepSettings, err))
			return nil
		}
		unlock()       // its lock file is in the agent folder
		os.Remove(dir) // only when nothing is left in it
		if len(left) > 0 {
			ui.say(tray.SayUninstallLeft, true, ui.step(tray.StepSettings, errLeftInAgentDir(dir, left)))
			return nil
		}
		ui.say(tray.SayUninstalledAll, false)
	} else {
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

// moveAside and removeFolder move without replacing (moveNoReplace) and
// delete a folder (os.RemoveAll); tests make them fail.
var (
	moveAside    = moveNoReplace
	removeFolder = os.RemoveAll
	// removeEntryLast is removeEntryOwned, uninstall-ui's last step; tests
	// see the lock is still held there.
	removeEntryLast = removeEntryOwned
)

// removedPrefix names the program an uninstall moved to the temp folder
// (removeInstall): it still runs then, so it cannot delete itself.
const removedPrefix = "askorus-agent-removed-"

// cleanRemoved deletes the programs earlier uninstalls left in the temp
// folder, at the next serve or install (security check after #89). One
// still running (an uninstall that has not ended) stays for the next time.
func cleanRemoved() {
	found, _ := filepath.Glob(filepath.Join(os.TempDir(), removedPrefix+"*.exe"))
	for _, p := range found {
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			_ = os.Remove(p)
		}
	}
}

// removeInstall moves the program at exe out of its folder (a running
// program can be renamed on its volume, #35) and deletes the folder. When
// the temp folder is on another volume the move fails and nothing is
// changed; when the folder cannot be deleted the program is put back, so
// the uninstall entry still finds it (#88 review). Neither move replaces a
// file: one that came to the install path meanwhile stays, and the program
// stays in the temp folder with an error that says so. A folder holding
// the agent's own folder, or held by it, is never deleted.
func removeInstall(exe, dir string) error {
	folder := filepath.Dir(exe)
	if overlap(dir, folder) {
		return errAgentDirInInstall(dir)
	}
	gone := filepath.Join(os.TempDir(), fmt.Sprintf("%s%d.exe", removedPrefix, time.Now().UnixNano()))
	if err := moveAside(exe, gone); err != nil {
		return err
	}
	if err := removeFolder(folder); err != nil {
		os.MkdirAll(folder, 0o755)
		if e := moveAside(gone, exe); e != nil {
			return errors.Join(err, fail("the program was left at %s", "프로그램은 %s에 남았습니다", gone), e)
		}
		return err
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
// no terminal, in their language; false when there is a terminal to print
// it.
func clickFailed(err error) bool {
	if early.Launch != early.LaunchClick && early.Launch != early.LaunchShortcut {
		return false
	}
	ui := clickUI{lang: uiLang()}
	ui.say(tray.SayFailed, true, errText(ui.lang, err))
	return true
}
