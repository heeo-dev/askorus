//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

// The agent installs itself from Explorer on Windows only (part 29):
// macOS and Linux keep the install script.

func clickCmd(string) error { return nil }

func uninstallUICmd(string) error {
	return fail("uninstall-ui is for Windows; use: askorus-agent uninstall", "uninstall-ui는 Windows용입니다. askorus-agent uninstall을 쓰세요")
}

func shellSyncCmd(string) error { return nil }

func shellSyncLater(interface{ Warn(string, ...any) }) {}

func uninstallShell() error { return nil }

func startFromClick(string, int) bool { return false }

// cleanRemoved: only Windows' uninstall leaves its program in the temp folder.
func cleanRemoved() {}

func clickFailed(error) bool { return false }

// autostartRemoveOwn is autostartRemove: the launch agent and the systemd
// unit are the agent's own files.
func autostartRemoveOwn() error { return autostartRemove() }

// reparsePoint reports whether path is a symbolic link.
func reparsePoint(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// finalPath is path with every link on the way followed.
func finalPath(path string) (string, error) { return filepath.EvalSymlinks(path) }

// longPath is p: short names are Windows'.
func longPath(p string) string { return p }

// changeLockDir is the folder of the lock every change to this program's
// install takes: the agent folder (the install folder's lock is Windows').
func changeLockDir(dir string) (string, error) { return dir, nil }

// shellSyncHeld writes the Start menu shortcut and the uninstall entry:
// Windows only.
func shellSyncHeld() error { return nil }

// shellAfterRollback removes the shortcut and the entry an update wrote:
// Windows only.
func shellAfterRollback(string, string) error { return nil }
