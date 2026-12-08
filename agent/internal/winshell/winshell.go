//go:build windows

// Package winshell puts the installed agent into Windows' own places (#59,
// plan part 29, decisions G and M): the Start menu shortcut (a .lnk, made
// through IShellLinkW with golang.org/x/sys only, no cgo) and the entry in
// Settings › Apps (under HKCU, so no administrator). Both roots come from
// Places, so the tests write into a test key and a temp folder only.
package winshell

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Places are where the shortcut and the uninstall entry go.
type Places struct {
	// Programs is the Start menu's Programs folder of this user.
	Programs string
	// RegPrefix is put before every HKCU key path; "" is the real one. The
	// tests give a key of their own (TestPrefix).
	RegPrefix string
}

// TestPrefix is the start every test key must have: a prefix that is not
// under it is refused, so a typo cannot reach the real keys.
const TestPrefix = `Software\Askorus-test\`

// Default is this user's real Start menu and registry.
func Default() (Places, error) {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil {
		return Places{}, err
	}
	return Places{Programs: p}, nil
}

// Key is the HKCU key path for path under p.
func (p Places) Key(path string) (string, error) {
	if p.RegPrefix == "" {
		return path, nil
	}
	if !strings.HasPrefix(p.RegPrefix, TestPrefix) || strings.Contains(p.RegPrefix, "..") {
		return "", fmt.Errorf("the test registry key %q is not under HKCU\\%s", p.RegPrefix, TestPrefix)
	}
	return strings.TrimSuffix(p.RegPrefix, `\`) + `\` + path, nil
}

// LinkName is the shortcut's file name in the Start menu.
const LinkName = "Askorus.lnk"

// LinkPath is where the shortcut goes.
func (p Places) LinkPath() string { return filepath.Join(p.Programs, LinkName) }

// Link is a shortcut.
type Link struct {
	Target, Args, Dir, Description string
	// Minimized starts the target minimized, so the console window of a
	// console program does not come up (11-22 probe: 63 of 63).
	Minimized bool
}

const (
	clsctxInprocServer = 1
	swShowNormal       = 1
	swShowMinNoActive  = 7
	// The IShellLinkW and IPersistFile methods used, by place in their
	// tables.
	slGetPath        = 3
	slGetDescription = 6
	slSetDescription = 7
	slGetWorkingDir  = 8
	slSetWorkingDir  = 9
	slGetArguments   = 10
	slSetArguments   = 11
	slGetShowCmd     = 14
	slSetShowCmd     = 15
	slSetIconLoc     = 17
	slSetPath        = 20
	pfLoad           = 5
	pfSave           = 6
	unkRelease       = 2
)

var (
	clsidShellLink = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW  = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile = windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

	coCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
)

type comObj struct{ vtbl *[32]uintptr }

// call calls method i of o. The callers keep what the arguments point at
// alive until it returns.
//
//go:uintptrescapes
func (o *comObj) call(i int, a ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, a...)...)
	return r
}

func (o *comObj) release() { o.call(unkRelease) }

// withLink runs f with a new shell link and its IPersistFile, on a thread
// with COM.
func withLink(f func(l, pf *comObj) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		// S_FALSE (already on) comes back as nil; RPC_E_CHANGED_MODE is
		// another model already here, which works for an in-process object.
		if !errors.Is(err, windows.Errno(0x80010106)) {
			return err
		}
	} else {
		defer windows.CoUninitialize()
	}
	var l *comObj
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&l))); hr != 0 || l == nil {
		return fmt.Errorf("CoCreateInstance(ShellLink): 0x%x", hr)
	}
	defer l.release()
	var pf *comObj
	if hr := l.call(0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&pf))); hr != 0 || pf == nil {
		return fmt.Errorf("QueryInterface(IPersistFile): 0x%x", hr)
	}
	defer pf.release()
	return f(l, pf)
}

func wide(s string) (*uint16, error) { return windows.UTF16PtrFromString(s) }

// WriteLink makes the shortcut at path (folders made as needed).
func WriteLink(path string, k Link) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return withLink(func(l, pf *comObj) error {
		set := func(method int, s string) error {
			p, err := wide(s)
			if err != nil {
				return err
			}
			if hr := l.call(method, uintptr(unsafe.Pointer(p))); hr != 0 {
				return fmt.Errorf("shell link method %d: 0x%x", method, hr)
			}
			return nil
		}
		for _, s := range []struct {
			m int
			v string
		}{{slSetPath, k.Target}, {slSetArguments, k.Args}, {slSetWorkingDir, k.Dir}, {slSetDescription, k.Description}} {
			if err := set(s.m, s.v); err != nil {
				return err
			}
		}
		icon, err := wide(k.Target)
		if err != nil {
			return err
		}
		l.call(slSetIconLoc, uintptr(unsafe.Pointer(icon)), 0)
		show := uintptr(swShowNormal)
		if k.Minimized {
			show = swShowMinNoActive
		}
		l.call(slSetShowCmd, show)
		p, err := wide(path)
		if err != nil {
			return err
		}
		if hr := pf.call(pfSave, uintptr(unsafe.Pointer(p)), 1); hr != 0 {
			return fmt.Errorf("saving the shortcut: 0x%x", hr)
		}
		return nil
	})
}

// ReadLink reads the shortcut at path.
func ReadLink(path string) (Link, error) {
	var k Link
	if _, err := os.Stat(path); err != nil {
		return k, err
	}
	err := withLink(func(l, pf *comObj) error {
		p, err := wide(path)
		if err != nil {
			return err
		}
		if hr := pf.call(pfLoad, uintptr(unsafe.Pointer(p)), 0); hr != 0 {
			return fmt.Errorf("loading the shortcut: 0x%x", hr)
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		get := func(method int, extra ...uintptr) string {
			for i := range buf {
				buf[i] = 0
			}
			l.call(method, append([]uintptr{uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))}, extra...)...)
			return windows.UTF16ToString(buf)
		}
		k.Target = get(slGetPath, 0, 0)
		k.Args = get(slGetArguments)
		k.Dir = get(slGetWorkingDir)
		k.Description = get(slGetDescription)
		var show int32
		l.call(slGetShowCmd, uintptr(unsafe.Pointer(&show)))
		k.Minimized = show == swShowMinNoActive
		return nil
	})
	return k, err
}

// UninstallKey is the entry's key under HKCU (Settings › Apps).
const UninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Askorus`

// Entry is the uninstall entry.
type Entry struct {
	Name, Version, Publisher, Folder, Icon, Uninstall, URL string
	SizeKB                                                 uint32
}

// WriteEntry writes the uninstall entry.
func (p Places) WriteEntry(e Entry) error {
	key, err := p.Key(UninstallKey)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, v := range map[string]string{
		"DisplayName": e.Name, "DisplayVersion": e.Version, "Publisher": e.Publisher,
		"InstallLocation": e.Folder, "DisplayIcon": e.Icon, "UninstallString": e.Uninstall, "URLInfoAbout": e.URL,
	} {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	for name, v := range map[string]uint32{"NoModify": 1, "NoRepair": 1, "EstimatedSize": e.SizeKB} {
		if err := k.SetDWordValue(name, v); err != nil {
			return err
		}
	}
	return nil
}

// ReadEntry reads the uninstall entry; false when there surely is none. An
// entry that cannot be read is an error, never taken for none (#88
// review); a value of another type reads as empty.
func (p Places) ReadEntry() (Entry, bool, error) {
	key, err := p.Key(UninstallKey)
	if err != nil {
		return Entry{}, false, err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, err
	}
	defer k.Close()
	var failed error
	get := func(name string) string {
		v, _, err := k.GetStringValue(name)
		if err != nil && !errors.Is(err, registry.ErrNotExist) && !errors.Is(err, registry.ErrUnexpectedType) && failed == nil {
			failed = err
		}
		return v
	}
	size, _, _ := k.GetIntegerValue("EstimatedSize")
	e := Entry{Name: get("DisplayName"), Version: get("DisplayVersion"), Publisher: get("Publisher"),
		Folder: get("InstallLocation"), Icon: get("DisplayIcon"), Uninstall: get("UninstallString"), URL: get("URLInfoAbout"),
		SizeKB: uint32(size)}
	if failed != nil {
		return Entry{}, true, failed
	}
	return e, true, nil
}

// RemoveEntry deletes the uninstall entry; none is not an error.
func (p Places) RemoveEntry() error {
	key, err := p.Key(UninstallKey)
	if err != nil {
		return err
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
