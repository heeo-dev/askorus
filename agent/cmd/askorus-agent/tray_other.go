//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"syscall"

	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// The taskbar icon is for Windows only (part 29): macOS and Linux keep the
// terminal.

func traySupported() bool { return false }

func trayPossible() bool { return false }

func trayProcAttr() *syscall.SysProcAttr { return nil }

func uiLang() string {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if s := os.Getenv(v); s != "" {
			return tray.PickLang(s)
		}
	}
	return tray.LangEn
}

func trayAutostart(bool) error { return errors.New("the taskbar icon is for Windows only") }

func trayAutostartOn() bool { return false }

func trayWindow() int { return trayExitNoScreen }

func watchShowSetup(context.Context, int, func()) error { return nil }

func signalShowSetup(string, int) error { return errNoShowSetup }
