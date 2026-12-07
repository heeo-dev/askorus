//go:build windows

package main

import "testing"

// The agent that start runs in the background gets no console window and
// its own process group, and no hidden-window flag: that flag makes the
// first ShowWindow of the program do nothing (#59 probe, R-200).
func TestDetachedAttr(t *testing.T) {
	a := detachedAttr()
	if a.HideWindow {
		t.Error("HideWindow is set")
	}
	if a.CreationFlags&createNoWindow == 0 || a.CreationFlags&createNewProcessGroup == 0 {
		t.Errorf("flags %#x", a.CreationFlags)
	}
}
