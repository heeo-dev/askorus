//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/heeo-dev/askorus/agent/internal/logx"
	"github.com/heeo-dev/askorus/agent/internal/winshell"
)

// The background agent is controlled through a named event in this logon
// session, one per agent port: `shutdown` sets it and `serve` stops
// cleanly when it fires.
const stopEventPrefix = `Local\AskorusAgentStop-`

// listenStop returns a channel closed when someone asks the agent to stop.
func listenStop(port int) <-chan struct{} {
	ch := make(chan struct{})
	name, _ := windows.UTF16PtrFromString(stopEventPrefix + strconv.Itoa(port))
	h, err := windows.CreateEvent(nil, 1, 0, name) // manual reset, not set
	if err != nil {
		return ch
	}
	windows.ResetEvent(h) // a stale signal from an earlier stop must not end this run
	go func() {
		windows.WaitForSingleObject(h, windows.INFINITE)
		close(ch)
	}()
	return ch
}

// agentOnPort reports whether an agent of this logon session serves the
// port: its stop event is there (a serve makes it, and it goes when that
// process ends). A port that answers without it belongs to another program
// (#37: setup must not pass that one to the tailnet).
func agentOnPort(port int) bool {
	name, _ := windows.UTF16PtrFromString(stopEventPrefix + strconv.Itoa(port))
	h, err := windows.OpenEvent(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// signalStop asks a running agent to stop.
func signalStop(port int) error {
	name, _ := windows.UTF16PtrFromString(stopEventPrefix + strconv.Itoa(port))
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return errors.New("no running agent")
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h)
}

const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
)

// startDetached starts exe with args without a window, outliving this
// process. Its console output goes to logFile, which first rolls over when
// it is past consoleMax (R-87), and it is told it runs detached.
func startDetached(exe string, args []string, dir, logFile string) (int, error) {
	_ = logx.RollOver(logFile, consoleMax)
	out, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), detachedEnv+"=1")
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = detachedAttr()
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	cmd.Process.Release()
	return pid, nil
}

// detachedAttr starts a program with no console window of its own, in its
// own process group (so a Ctrl+C in the terminal that ran start does not
// reach it). It does not ask for a hidden window (HideWindow): with no
// console there is no window to hide, and the flag also makes the
// program's first ShowWindow do nothing: a window the agent shows itself
// would not appear the first time (seen in the #59 probe).
func detachedAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: createNoWindow | createNewProcessGroup}
}

// Autostart at logon for this user only, with normal rights: the Run key
// under HKCU needs no administrator and starts nothing elevated (N3).
const (
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "Askorus Agent"
)

func autostartCommand(exe string) string {
	return `"` + exe + `" start`
}

// hkcu is the HKCU key path for path. A real run uses this user's keys. A
// test run (no Tailscale node) uses the test key of ASKORUS_TEST_REG_ROOT
// when its build takes test places (selfTest); without one it may read
// this user's keys but never write them (#88 review).
func hkcu(path string, write bool) (string, error) {
	if os.Getenv(noNodeEnv) != "1" {
		return path, nil
	}
	if root := os.Getenv(testRegEnv); root != "" && selfTest() {
		return winshell.Places{RegPrefix: root}.Key(path)
	}
	if write {
		return "", errors.New("a test run does not write this user's registry")
	}
	return path, nil
}

func autostartSet(exe string) error {
	key, err := hkcu(runKey, true)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValueName, autostartCommand(exe))
}

func autostartRemove() error {
	key, err := hkcu(runKey, true)
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) && key != runKey {
		return nil // a test key with no Run value yet
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(runValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// autostartGet returns the registered command, or "" (none, or it could
// not be read): for what is shown, never for what is changed.
func autostartGet() string {
	v, _, _ := autostartRead()
	return v
}

// autostartRead reads the Run value: there is false only when it is
// surely not there, and a value that cannot be read is an error, so it is
// never taken for none and replaced (#88 review). A value that is not text
// is there and is not the agent's command.
var autostartRead = func() (v string, there bool, err error) {
	key, err := hkcu(runKey, false)
	if err != nil {
		return "", false, err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	v, _, err = k.GetStringValue(runValueName)
	switch {
	case errors.Is(err, registry.ErrNotExist):
		return "", false, nil
	case errors.Is(err, registry.ErrUnexpectedType):
		return "", true, nil
	case err != nil:
		return "", false, err
	}
	return v, true, nil
}

// runValueFor reports whether the Run value v starts exe: the agent's own
// value is `"<exe>" start` (autostartCommand).
func runValueFor(v, exe string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(v), `"`)
	if !ok {
		return false
	}
	p, args, ok := strings.Cut(rest, `"`)
	return ok && strings.TrimSpace(args) == "start" && sameFile(p, exe)
}

// errAutostartOther: the Run value starts another program, so it is left.
var errAutostartOther = fail("start at sign-in starts another program; it was left as it is",
	"로그인할 때 켜기가 다른 프로그램을 켜고 있어 그대로 두었습니다")

// autostartSetOwn sets the Run value to exe unless it starts another
// program (the self-install, #88 review).
func autostartSetOwn(exe string) error {
	v, there, err := autostartRead()
	if err != nil {
		return err
	}
	if there && !runValueFor(v, exe) {
		return errAutostartOther
	}
	return autostartSet(exe)
}

// autostartRemoveOwn removes the Run value only when it starts this
// program (uninstall, #88 review); a value that cannot be read is left
// and said.
func autostartRemoveOwn() error {
	exe, err := ownExe()
	if err != nil {
		return err
	}
	v, there, err := autostartRead()
	if err != nil {
		return err
	}
	if !there || !runValueFor(v, exe) {
		return nil
	}
	return autostartRemove()
}

// longPath is p with its short (8.3) names spelled out; p when that fails.
func longPath(p string) string {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return p
	}
	return windows.UTF16ToString(buf[:n])
}

// sameFile reports whether a and b name the same file path, short names
// spelled out.
func sameFile(a, b string) bool {
	return samePlace(a, b) || samePlace(longPath(a), longPath(b))
}

// This user's PATH lives in HKCU\Environment. Its value type is kept
// (REG_EXPAND_SZ when new), and running programs such as Explorer are told
// so that terminals opened afterwards see the change.
const (
	envKey       = `Environment`
	envValueName = "Path"
)

func expandEnv(s string) string {
	if v, err := registry.ExpandString(s); err == nil {
		return v
	}
	return s
}

func userPath() (string, uint32, error) {
	key, err := hkcu(envKey, false)
	if err != nil {
		return "", 0, err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) && key != envKey {
		return "", registry.EXPAND_SZ, nil // a test key with no PATH yet
	}
	if err != nil {
		return "", 0, err
	}
	defer k.Close()
	v, typ, err := k.GetStringValue(envValueName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}
	return v, typ, err
}

func setUserPath(v string, typ uint32) error {
	key, err := hkcu(envKey, true)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if typ == registry.SZ {
		err = k.SetStringValue(envValueName, v)
	} else {
		err = k.SetExpandStringValue(envValueName, v)
	}
	if err != nil {
		return err
	}
	if key != envKey {
		return nil // a test key: nothing to tell the running programs
	}
	const hwndBroadcast, wmSettingChange, smtoAbortIfHung = 0xffff, 0x001A, 0x0002
	name, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(name)), smtoAbortIfHung, 5000, uintptr(unsafe.Pointer(&res)))
	return nil
}

func userPathHas(dir string) bool {
	v, _, err := userPath()
	return err == nil && pathListHas(v, dir, expandEnv)
}

func userPathAdd(dir string) (bool, error) {
	v, typ, err := userPath()
	if err != nil {
		return false, err
	}
	nv, changed := pathListWith(v, dir, expandEnv)
	if !changed {
		return false, nil
	}
	return true, setUserPath(nv, typ)
}

func userPathRemove(dir string) (bool, error) {
	v, typ, err := userPath()
	if err != nil {
		return false, err
	}
	nv, changed := pathListWithout(v, dir, expandEnv)
	if !changed {
		return false, nil
	}
	return true, setUserPath(nv, typ)
}

// keepAwake asks Windows not to sleep while on is true (design: 절전).
func keepAwake(on bool) {
	const esContinuous, esSystemRequired = 0x80000000, 0x00000001
	flags := uint32(esContinuous)
	if on {
		flags |= esSystemRequired
	}
	windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState").Call(uintptr(flags))
}

var hexRe = regexp.MustCompile(`0x[0-9a-fA-F]+`)

// sleepAfterAC returns how many seconds of idle put the PC to sleep on AC
// power (0 = never), or -1 when unknown. powercfg prints the range first
// and the current AC and DC values last, in any display language.
func sleepAfterAC() int {
	out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "powercfg.exe"), "/q", "SCHEME_CURRENT", "SUB_SLEEP", "STANDBYIDLE").Output()
	if err != nil {
		return -1
	}
	vals := hexRe.FindAllString(string(out), -1)
	if len(vals) < 2 {
		return -1
	}
	n, err := strconv.ParseInt(vals[len(vals)-2][2:], 16, 64)
	if err != nil {
		return -1
	}
	return int(n)
}

func controlSupported() bool { return true }

// exeName is how the agent's program file is called in what the agent
// says, and installFolderHint the folder the install script uses.
const (
	exeName           = "askorus-agent.exe"
	installFolderHint = `%LOCALAPPDATA%\Programs\Askorus`
)

// processRunning reports whether pid is still running.
func processRunning(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}
