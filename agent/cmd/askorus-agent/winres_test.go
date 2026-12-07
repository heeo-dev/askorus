package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The Windows resources (#59, decision Q): agent/winres is the source,
// scripts/make-winres.ps1 makes the .syso files next to this file, and
// both are committed. These tests run on every OS.

const winresDir = "../../winres"

func readWinres(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(winresDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The manifest asks for what the agent's windows need and nothing more: no
// administrator (the agent runs with the user's rights, and an elevated
// agent clashes with the services that run as administrator), common
// controls 6 and per-monitor DPI for the helper window, and not yet the
// detached console policy (decision U: after a test on Windows 11).
func TestManifest(t *testing.T) {
	m := readWinres(t, "askorus-agent.manifest")
	d := xml.NewDecoder(bytes.NewReader(m))
	for {
		if _, err := d.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("the manifest is not XML: %v", err)
		}
	}
	s := string(m)
	for _, want := range []string{
		`<requestedExecutionLevel level="asInvoker" uiAccess="false"/>`,
		`name="Microsoft.Windows.Common-Controls" version="6.0.0.0"`,
		`>PerMonitorV2, PerMonitor</dpiAwareness>`,
		`>true/pm</dpiAware>`,
		`<supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the manifest lacks %s", want)
		}
	}
	for _, not := range []string{"requireAdministrator", "highestAvailable", "autoElevate", `uiAccess="true"`, "consoleAllocationPolicy"} {
		if strings.Contains(s, not) {
			t.Errorf("the manifest has %s", not)
		}
	}
}

// icoImages is the images of an .ico, by size (256 is written as 0).
func icoImages(t *testing.T, ico []byte) map[int][]byte {
	t.Helper()
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:]) != 0 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		t.Fatal("not an icon file")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	out := map[int][]byte{}
	for i := range n {
		e := ico[6+16*i:]
		side := int(e[0])
		if side == 0 {
			side = 256
		}
		if bits := binary.LittleEndian.Uint16(e[6:]); bits != 32 {
			t.Errorf("the %d px image has %d bits", side, bits)
		}
		size := int(binary.LittleEndian.Uint32(e[8:]))
		at := int(binary.LittleEndian.Uint32(e[12:]))
		if at+size > len(ico) {
			t.Fatalf("the %d px image is past the end", side)
		}
		out[side] = ico[at : at+size]
	}
	return out
}

func TestIcon(t *testing.T) {
	images := icoImages(t, readWinres(t, "askorus-agent.ico"))
	for _, side := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
		if len(images[side]) == 0 {
			t.Errorf("no %d px image", side)
		}
	}
}

// winres.json names only files in agent/winres, the icon and manifest
// with ID 1 (the icon Explorer shows is the first one).
func TestWinresJSON(t *testing.T) {
	var j map[string]map[string]map[string]string
	if err := json.Unmarshal(readWinres(t, "winres.json"), &j); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"RT_GROUP_ICON": "askorus-agent.ico", "RT_MANIFEST": "askorus-agent.manifest"}
	if len(j) != len(want) {
		t.Fatalf("resource types %v", j)
	}
	for typ, file := range want {
		names := j[typ]
		if len(names) != 1 || len(names["#1"]) != 1 {
			t.Fatalf("%s: %v", typ, names)
		}
		for _, f := range names["#1"] {
			if f != file {
				t.Errorf("%s is %q, want %q", typ, f, file)
			}
		}
	}
}

// The committed .syso files are what agent/winres makes now: each carries
// the manifest and every image of the icon as they are in agent/winres,
// for its own CPU, and no path of the PC that made it. If this fails, run
// scripts\make-winres.ps1 and commit the .syso files.
func TestSysoUpToDate(t *testing.T) {
	manifest := readWinres(t, "askorus-agent.manifest")
	images := icoImages(t, readWinres(t, "askorus-agent.ico"))
	paths := regexp.MustCompile(`(?i)[a-z]:\\|\\\\|/home/|/users/|/tmp/`)
	for arch, machine := range map[string]uint16{"amd64": 0x8664, "arm64": 0xaa64} {
		name := "rsrc_windows_" + arch + ".syso"
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("%v (run scripts\\make-winres.ps1)", err)
		}
		if len(b) < 2 || binary.LittleEndian.Uint16(b) != machine {
			t.Errorf("%s is not an object for %s", name, arch)
		}
		if !bytes.Contains(b, manifest) {
			t.Errorf("%s does not carry agent/winres/askorus-agent.manifest as it is now (run scripts\\make-winres.ps1)", name)
		}
		for side, img := range images {
			if !bytes.Contains(b, img) {
				t.Errorf("%s does not carry the %d px image of agent/winres/askorus-agent.ico as it is now (run scripts\\make-winres.ps1)", name, side)
			}
		}
		// The rest (object headers, symbols, resource directory) is where
		// a path would go; the images are left out, as their bytes are
		// random to this search.
		rest := bytes.ReplaceAll(b, manifest, nil)
		for _, img := range images {
			rest = bytes.ReplaceAll(rest, img, nil)
		}
		utf16 := strings.Map(func(r rune) rune {
			if r == 0 {
				return -1
			}
			return r
		}, string(rest))
		if m := paths.FindString(string(rest)); m != "" {
			t.Errorf("%s has a path: %q", name, m)
		}
		if m := paths.FindString(utf16); m != "" {
			t.Errorf("%s has a path in UTF-16: %q", name, m)
		}
	}
}
