package api

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/uploads"
)

func TestForgetSelf(t *testing.T) {
	e := newEnv(t, fakeAdapter{}, nil)
	other := e.addDevice(t, "tablet")

	if w := e.do("DELETE", "/v1/devices/self", nil); w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/v1/info", nil); w.Code != 401 {
		t.Errorf("token still works after unpairing: %d", w.Code)
	}
	// Only the caller is removed.
	if w := e.do("GET", "/v1/info", map[string]string{"Authorization": "Bearer " + other}); w.Code != 200 {
		t.Errorf("other device: status %d", w.Code)
	}
	list, _ := e.store.List()
	if len(list) != 1 || list[0].Name != "tablet" {
		t.Errorf("devices = %+v", list)
	}
}

func TestForgetSelfNeedsToken(t *testing.T) {
	e := newEnv(t, fakeAdapter{}, nil)
	if w := e.do("DELETE", "/v1/devices/self", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Errorf("status %d", w.Code)
	}
	if list, _ := e.store.List(); len(list) != 1 {
		t.Errorf("a request without a token removed a device: %+v", list)
	}
}

// R-261 (#87): the disconnect every side uses. A photo that cannot be
// deleted does not keep the device paired; the log counts it and names no
// folder, and the other devices' photos stay.
func TestForgetRevokesEvenWhenAPhotoCannotBeDeleted(t *testing.T) {
	store, err := devices.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, a, _ := store.Add("phone a")
	_, b, _ := store.Add("phone b")
	photos, err := uploads.Open(filepath.Join(t.TempDir(), "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(photos.Close)
	upA, _ := photos.Put(a.ID, bytes.NewReader(testJPEG))
	upB, _ := photos.Put(b.ID, bytes.NewReader(testJPEG))
	// phone a's photo turns into a folder with a file in it: it cannot be
	// deleted, on any system.
	var stuck string
	entries, _ := os.ReadDir(photos.Dir())
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), upA.ID) {
			stuck = filepath.Join(photos.Dir(), en.Name())
		}
	}
	if stuck == "" {
		t.Fatal("phone a's photo is not in the folder")
	}
	if err := os.Remove(stuck); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stuck, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	f := Forget{Devices: store, Uploads: photos, Logger: slog.New(slog.NewJSONHandler(&logs, nil))} // no made pictures: nil is fine
	if _, err := f.Revoke(a.ID); err != nil {
		t.Fatalf("revoke failed with a stuck photo: %v", err)
	}
	if _, ok := store.Get(a.ID); ok {
		t.Error("the device stays paired")
	}
	if !strings.Contains(logs.String(), `"left":1`) || strings.Contains(logs.String(), photos.Dir()) || strings.Contains(logs.String(), strings.ReplaceAll(photos.Dir(), `\`, `\\`)) {
		t.Errorf("the log should count the photo left and name no folder: %s", logs.String())
	}
	if _, release, err := photos.Hold(b.ID, []string{upB.ID}); err != nil {
		t.Error("another device's photo went")
	} else {
		release()
	}
	// A device whose photos are gone already, or a missing folder: no error, no log.
	logs.Reset()
	os.RemoveAll(photos.Dir())
	if _, err := f.Revoke(b.ID); err != nil {
		t.Fatal(err)
	}
	if logs.Len() != 0 {
		t.Errorf("a missing folder was logged: %s", logs.String())
	}
}
