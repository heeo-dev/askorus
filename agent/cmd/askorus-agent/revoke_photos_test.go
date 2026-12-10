package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/api"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/made"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/uploads"
)

var (
	testJPEG = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{1}, 60)...)
	testPNG  = append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 13, 'I', 'H', 'D', 'R', 0, 0, 4, 0, 0, 0, 3, 0}, bytes.Repeat([]byte{1}, 100)...)
)

// photoRig is a running agent's device file and photo stores, with one
// photo sent by each phone and one picture made for it.
type photoRig struct {
	dir    string
	store  *devices.Store
	forget api.Forget
	phones map[string]devices.Device
	sent   map[string]string // phone name -> its photo's id
	made   map[string]string // phone name -> its made picture's id
}

func newPhotoRig(t *testing.T, names ...string) *photoRig {
	t.Helper()
	dir := t.TempDir()
	store, err := devices.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	photos, err := uploads.Open(filepath.Join(t.TempDir(), "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(photos.Close)
	copies, err := made.Open(filepath.Join(t.TempDir(), "made"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(copies.Close)
	r := &photoRig{dir: dir, store: store, forget: api.Forget{Devices: store, Uploads: photos, Made: copies, Logger: quietLogger()},
		phones: map[string]devices.Device{}, sent: map[string]string{}, made: map[string]string{}}
	for _, n := range names {
		_, d, err := store.Add(n)
		if err != nil {
			t.Fatal(err)
		}
		r.phones[n] = d
		up, err := photos.Put(d.ID, bytes.NewReader(testJPEG))
		if err != nil {
			t.Fatal(err)
		}
		r.sent[n] = up.ID
		p := filepath.Join(t.TempDir(), "ig.png")
		if err := os.WriteFile(p, testPNG, 0o600); err != nil {
			t.Fatal(err)
		}
		pic, err := copies.Put(d.ID, "run-"+n, core.MadeFile{Path: p, Type: core.SniffImage(testPNG), Data: testPNG})
		if err != nil {
			t.Fatal(err)
		}
		r.made[n] = pic.ID
	}
	return r
}

// has reports whether phone n's sent photo and made picture are still on the PC.
func (r *photoRig) has(n string) (sent, madeOne bool) {
	id := r.phones[n].ID
	if _, release, err := r.forget.Uploads.Hold(id, []string{r.sent[n]}); err == nil {
		release()
		sent = true
	}
	_, _, err := r.forget.Made.Get(id, "run-"+n, r.made[n])
	return sent, err == nil
}

func (r *photoRig) wantGone(t *testing.T, n string) {
	t.Helper()
	if _, ok := r.store.Get(r.phones[n].ID); ok {
		t.Errorf("%s is still paired", n)
	}
	if s, m := r.has(n); s || m {
		t.Errorf("%s's photos stay on the PC: sent %v, made %v", n, s, m)
	}
}

func (r *photoRig) wantKept(t *testing.T, n string) {
	t.Helper()
	if _, ok := r.store.Get(r.phones[n].ID); !ok {
		t.Errorf("%s was disconnected too", n)
	}
	if s, m := r.has(n); !s || !m {
		t.Errorf("%s's photos went with another phone: sent %v, made %v", n, s, m)
	}
}

func (r *photoRig) snapshot() tray.Snapshot {
	s := tray.Snapshot{Lang: tray.LangEn, Now: time.Now()}
	list, _ := r.store.List()
	for _, d := range list {
		s.Devices = append(s.Devices, tray.Device{ID: d.ID, Name: d.Name})
	}
	return s
}

// R-261 (#87): a phone disconnected on the PC took only its record: the
// photos it had sent and the pictures made for it stayed on the PC. Each
// PC side now disconnects as the phone does, record and photos, and leaves
// the other phones' photos alone.
func TestR261TrayMenuRevokeDeletesThePhonesPhotos(t *testing.T) {
	r := newPhotoRig(t, "phone a", "phone b")
	var req *tray.Request
	for _, it := range tray.Menu(r.snapshot()) {
		for _, c := range it.Children {
			if c.Request != nil && c.Request.Do == tray.DoRevoke && c.Request.Arg == r.phones["phone a"].ID {
				req = c.Request
			}
		}
	}
	if req == nil {
		t.Fatal("the icon's menu has no disconnect for phone a")
	}
	d := &trayDeps{logger: quietLogger(), store: r.store, forget: r.forget}
	do, got := actRig(t, d.actions())
	do(*req)
	if ms := got(); len(ms) != 0 {
		t.Fatalf("revoke told %+v", ms)
	}
	r.wantGone(t, "phone a")
	r.wantKept(t, "phone b")
}

func TestR261HelperWindowRevokeDeletesThePhonesPhotos(t *testing.T) {
	r := newPhotoRig(t, "phone a", "phone b")
	var req *tray.Request
	for _, hd := range tray.Helper(r.snapshot()).Devices {
		if hd.Name == "phone b" {
			req = hd.Button.Request
		}
	}
	if req == nil || req.Do != tray.DoRevoke {
		t.Fatalf("the setup window has no disconnect for phone b: %+v", req)
	}
	d := &trayDeps{logger: quietLogger(), store: r.store, forget: r.forget}
	do, got := actRig(t, d.actions())
	do(*req)
	if ms := got(); len(ms) != 0 {
		t.Fatalf("revoke told %+v", ms)
	}
	r.wantGone(t, "phone b")
	r.wantKept(t, "phone a")
}

func TestR261CommandRevokeDeletesThePhonesPhotos(t *testing.T) {
	r := newPhotoRig(t, "phone a", "phone b")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { watchRevoked(ctx, r.store, r.forget, 10*time.Millisecond); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	time.Sleep(30 * time.Millisecond) // the watch has read the devices

	// `devices revoke` is another process: it opens the device file itself
	// and has no photos of its own.
	var out bytes.Buffer
	if err := devicesCmd(r.dir, []string{"revoke", "phone a"}, &out); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if s, m := r.has("phone a"); !s && !m {
			break
		}
	}
	r.wantGone(t, "phone a")
	r.wantKept(t, "phone b")
}

// A revoke of no such device deletes nobody's photos.
func TestR261UnknownDeviceKeepsEveryPhoto(t *testing.T) {
	r := newPhotoRig(t, "phone a")
	d := &trayDeps{logger: quietLogger(), store: r.store, forget: r.forget}
	if err := d.actions().revoke("nope"); err == nil {
		t.Fatal("an unknown device was revoked")
	}
	if _, err := r.forget.Revoke("nope"); err == nil {
		t.Fatal("an unknown device was revoked")
	}
	r.wantKept(t, "phone a")
}
