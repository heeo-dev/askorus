package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/api"
	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// fakeChild is an icon process the test ends or talks for.
type fakeChild struct {
	pid      int
	sent     chan []byte
	lines    chan []byte
	done     chan struct{}
	noScreen bool
	stopped  atomic.Bool
	once     sync.Once
	// noAck: the icon does not say a balloon was shown (by default it
	// does, as the real one does once Windows took it).
	noAck atomic.Bool
}

func newFakeChild(pid int) *fakeChild {
	return &fakeChild{pid: pid, sent: make(chan []byte, 64), lines: make(chan []byte, 8), done: make(chan struct{})}
}

func (c *fakeChild) Send(line []byte) error {
	select {
	case c.sent <- append([]byte(nil), line...):
	default:
	}
	if m, err := tray.DecodeToIcon(line); err == nil && m.Type == tray.TypeNotify && m.ID != "" && !c.noAck.Load() {
		if b, err := tray.EncodeRequest(tray.Request{Do: tray.DoShown, Arg: m.ID}); err == nil {
			select {
			case c.lines <- bytes.TrimSpace(b):
			default:
			}
		}
	}
	return nil
}
func (c *fakeChild) Lines() <-chan []byte  { return c.lines }
func (c *fakeChild) Done() <-chan struct{} { return c.done }
func (c *fakeChild) PID() int              { return c.pid }
func (c *fakeChild) NoScreen() bool        { return c.noScreen }
func (c *fakeChild) Stop()                 { c.stopped.Store(true); c.die() }
func (c *fakeChild) die()                  { c.once.Do(func() { close(c.done) }) }

// state waits for the next snapshot the child is sent.
func (c *fakeChild) state(t *testing.T) tray.Snapshot {
	t.Helper()
	for {
		select {
		case b := <-c.sent:
			m, err := tray.DecodeToIcon(b)
			if err != nil {
				t.Fatal(err)
			}
			if m.Type == tray.TypeState {
				return *m.State
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no state sent")
		}
	}
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fastTray shortens the host's waits for the test.
func fastTray(t *testing.T) {
	r, tk, rs := trayRetry, trayTick, trayResend
	trayRetry, trayTick, trayResend = 20*time.Millisecond, 10*time.Millisecond, time.Hour
	t.Cleanup(func() { trayRetry, trayTick, trayResend = r, tk, rs })
}

type hostRig struct {
	h       *trayHost
	mu      sync.Mutex
	kids    []*fakeChild
	spawned chan *fakeChild
	wanted  atomic.Bool
	snap    atomic.Value // tray.Snapshot
	acts    chan tray.Request
	cancel  context.CancelFunc
}

func newHostRig(t *testing.T, noScreen bool, setup ...func(*trayHost)) *hostRig {
	t.Helper()
	fastTray(t)
	r := &hostRig{spawned: make(chan *fakeChild, 16), acts: make(chan tray.Request, 8)}
	r.wanted.Store(true)
	// Set up already, so the icon is not told to open its setup window.
	r.snap.Store(tray.Snapshot{Lang: tray.LangEn, SetupDone: true, Update: tray.Update{Current: "1.0.0"}})
	r.h = newTrayHost(t.TempDir(), quietLogger())
	r.h.wanted = r.wanted.Load
	r.h.spawn = func() (trayChild, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		c := newFakeChild(100 + len(r.kids))
		c.noScreen = noScreen
		r.kids = append(r.kids, c)
		r.spawned <- c
		return c, nil
	}
	r.h.snapshot = func() tray.Snapshot { return r.snap.Load().(tray.Snapshot) }
	r.h.act = func(_ *trayHost, q tray.Request) { r.acts <- q }
	for _, f := range setup {
		f(r.h)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go r.h.run(ctx)
	t.Cleanup(func() { cancel(); r.h.wait() })
	return r
}

func (r *hostRig) next(t *testing.T) *fakeChild {
	t.Helper()
	select {
	case c := <-r.spawned:
		return c
	case <-time.After(3 * time.Second):
		t.Fatal("no icon started")
		return nil
	}
}

func (r *hostRig) none(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case c := <-r.spawned:
		t.Fatalf("icon %d started, want none", c.pid)
	case <-time.After(d):
	}
}

func (r *hostRig) stoppedFile() string { return filepath.Join(r.h.dir, trayStoppedFile) }

func TestTrayHostRestartsThenGivesUp(t *testing.T) {
	r := newHostRig(t, false)
	for i := 0; i <= trayDeathsMax; i++ {
		c := r.next(t)
		c.state(t)
		if _, err := os.Stat(r.stoppedFile()); err == nil {
			t.Fatalf("given up after %d ends", i)
		}
		c.die()
	}
	r.none(t, 200*time.Millisecond)
	if _, ok := trayStopped(r.h.dir); !ok {
		t.Fatal("no tray-stopped mark after more than 3 ends")
	}
	// Off and on again: the give-up is forgotten and the icon comes back.
	r.wanted.Store(false)
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(r.stoppedFile()); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("tray-stopped stays while the icon is off")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.wanted.Store(true)
	r.next(t).state(t)
}

func TestTrayHostNoScreen(t *testing.T) {
	r := newHostRig(t, true)
	r.next(t).die()
	r.none(t, 200*time.Millisecond)
	if _, ok := trayStopped(r.h.dir); ok {
		t.Fatal("no screen is not an icon that kept dying")
	}
}

func TestTrayHostStateAndRequests(t *testing.T) {
	r := newHostRig(t, false)
	c := r.next(t)
	if s := c.state(t); s.Update.Current != "1.0.0" {
		t.Fatalf("first state %+v", s)
	}
	// The same snapshot is not sent again on each tick.
	time.Sleep(60 * time.Millisecond)
	select {
	case b := <-c.sent:
		t.Fatalf("sent again with nothing changed: %s", b)
	default:
	}
	// A change is.
	r.snap.Store(tray.Snapshot{Lang: tray.LangEn, Update: tray.Update{Current: "1.0.0", Latest: "1.0.1", Newer: true}})
	if s := c.state(t); s.Update.Latest != "1.0.1" {
		t.Fatalf("changed state %+v", s)
	}
	// A request goes to act; a bad line does not, and the icon stays.
	c.lines <- []byte(`{"do":"nonsense"}` + "\n")
	c.lines <- []byte(`{"do":"update-start","arg":"1.0.1"}` + "\n")
	select {
	case q := <-r.acts:
		if q.Do != tray.DoUpdateStart || q.Arg != "1.0.1" {
			t.Fatalf("act got %+v", q)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request not carried out")
	}
	select {
	case q := <-r.acts:
		t.Fatalf("a refused line reached act: %+v", q)
	case <-time.After(50 * time.Millisecond):
	}
	// The icon's lines end but the process does not: no busy loop, no restart.
	close(c.lines)
	r.none(t, 100*time.Millisecond)
	// The agent ends: the icon is stopped.
	r.cancel()
	r.h.wait()
	if !c.stopped.Load() {
		t.Fatal("the icon was not stopped when the agent ended")
	}
}

// shown counts the show-setup lines the child is sent within d.
func (c *fakeChild) shown(d time.Duration) int {
	n := 0
	deadline := time.After(d)
	for {
		select {
		case b := <-c.sent:
			if m, err := tray.DecodeToIcon(b); err == nil && m.Type == tray.TypeShowSetup {
				n++
			}
		case <-deadline:
			return n
		}
	}
}

// PR-4: before setup is done, the first icon of a run opens the setup
// window once; an icon started again does not open it again.
func TestTrayHostOpensSetupOnce(t *testing.T) {
	r := newHostRig(t, false, func(h *trayHost) {
		h.snapshot = func() tray.Snapshot { return tray.Snapshot{Lang: tray.LangEn} }
	})
	c := r.next(t)
	c.state(t)
	if n := c.shown(200 * time.Millisecond); n != 1 {
		t.Fatalf("show-setup sent %d times to the first icon, want 1", n)
	}
	c.die()
	c2 := r.next(t)
	c2.state(t)
	if n := c2.shown(200 * time.Millisecond); n != 0 {
		t.Fatalf("show-setup sent %d times to a restarted icon", n)
	}
	// Set up: the first icon is not told to open it.
	done := newHostRig(t, false)
	c3 := done.next(t)
	c3.state(t)
	if n := c3.shown(200 * time.Millisecond); n != 0 {
		t.Fatalf("show-setup sent %d times when setup is done", n)
	}
}

// notes are the balloons the child is sent within d.
func (c *fakeChild) notes(d time.Duration) []tray.Notice {
	var got []tray.Notice
	deadline := time.After(d)
	for {
		select {
		case b := <-c.sent:
			if m, err := tray.DecodeToIcon(b); err == nil && m.Type == tray.TypeNotify && m.Notice != nil {
				got = append(got, *m.Notice)
			}
		case <-deadline:
			return got
		}
	}
}

// PR-5: started from Explorer or the Start menu with the setup done, the
// first icon says the agent runs; a restarted icon does not, and an agent
// started from a terminal says nothing.
func TestTrayHostAnnounces(t *testing.T) {
	r := newHostRig(t, false, func(h *trayHost) { h.announce = true })
	c := r.next(t)
	c.state(t)
	want := tray.Note(tray.LangEn, tray.NoteStarted, "")
	if got := c.notes(200 * time.Millisecond); len(got) != 1 || got[0] != want {
		t.Fatalf("first icon: %+v", got)
	}
	c.die()
	c2 := r.next(t)
	c2.state(t)
	if got := c2.notes(200 * time.Millisecond); len(got) != 0 {
		t.Fatalf("restarted icon: %+v", got)
	}
	quiet := newHostRig(t, false)
	c3 := quiet.next(t)
	c3.state(t)
	if got := c3.notes(200 * time.Millisecond); len(got) != 0 {
		t.Fatalf("from a terminal: %+v", got)
	}
	// Not set up yet: the setup window opens instead.
	setup := newHostRig(t, false, func(h *trayHost) {
		h.announce = true
		h.snapshot = func() tray.Snapshot { return tray.Snapshot{Lang: tray.LangEn} }
	})
	c4 := setup.next(t)
	c4.state(t)
	if n := c4.shown(200 * time.Millisecond); n != 1 {
		t.Fatalf("show-setup sent %d times", n)
	}
}

// PR-4: `askorus-agent tray show` sets the event the running agent waits
// on, and the agent opens the setup window (plan part 29).
func TestTrayShowEvent(t *testing.T) {
	dir := t.TempDir()
	// A port of its own, never the agent's that may run on this PC.
	cfg := config.Default()
	cfg.Port = 40000 + os.Getpid()%20000
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	show := func() error { return trayCmd(dir, []string{"show"}, io.Discard) }
	if !traySupported() {
		if err := show(); err == nil {
			t.Fatal("tray show was taken where there is no icon")
		}
		return
	}
	// No agent: it says so.
	if err := show(); err == nil || !errors.Is(signalShowSetup(dir, cfg.Port), errNoShowSetup) {
		t.Fatalf("tray show with no agent: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan struct{}, 4)
	if err := watchShowSetup(ctx, cfg.Port, func() { got <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := show(); err != nil {
			t.Fatalf("tray show %d: %v", i, err)
		}
		select {
		case <-got:
		case <-time.After(3 * time.Second):
			t.Fatalf("show %d did not reach the agent", i)
		}
	}
	// The icon is off: tray show says to turn it on first.
	off := cfg
	f := false
	off.Tray = &f
	if err := config.Save(dir, off); err != nil {
		t.Fatal(err)
	}
	if err := show(); err == nil {
		t.Fatal("tray show was taken with the icon off")
	}
	// The agent ends: the event goes with it.
	cancel()
	deadline := time.Now().Add(3 * time.Second)
	for signalShowSetup(dir, cfg.Port) == nil {
		if time.Now().After(deadline) {
			t.Fatal("the event stays after the agent ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTrayHostOffStopsIcon(t *testing.T) {
	r := newHostRig(t, false)
	c := r.next(t)
	r.wanted.Store(false)
	deadline := time.Now().Add(3 * time.Second)
	for !c.stopped.Load() {
		if time.Now().After(deadline) {
			t.Fatal("tray off did not stop the icon")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.none(t, 100*time.Millisecond)
}

// actRig runs trayWork.act and collects what the icon is told.
func actRig(t *testing.T, w trayWork) (func(tray.Request), func() []tray.ToIcon) {
	t.Helper()
	do, outs := actRigOut(t, w)
	got := func() []tray.ToIcon {
		var ms []tray.ToIcon
		for _, o := range outs() {
			ms = append(ms, o.m)
		}
		return ms
	}
	return do, got
}

// actRigOut is actRig with what is done once the icon showed a balloon.
func actRigOut(t *testing.T, w trayWork) (func(tray.Request), func() []trayOut) {
	t.Helper()
	h := newTrayHost(t.TempDir(), quietLogger())
	h.snapshot = func() tray.Snapshot { return tray.Snapshot{Lang: tray.LangEn} }
	w.logger = quietLogger()
	do := func(q tray.Request) { w.act(h, q) }
	got := func() []trayOut {
		var out []trayOut
		for {
			select {
			case m := <-h.out:
				out = append(out, m)
			default:
				return out
			}
		}
	}
	return do, got
}

func noteText(kind, arg string) string { return tray.Note(tray.LangEn, kind, arg).Text }

func TestTrayWorkUpdate(t *testing.T) {
	var started []string
	why := ""
	found := update.Found{Current: "1.0.0", Latest: "1.0.1", Newer: true}
	var checkErr, startErr error
	w := trayWork{
		updateWhy: func() string { return why },
		check:     func(context.Context) (update.Found, error) { return found, checkErr },
		start:     func(v string) error { started = append(started, v); return startErr },
	}
	do, got := actRig(t, w)
	one := func(name, want string) {
		t.Helper()
		ms := got()
		if want == "" {
			if len(ms) != 0 {
				t.Fatalf("%s: told %+v, want nothing", name, ms)
			}
			return
		}
		if len(ms) != 1 || ms[0].Type != tray.TypeNotify || ms[0].Notice.Text != want {
			t.Fatalf("%s: told %+v, want %q", name, ms, want)
		}
	}
	do(tray.Request{Do: tray.DoUpdateCheck})
	one("newer", noteText(tray.NoteNewer, "1.0.1"))
	found = update.Found{Current: "1.0.1", Latest: "1.0.1"}
	do(tray.Request{Do: tray.DoUpdateCheck})
	one("up to date", noteText(tray.NoteUpToDate, "1.0.1"))
	checkErr = errors.New("offline")
	do(tray.Request{Do: tray.DoUpdateCheck})
	one("check failed", noteText(tray.NoteCheckFailed, ""))
	why = "not_installed"
	do(tray.Request{Do: tray.DoUpdateCheck})
	one("cannot update", noteText(tray.NoteUpdateOff, ""))

	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{api.ErrUpdateRunning, ""},
		{api.ErrUpdateChanged, noteText(tray.NoteUpdateChanged, "")},
		{api.ErrUpdateFailedRecently, noteText(tray.NoteUpdateFailedRecently, "")},
		{api.ErrUpdateOff, noteText(tray.NoteUpdateOff, "")},
		{errors.New("disk full"), noteText(tray.NoteUpdateRefused, "")},
	} {
		startErr = c.err
		do(tray.Request{Do: tray.DoUpdateStart, Arg: "1.0.1"})
		one("start "+tray.NoteFailed+" "+c.want, c.want)
	}
	if len(started) != 6 || started[0] != "1.0.1" {
		t.Fatalf("started %v", started)
	}
}

func TestTrayWorkOthers(t *testing.T) {
	var quit, logout int
	var auto []bool
	link, linkErr := "", error(nil)
	w := trayWork{
		revoke: func(id string) error {
			if id != "dev1" {
				return errNoSuchDevice
			}
			return nil
		},
		loginLink: func(context.Context) (string, error) { return link, linkErr },
		logout:    func() error { logout++; return nil },
		autostart: func(on bool) error {
			auto = append(auto, on)
			if !on {
				return errors.New("no")
			}
			return nil
		},
		quit: func() { quit++ },
	}
	do, got := actRig(t, w)
	do(tray.Request{Do: tray.DoRevoke, Arg: "dev1"})
	if ms := got(); len(ms) != 0 {
		t.Fatalf("revoke told %+v", ms)
	}
	do(tray.Request{Do: tray.DoRevoke, Arg: "nope"})
	if ms := got(); len(ms) != 1 || ms[0].Notice.Text != noteText(tray.NoteFailed, "") {
		t.Fatalf("revoke of an unknown device told %+v", ms)
	}
	link = "https://login.tailscale.com/a/abc"
	do(tray.Request{Do: tray.DoTailscaleLogin})
	if ms := got(); len(ms) != 1 || ms[0].Type != tray.TypeOpenURL || ms[0].URL != link {
		t.Fatalf("login told %+v", ms)
	}
	link = "" // signed in already: nothing to open, nothing to say
	do(tray.Request{Do: tray.DoTailscaleLogin})
	if ms := got(); len(ms) != 0 {
		t.Fatalf("login when signed in told %+v", ms)
	}
	linkErr = context.DeadlineExceeded
	do(tray.Request{Do: tray.DoTailscaleLogin})
	if ms := got(); len(ms) != 1 || ms[0].Notice.Text != noteText(tray.NoteNoLoginLink, "") {
		t.Fatalf("login without a link told %+v", ms)
	}
	do(tray.Request{Do: tray.DoTailscaleLogout})
	do(tray.Request{Do: tray.DoAutostart, Arg: "on"})
	do(tray.Request{Do: tray.DoAutostart, Arg: "off"})
	if ms := got(); len(ms) != 1 || ms[0].Notice.Text != noteText(tray.NoteAutostartFailed, "") {
		t.Fatalf("autostart told %+v", ms)
	}
	if logout != 1 || len(auto) != 2 || !auto[0] || auto[1] {
		t.Fatalf("logout %d autostart %v", logout, auto)
	}
	// ai-login (R-241): started, open already or signed in meanwhile say
	// nothing; another failure says the window did not open.
	for _, c := range []struct {
		err  error
		told bool
	}{{nil, false}, {errAILoginOpen, false}, {errAISignedIn, false}, {errAINoLogin, true}, {errors.New("no"), true}} {
		var asked []string
		w.aiLogin = func(id string) error { asked = append(asked, id); return c.err }
		do2, got2 := actRig(t, w)
		do2(tray.Request{Do: tray.DoAILogin, Arg: "codex"})
		ms := got2()
		if !slices.Equal(asked, []string{"codex"}) || (len(ms) == 1) != c.told || (c.told && ms[0].Notice.Text != noteText(tray.NoteAILoginFailed, "")) || quit != 0 {
			t.Fatalf("ai-login %v: asked %v, told %+v", c.err, asked, ms)
		}
	}
	do(tray.Request{Do: tray.DoQuit})
	if quit != 1 {
		t.Fatal("quit not carried out")
	}
}

func TestTrayAI(t *testing.T) {
	cases := []struct {
		in   core.AdapterInfo
		want string
	}{
		{core.AdapterInfo{Agent: "claude", Available: true}, tray.AIReady},
		{core.AdapterInfo{Agent: "claude"}, tray.AIMissing},
		{core.AdapterInfo{Agent: "codex", Available: true, Notices: []string{"codex_signed_out"}}, tray.AISignedOut},
		{core.AdapterInfo{Agent: "claude", Available: true, Notices: []string{"claude_login_expiring"}}, tray.AIExpiring},
		{core.AdapterInfo{Agent: "claude", Available: true, Notices: []string{"claude_login_expiring", "claude_signed_out"}}, tray.AISignedOut},
	}
	for _, c := range cases {
		if got := trayAI(c.in); got.State != c.want || got.ID != c.in.Agent || got.Name == "" {
			t.Errorf("trayAI(%+v) = %+v, want state %s", c.in, got, c.want)
		}
	}
	if got := trayAI(core.AdapterInfo{Agent: "someone-else", Available: true}); got.ID != "" {
		t.Errorf("an AI the icon does not know: %+v", got)
	}
}

func TestTrayCmd(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var b bytes.Buffer
		if err := trayCmd(dir, args, &b); err != nil {
			t.Fatalf("tray %v: %v", args, err)
		}
		return b.String()
	}
	if out := run("status"); !strings.HasPrefix(out, "on\n") {
		t.Fatalf("default status %q", out)
	}
	run("off")
	cfg, _ := config.Load(dir)
	if cfg.TrayOn() {
		t.Fatal("tray off did not stay")
	}
	out := run("status")
	if !strings.HasPrefix(out, "off\n") {
		t.Fatalf("status after off %q", out)
	}
	if traySupported() && !strings.Contains(out, "askorus-agent tray on") {
		t.Fatalf("status of an icon that is off does not say how to turn it on: %q", out)
	}
	if l, ok := trayLine(dir, cfg); ok != traySupported() || (ok && !strings.Contains(l.en, "tray on")) {
		t.Fatalf("check line when off: %v %+v", ok, l)
	}
	run("on")
	cfg, _ = config.Load(dir)
	if !cfg.TrayOn() {
		t.Fatal("tray on did not stay")
	}
	// A give-up mark with no agent running is old: check says nothing.
	_ = os.WriteFile(filepath.Join(dir, trayStoppedFile), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	agentRuns(t, false)
	if l, ok := trayLine(dir, cfg); ok {
		t.Fatalf("check line with no agent running: %+v", l)
	}
	// With the agent running it says so. The Korean line names the minutes
	// first, so its numbers are picked by index (R-205).
	agentRuns(t, true)
	l, ok := trayLine(dir, cfg)
	if ok != traySupported() {
		t.Fatalf("check line with the agent running: %v", ok)
	}
	if ok && (!strings.Contains(l.en, "ended 4 times in 10 minutes") || !strings.Contains(l.ko, "10분 안에 4번 끝나")) {
		t.Fatalf("check line %+v", l)
	}
	if err := trayCmd(dir, []string{"maybe"}, io.Discard); err == nil {
		t.Fatal("tray maybe was taken")
	}
}

func TestTrayHeadless(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "test-tray")
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	code := make(chan int, 1)
	go func() { code <- trayHeadless(folder, inR, outW) }()
	write := func(m tray.ToIcon) {
		t.Helper()
		b, err := tray.EncodeToIcon(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inW.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	waitFile := func(name, want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			b, _ := os.ReadFile(filepath.Join(folder, name))
			if strings.Contains(string(b), want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s has %q, want %q", name, b, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	write(tray.ToIcon{Type: tray.TypeState, State: &tray.Snapshot{Lang: tray.LangEn, Setup: true, Update: tray.Update{Current: "1.2.3"},
		Devices: []tray.Device{{ID: "ab12", Name: "Test phone"}}}})
	waitFile("state.json", `"current": "1.2.3"`)
	waitFile("state.json", `"Quit…"`)
	// The setup window as that state makes it (PR-4).
	waitFile("setup.json", `"name": "Test phone"`)
	waitFile("setup.json", `"arg": "ab12"`)
	write(tray.ToIcon{Type: tray.TypeShowSetup})
	waitFile("shown.txt", "show-setup")
	write(tray.ToIcon{Type: tray.TypeNotify, Notice: &tray.Notice{Title: "t", Text: "hello"}})
	waitFile("notes.txt", "hello")
	// A balloon with an ID is answered once shown, unless noack is there
	// (#89 second review).
	lr := tray.NewLineReader(outR, tray.MaxRequestLine)
	write(tray.ToIcon{Type: tray.TypeNotify, Notice: &tray.Notice{Title: "t", Text: "answered"}, ID: "7"})
	if line, err := lr.Next(); err != nil || string(line) != `{"do":"notice-shown","arg":"7"}` {
		t.Fatalf("answer %q %v", line, err)
	}
	if err := os.WriteFile(filepath.Join(folder, "noack"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	write(tray.ToIcon{Type: tray.TypeNotify, Notice: &tray.Notice{Title: "t", Text: "unanswered"}, ID: "8"})
	waitFile("notes.txt", "unanswered")
	write(tray.ToIcon{Type: tray.TypeOpenURL, URL: "https://login.tailscale.com/a/x"})
	waitFile("urls.txt", "https://login.tailscale.com/a/x")
	// What the test writes to send goes to the agent as it is.
	if err := os.WriteFile(filepath.Join(folder, "send"), []byte(`{"do":"quit"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	line, err := lr.Next()
	if err != nil || string(line) != `{"do":"quit"}` {
		t.Fatalf("sent %q %v", line, err)
	}
	inW.Close()
	select {
	case c := <-code:
		if c != 0 {
			t.Fatalf("exit code %d at the pipe's end", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the headless icon did not end with its pipe")
	}
	waitFile("ended", "")

	// The crash switch.
	if err := os.WriteFile(filepath.Join(folder, "crash"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if c := trayHeadless(folder, strings.NewReader(""), io.Discard); c != trayExitCrash {
		t.Fatalf("crash exit code %d", c)
	}
}

func TestTrayUICmdRefusesOutsideTest(t *testing.T) {
	t.Setenv(noNodeEnv, "")
	if c := trayUICmd([]string{"-headless"}); c != 2 {
		t.Fatalf("tray-ui -headless without the test switch: %d", c)
	}
	if c := trayUICmd([]string{"x", "y"}); c != 2 {
		t.Fatalf("tray-ui with other arguments: %d", c)
	}
}

func TestTrayMayRunInTests(t *testing.T) {
	t.Setenv(noNodeEnv, "1")
	t.Setenv(testTrayEnv, "")
	if trayMayRun() {
		t.Fatal("a test run without the node shows a real icon")
	}
	t.Setenv(testTrayEnv, "headless")
	if !trayMayRun() {
		t.Fatal("the headless icon is not run when asked")
	}
	t.Setenv(noNodeEnv, "")
	if testTrayHeadless() {
		t.Fatal("the headless switch is taken outside a test run")
	}
}

func TestTrayAutostartLeavesTheRunValueOfATestAgent(t *testing.T) {
	// Only the check: the Run value itself is never touched by a test.
	t.Setenv("ASKORUS_AGENT_DIR", t.TempDir())
	if trayAutostartBlocked() == nil {
		t.Fatal("an agent with a folder of its own may change the Run value")
	}
	t.Setenv("ASKORUS_AGENT_DIR", "")
	if err := trayAutostartBlocked(); err != nil {
		t.Fatal(err)
	}
}

// pipeChild is a procChild over pipes in memory: the test plays the icon
// process, which may read or not.
type pipeChild struct {
	c      *procChild
	inR    *io.PipeReader // what the icon reads
	outW   *io.PipeWriter // what the icon writes
	errW   *io.PipeWriter
	killed chan struct{}
	exit   chan int
	kOnce  sync.Once
	eOnce  sync.Once
}

func newPipeChild(t *testing.T, writeLimit, stopWait time.Duration) *pipeChild {
	t.Helper()
	wl, sw := trayWriteLimit, trayStopWait
	trayWriteLimit, trayStopWait = writeLimit, stopWait
	t.Cleanup(func() { trayWriteLimit, trayStopWait = wl, sw })
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	p := &pipeChild{inR: inR, outW: outW, errW: errW, killed: make(chan struct{}), exit: make(chan int, 1)}
	kill := func() { p.kOnce.Do(func() { close(p.killed); p.end(1) }) }
	p.c = newProcChild(42, inW, outR, errR, kill, func() int { return <-p.exit }, quietLogger())
	t.Cleanup(func() { p.end(0) })
	return p
}

// end is the process's end: its pipes close.
func (p *pipeChild) end(code int) {
	p.eOnce.Do(func() {
		p.inR.CloseWithError(io.ErrClosedPipe)
		p.outW.Close()
		p.errW.Close()
		p.exit <- code
	})
}

func within(t *testing.T, d time.Duration, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(d):
		t.Fatalf("%s: not within %v", what, d)
	}
}

func TestTrayChildThatDoesNotReadIsEnded(t *testing.T) {
	// R-206: an icon that lives but does not read never holds the agent.
	p := newPipeChild(t, 100*time.Millisecond, time.Hour)
	start := time.Now()
	full := 0
	for range 200 {
		if errors.Is(p.c.Send([]byte(`{"type":"state"}`+"\n")), errTrayFull) {
			full++
		}
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("Send waited %v on an icon that does not read", d)
	}
	if full == 0 {
		t.Fatal("no line was dropped though the icon reads nothing")
	}
	within(t, 2*time.Second, "a line not taken in time ends the icon", p.killed)
	within(t, 2*time.Second, "the ended icon is done", p.c.Done())
}

func TestTrayChildStopsWhenItDoesNotRead(t *testing.T) {
	p := newPipeChild(t, time.Hour, 100*time.Millisecond)
	_ = p.c.Send([]byte("x\n")) // the writer now waits on the icon for good
	stopped := make(chan struct{})
	go func() { p.c.Stop(); close(stopped) }()
	within(t, time.Second, "Stop of an icon that does not read", stopped)
	within(t, time.Second, "it was ended", p.killed)
}

func TestTrayChildLinesNobodyTakes(t *testing.T) {
	// R-208: lines the agent no longer takes do not hold the icon's end.
	p := newPipeChild(t, time.Hour, 2*time.Second)
	wrote := make(chan struct{})
	go func() {
		for range 30 {
			if _, err := p.outW.Write([]byte(`{"do":"quit"}` + "\n")); err != nil {
				break
			}
		}
		close(wrote)
	}()
	go func() { // the icon: it ends when its input does
		_, _ = io.Copy(io.Discard, p.inR)
		<-wrote
		p.end(0)
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	p.c.Stop()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Stop took %v", d)
	}
	select {
	case <-p.killed:
		t.Fatal("the icon was killed though it ended by itself")
	default:
	}
	within(t, time.Second, "the icon could write all its lines", wrote)
}

func TestTrayChildReadsAllBeforeTheEnd(t *testing.T) {
	// R-208: the process's end is taken only after its output is read, so
	// its last lines are not lost.
	p := newPipeChild(t, time.Hour, time.Second)
	go func() {
		for i := range 3 {
			_, _ = p.outW.Write([]byte(fmt.Sprintf(`{"do":"update-start","arg":"1.0.%d"}`, i) + "\n"))
		}
		p.end(trayExitNoScreen)
	}()
	var got int
	for range p.c.Lines() {
		got++
	}
	within(t, time.Second, "done", p.c.Done())
	if got != 3 {
		t.Fatalf("%d lines, want 3", got)
	}
	if !p.c.NoScreen() {
		t.Fatal("exit code 3 is not no screen")
	}
}

func TestTrayHostOneRequestOfAKind(t *testing.T) {
	// R-207.
	gate := make(chan struct{})
	calls := make(chan tray.Request, 16)
	var now atomic.Int64
	now.Store(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC).UnixNano())
	r := newHostRig(t, false, func(h *trayHost) {
		h.act = func(_ *trayHost, q tray.Request) {
			calls <- q
			<-gate
		}
		h.now = func() time.Time { return time.Unix(0, now.Load()) }
	})
	c := r.next(t)
	c.state(t)
	got := func(d time.Duration) []string {
		t.Helper()
		var out []string
		deadline := time.After(d)
		for {
			select {
			case q := <-calls:
				out = append(out, q.Do+" "+q.Arg)
			case <-deadline:
				return out
			}
		}
	}
	for _, l := range []string{`{"do":"update-start","arg":"1.0.1"}`, `{"do":"update-start","arg":"1.0.1"}`, `{"do":"autostart","arg":"on"}`, `{"do":"autostart","arg":"off"}`} {
		c.lines <- []byte(l + "\n")
	}
	g := got(200 * time.Millisecond)
	if len(g) != 2 || !slicesHas(g, "update-start 1.0.1") || !slicesHas(g, "autostart on") {
		t.Fatalf("carried out %v, want one update-start and autostart on", g)
	}
	close(gate)
	time.Sleep(50 * time.Millisecond)
	c.lines <- []byte(`{"do":"autostart","arg":"off"}` + "\n")
	if g := got(200 * time.Millisecond); len(g) != 1 || g[0] != "autostart off" {
		t.Fatalf("after the first ended: %v", g)
	}
	// Update checks: not again within trayCheckGap.
	c.lines <- []byte(`{"do":"update-check"}` + "\n")
	if g := got(200 * time.Millisecond); len(g) != 1 {
		t.Fatalf("first check: %v", g)
	}
	c.lines <- []byte(`{"do":"update-check"}` + "\n")
	if g := got(200 * time.Millisecond); len(g) != 0 {
		t.Fatalf("a second check right away was carried out: %v", g)
	}
	now.Add(int64(trayCheckGap + time.Second))
	c.lines <- []byte(`{"do":"update-check"}` + "\n")
	if g := got(200 * time.Millisecond); len(g) != 1 {
		t.Fatalf("a check after the gap: %v", g)
	}
}

func slicesHas(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestTrayHostWaitUpTo(t *testing.T) {
	// R-206: serve waits for its icon only so long.
	h := newTrayHost(t.TempDir(), quietLogger())
	if h.waitUpTo(20 * time.Millisecond) {
		t.Fatal("a host that never ran says it stopped")
	}
	h.wanted = func() bool { return false }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	go h.run(ctx)
	if !h.waitUpTo(2 * time.Second) {
		t.Fatal("the host did not stop")
	}
}

// R-253: the host says whether an icon runs (/v1/info's desktop.tray):
// while one does, not after it ended or was turned off.
func TestTrayHostUp(t *testing.T) {
	r := newHostRig(t, false)
	if r.h.up.Load() {
		t.Fatal("up before an icon")
	}
	c := r.next(t)
	c.state(t)
	if !r.h.up.Load() {
		t.Fatal("not up with an icon")
	}
	r.wanted.Store(false)
	deadline := time.Now().Add(3 * time.Second)
	for r.h.up.Load() {
		if time.Now().After(deadline) {
			t.Fatal("still up with the icon off")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
