package main

import (
	"bytes"
	"testing"

	"golang.org/x/sys/windows"
)

// go build links the .syso of this package into the Windows program, and
// go test into the test program, so the test program finds the manifest
// and the icon in itself as Windows does in askorus-agent.exe.
func TestResourcesInTheProgram(t *testing.T) {
	var self windows.Handle // 0: the program of this process
	m, err := windows.FindResource(self, windows.ResourceID(1), windows.RT_MANIFEST)
	if err != nil {
		t.Fatalf("no manifest in the program: %v", err)
	}
	got, err := windows.LoadResourceData(self, m)
	if err != nil {
		t.Fatal(err)
	}
	if want := readWinres(t, "askorus-agent.manifest"); !bytes.Equal(got, want) {
		t.Error("the manifest in the program is not agent/winres/askorus-agent.manifest")
	}
	g, err := windows.FindResource(self, windows.ResourceID(1), windows.RT_GROUP_ICON)
	if err != nil {
		t.Fatalf("no icon in the program: %v", err)
	}
	dir, err := windows.LoadResourceData(self, g)
	if err != nil {
		t.Fatal(err)
	}
	// GRPICONDIR: reserved, type 1, count, then 14-byte entries.
	if len(dir) < 6 || dir[2] != 1 || int(dir[4]) != len(icoImages(t, readWinres(t, "askorus-agent.ico"))) {
		t.Errorf("the icon group in the program has %d images", dir[4])
	}
}
