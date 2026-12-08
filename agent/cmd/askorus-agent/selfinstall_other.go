//go:build !windows

package main

import "os"

// The agent installs itself from Explorer on Windows only (part 29):
// macOS and Linux keep the install script.

func clickCmd(string) error { return nil }

func uninstallUICmd(string) error {
	return fail("uninstall-ui is for Windows; use: askorus-agent uninstall", "uninstall-ui는 Windows용입니다. askorus-agent uninstall을 쓰세요")
}

func shellSyncCmd() error { return nil }

func shellSyncLater(interface{ Warn(string, ...any) }) {}

func uninstallShell() error { return nil }

func startFromClick(string, int) bool { return false }

func clickFailed(error) bool { return false }

// autostartRemoveOwn is autostartRemove: the launch agent and the systemd
// unit are the agent's own files.
func autostartRemoveOwn() error { return autostartRemove() }

// reparsePoint reports whether path is a symbolic link.
func reparsePoint(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}
