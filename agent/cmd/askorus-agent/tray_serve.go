package main

// What serve gives its taskbar icon (#59): the snapshot it shows and the
// work behind each request. The request's form was checked when it was
// read (tray.DecodeRequest); here it is checked against the agent's own
// state before anything is done.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/api"
	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/pairing"
	"github.com/heeo-dev/askorus/agent/internal/proc"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/tsnode"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// trayMayRun says whether this serve shows an icon at all: on Windows, in
// a session with a screen, and not in a test run without the Tailscale
// node (unless the test asks for the headless icon).
func trayMayRun() bool {
	if testTrayHeadless() {
		return true
	}
	return traySupported() && os.Getenv(noNodeEnv) != "1" && trayPossible()
}

// trayDeps is what serve has that the icon shows or uses.
type trayDeps struct {
	dir      string
	port     int  // names the agent's show-setup event
	announce bool // started from Explorer or the Start menu (PR-5)
	logger   *slog.Logger
	watch    *nodeWatch
	store    *devices.Store
	// forget disconnects a device with its photos, as the phone's own
	// disconnect does (#87); its Devices is store.
	forget   api.Forget
	pairer   *pairing.Pairer
	adapters []core.Adapter
	updater  *phoneUpdater
	work     api.Work
	quit     func()
	// refreshPath reads the PC's PATH again before refind looks (nil:
	// proc.RefreshPath). Tests give one that keeps the PATH they set
	// (R-262): the PC's own would find the AIs installed on it.
	refreshPath func() bool

	mu     sync.Mutex
	ais    []tray.AI
	logins map[string]bool // AIs whose sign-in window is open (ailogin.go)
	// again asks watchAIs to read the AIs now.
	again chan struct{}

	// toldMu guards the two below (tray_notify.go).
	toldMu sync.Mutex
	// unsaved are balloons the icon showed whose record was not written:
	// written the next time, never shown again for it.
	unsaved map[string]toldEntry
	sendN   uint64
}

// readAIsSoon has watchAIs read the AIs' states now.
func (d *trayDeps) readAIsSoon() {
	select {
	case d.again <- struct{}{}:
	default:
	}
}

// startTray runs the icon until ctx ends; wait on the host before the
// agent ends.
func startTray(ctx context.Context, d *trayDeps) *trayHost {
	trayRetryFromEnv()
	h := newTrayHost(d.dir, d.logger)
	h.announce = d.announce
	h.wanted = func() bool {
		cfg, err := config.Load(d.dir)
		return err == nil && cfg.TrayOn()
	}
	headless := testTrayHeadless()
	h.spawn = func() (trayChild, error) { return startTrayProcess(d.logger, headless) }
	h.snapshot = d.snapshot
	h.act = d.actions().act
	h.due = d.due
	d.again = make(chan struct{}, 1)
	go d.watchAIs(ctx)
	// Another program (askorus-agent tray show; the exe opened again, PR-5)
	// asks for the setup window through a named event of this session.
	if err := watchShowSetup(ctx, d.port, func() { h.tell(tray.ToIcon{Type: tray.TypeShowSetup}) }); err != nil {
		d.logger.Warn("tray: no show-setup event", "err", err.Error())
	}
	go h.run(ctx)
	return h
}

// trayAIEvery is how often the icon's AI states are read again.
var trayAIEvery = time.Minute

// watchAIs reads the AIs' states now and then; each read can take a few
// seconds (the CLIs' own status commands), so the snapshot never waits.
func (d *trayDeps) watchAIs(ctx context.Context) {
	for {
		d.refind()
		var ais []tray.AI
		for _, a := range d.adapters {
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			ai := trayAI(a.Info(c))
			cancel()
			if ai.ID != "" {
				ais = append(ais, ai)
			}
		}
		d.mu.Lock()
		d.ais = ais
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(trayAIEvery):
		case <-d.again:
		}
	}
}

// refind has the adapters look again for an AI not found before, with
// the PATH an installer may have changed meanwhile (#89 review): the asks
// use the same adapters, so they find it too.
func (d *trayDeps) refind() {
	// A test agent keeps the PATH its test gave it: the PC's own would
	// find the real AIs.
	if os.Getenv(noNodeEnv) != "1" {
		if d.refreshPath != nil {
			d.refreshPath()
		} else {
			proc.RefreshPath()
		}
	}
	for _, a := range d.adapters {
		if r, ok := a.(core.Refinder); ok && r.Refind() && d.logger != nil {
			d.logger.Info("tray: an AI's program is found again", "agent", a.Agent())
		}
	}
}

// trayAI is how the icon shows an AI: missing, not signed in, signed in
// but ending soon (#60), or ready. An AI the icon does not know is left
// out ("" ID).
func trayAI(info core.AdapterInfo) tray.AI {
	known := false
	for _, id := range tray.AIIDs {
		known = known || id == info.Agent
	}
	if !known {
		return tray.AI{}
	}
	ai := tray.AI{ID: info.Agent, Name: displayName(info.Agent), State: tray.AIReady}
	if t, err := time.Parse(time.RFC3339, info.LoginExpiresAt); err == nil {
		ai.LoginEnds = t
	}
	if !info.Available {
		ai.State = tray.AIMissing
		return ai
	}
	for _, n := range info.Notices {
		switch {
		case strings.HasSuffix(n, "_signed_out"):
			ai.State = tray.AISignedOut
			return ai
		case strings.HasSuffix(n, "_login_expiring"):
			ai.State = tray.AIExpiring
		}
	}
	return ai
}

// snapshot is what the icon shows now. It asks no one outside the PC: the
// newest version is the one the agent already knows (decision A).
func (d *trayDeps) snapshot() tray.Snapshot {
	// Setup: the icon has the setup window (PR-4).
	s := tray.Snapshot{Lang: uiLang(), Logs: filepath.Join(d.dir, "logs"), Now: time.Now(), Setup: true}
	if d.watch != nil {
		st := d.watch.status()
		s.Tailnet = tray.Tailnet{SignedIn: st.State == tsnode.StateRunning && st.Name != "", Account: st.Owner, KeyExpiry: st.KeyExpiry}
	}
	if d.store != nil {
		if list, err := d.store.List(); err == nil {
			for _, dv := range list {
				s.Devices = append(s.Devices, tray.Device{ID: dv.ID, Name: dv.Name})
			}
		}
	}
	d.mu.Lock()
	s.AIs = append([]tray.AI(nil), d.ais...)
	d.mu.Unlock()
	s.Update.Current = version
	if cfg, err := config.Load(d.dir); err == nil {
		s.Update.On = cfg.UpdatesOn()
		s.Update.Can = updateWhy(cfg) == ""
	}
	if st, err := update.LoadState(d.dir); err == nil && st.Latest != "" {
		s.Update.Latest, s.Update.Newer = st.Latest, update.Newer(st.Latest, version)
	}
	if d.updater != nil {
		s.Update.Running = d.updater.isRunning()
	}
	if d.work != nil {
		b := d.work.Busy()
		s.Update.BusyAsks, s.Update.BusyFolders = b.Asks, b.Folders
	}
	if d.pairer != nil {
		s.PairAsks = len(d.pairer.Pending()) > 0
	}
	s.Autostart = trayAutostartOn()
	s.SetupDone = s.Tailnet.SignedIn && len(s.Devices) > 0
	return s
}

// trayWork is the work behind the icon's requests, each part replaceable
// in tests.
type trayWork struct {
	logger *slog.Logger
	// revoke disconnects a paired device by its id.
	revoke func(id string) error
	// loginLink is the Tailscale sign-in link ("" when signed in already).
	loginLink func(ctx context.Context) (string, error)
	logout    func() error
	autostart func(on bool) error
	// updateWhy is why this agent cannot update itself ("" when it can).
	updateWhy func() string
	check     func(ctx context.Context) (update.Found, error)
	start     func(version string) error
	// aiLogin starts an AI's own sign-in in a window of its own.
	aiLogin func(id string) error
	// readAIs has the AIs looked for and read again now.
	readAIs func()
	// reserve marks the balloon of key as being sent, the same mark the
	// balloons told by themselves take (tray_notify.go): false when it is
	// on its way already. answer takes the icon's answer.
	reserve func(key string) (ok bool, answer func(shown bool))
	quit    func()
}

// errNoSuchDevice is a revoke of an id the agent has no device for.
var errNoSuchDevice = errors.New("no paired device with that id")

func (d *trayDeps) actions() trayWork {
	return trayWork{
		logger: d.logger,
		revoke: func(id string) error {
			if _, ok := d.store.Get(id); !ok {
				return errNoSuchDevice
			}
			// The same as the phone's own disconnect: its photos go too (#87).
			_, err := d.forget.Revoke(id)
			return err
		},
		loginLink: d.loginLink,
		logout:    func() error { return requestNode(d.dir, "logout") },
		autostart: trayAutostart,
		updateWhy: func() string {
			cfg, err := config.Load(d.dir)
			if err != nil {
				return "off"
			}
			return updateWhy(cfg)
		},
		check:   func(ctx context.Context) (update.Found, error) { return d.updater.checker.Check(ctx, true) },
		start:   func(v string) error { return d.updater.StartFromPC(v, d.work) },
		aiLogin: d.aiLogin,
		readAIs: d.readAIsSoon,
		reserve: d.reserve,
		quit:    d.quit,
	}
}

// trayLoginWait is how long the icon's sign-in waits for the link.
var trayLoginWait = 20 * time.Second

// loginLink asks the node for its sign-in link, as `askorus-agent login`
// does, and waits for it.
func (d *trayDeps) loginLink(ctx context.Context) (string, error) {
	st := d.watch.status()
	if st.State == tsnode.StateRunning && st.Name != "" {
		return "", nil
	}
	if st.LoginURL == "" {
		if err := requestNode(d.dir, "login"); err != nil {
			return "", err
		}
	}
	for {
		if u := d.watch.status().LoginURL; u != "" {
			return u, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// act carries out r and tells the person how it went where they would not
// see it otherwise.
func (w trayWork) act(h *trayHost, r tray.Request) {
	var err error
	switch r.Do {
	case tray.DoRevoke:
		if err = w.revoke(r.Arg); err != nil {
			h.note(tray.NoteFailed, "")
		}
	case tray.DoTailscaleLogin:
		ctx, cancel := context.WithTimeout(context.Background(), trayLoginWait)
		var link string
		link, err = w.loginLink(ctx)
		cancel()
		switch {
		case link != "":
			h.tell(tray.ToIcon{Type: tray.TypeOpenURL, URL: link})
		case err != nil:
			h.note(tray.NoteNoLoginLink, "")
		}
	case tray.DoTailscaleLogout:
		if err = w.logout(); err != nil {
			h.note(tray.NoteFailed, "")
		}
	case tray.DoAutostart:
		if err = w.autostart(r.Arg == "on"); err != nil {
			h.note(tray.NoteAutostartFailed, "")
		}
	case tray.DoUpdateCheck:
		if why := w.updateWhy(); why != "" {
			err = errors.New("cannot update itself: " + why)
			h.note(tray.NoteUpdateOff, "")
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var f update.Found
		f, err = w.check(ctx)
		cancel()
		switch {
		case err != nil:
			h.note(tray.NoteCheckFailed, "")
		case f.Newer:
			// The same mark as the balloon of its own (#89 third review):
			// one on its way is not doubled, and once the icon showed this
			// one the version is not told again by itself.
			var answer func(bool)
			if w.reserve != nil {
				ok, a := w.reserve(tray.NewerKey(f.Latest))
				if !ok {
					break // the same balloon is on its way
				}
				answer = a
			}
			h.noteThen(tray.NoteNewer, f.Latest, answer)
		default:
			h.note(tray.NoteUpToDate, f.Current)
		}
	case tray.DoUpdateStart:
		err = w.start(r.Arg)
		switch {
		case err == nil, errors.Is(err, api.ErrUpdateRunning):
		case errors.Is(err, api.ErrUpdateChanged):
			h.note(tray.NoteUpdateChanged, "")
		case errors.Is(err, api.ErrUpdateFailedRecently):
			h.note(tray.NoteUpdateFailedRecently, "")
		case errors.Is(err, api.ErrUpdateOff):
			h.note(tray.NoteUpdateOff, "")
		default:
			h.note(tray.NoteUpdateRefused, "")
		}
	case tray.DoAILogin:
		switch err = w.aiLogin(r.Arg); {
		case err == nil, errors.Is(err, errAILoginOpen), errors.Is(err, errAISignedIn):
			// Open already, or signed in meanwhile: the window shows it.
		default:
			h.note(tray.NoteAILoginFailed, "")
		}
	case tray.DoAIRead:
		if w.readAIs != nil {
			w.readAIs()
		}
	case tray.DoQuit:
		w.quit()
	default:
		err = errTrayRefused
	}
	trayLog(w.logger, r, err)
}
