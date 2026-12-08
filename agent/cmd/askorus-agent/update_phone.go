package main

// The phone's update button (#35, S4): the running agent's api.Updater.
// It runs the same steps as `askorus-agent update now`, from inside the
// agent: it holds new work, waits up to ten minutes for questions still
// being answered, swaps the program in and starts it as update-finish, then
// ends itself so the new agent can take over.
//
// The taskbar icon's Update (#59) takes the same way (StartFromPC): only
// who started it differs, which the log and the update's record keep.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/api"
	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// updateWorkWait is how long the work that runs is waited for (part 27).
var updateWorkWait = 10 * time.Minute

type phoneUpdater struct {
	dir     string
	devices *devices.Store
	checker *update.Checker
	logger  *slog.Logger
	// end ends this agent once the new program is started.
	end func()

	mu      sync.Mutex
	running bool
}

func newPhoneUpdater(dir string, store *devices.Store, logger *slog.Logger, end func()) *phoneUpdater {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &phoneUpdater{dir: dir, devices: store, checker: updateChecker(dir), logger: logger, end: end}
}

// updateOrigin is who asks for an update: a paired phone, or the person at
// the PC (the taskbar icon, #59). The PC is never reached from the API: a
// phone's request always carries its own device id.
type updateOrigin struct {
	device string // the phone's device id; "" for the PC
}

// by is the origin as update.Progress.By records it.
func (o updateOrigin) by() string {
	if o.device == "" {
		return update.ByPC
	}
	return o.device
}

// allowed reports whether the origin may start an update: a paired phone
// unless the PC turned it off for it, and always the person at the PC.
func (u *phoneUpdater) allowed(o updateOrigin) bool {
	if o.device == "" {
		return true
	}
	d, ok := u.devices.Get(o.device)
	return ok && !d.NoUpdate
}

// why is the code for why this agent cannot update itself ("" when it can).
func updateWhy(cfg config.Config) string {
	if !cfg.UpdatesOn() {
		return "off"
	}
	if !update.IsRelease(version) {
		return "not_release"
	}
	if _, err := selfUpdatable(cfg); err != nil {
		return "not_installed"
	}
	if roots, err := updateRoots(); err != nil || len(roots) == 0 {
		return "no_key"
	}
	return ""
}

func (u *phoneUpdater) Info(device string) api.UpdateInfo {
	cfg, err := config.Load(u.dir)
	if err != nil {
		return api.UpdateInfo{Why: "off"}
	}
	i := api.UpdateInfo{On: cfg.UpdatesOn(), Why: updateWhy(cfg)}
	i.Can = i.Why == ""
	i.Allowed = device != "" && u.allowed(updateOrigin{device: device})
	return i
}

func (u *phoneUpdater) Status(ctx context.Context, device string) api.UpdateStatus {
	st := api.UpdateStatus{UpdateInfo: u.Info(device), Current: version}
	u.mu.Lock()
	st.Running = u.running
	u.mu.Unlock()
	if p, ok := update.ReadProgress(u.dir); ok {
		// Not p.Reason: its words can carry the PC's paths (the user's
		// folder). The phone gets the state; the words stay on the PC, in
		// agent.log and askorus-agent update status (security check after #89).
		st.Last = &api.UpdateLast{From: p.From, To: p.To, State: p.State, At: p.At, By: lastBy(p.By)}
	}
	if !st.On {
		return st // off: GitHub is asked nothing
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	f, err := u.checker.Check(ctx, false)
	if err != nil {
		st.CheckError = checkErrorCode(err)
		return st
	}
	st.Latest, st.Newer, st.Checked = f.Latest, f.Newer, f.Checked
	return st
}

func checkErrorCode(err error) string {
	switch {
	case errors.Is(err, update.ErrNoRoot):
		return "no_key"
	case errors.Is(err, update.ErrNoReleaseInfo):
		return "no_release_info"
	case errors.Is(err, update.ErrExpired):
		return "expired"
	case errors.Is(err, update.ErrBadSignature), errors.Is(err, update.ErrOldKey), errors.Is(err, update.ErrBadFiles):
		return "bad_release"
	}
	return "unreachable"
}

// lastBy is who started the last update as phones see it: "pc", "phone",
// or nothing for a record from before 0.7.0. A phone's device id stays on
// the PC (phones do not see each other's).
func lastBy(by string) string {
	switch by {
	case "":
		return ""
	case update.ByPC:
		return api.UpdateByPC
	}
	return api.UpdateByPhone
}

// Start is the phone's go (POST /v1/update). A request with no device is
// refused: it never stands for the PC.
func (u *phoneUpdater) Start(device, want string, w api.Work) error {
	if device == "" {
		return api.ErrUpdateNotAllowed
	}
	return u.start(updateOrigin{device: device}, want, w)
}

// isRunning reports whether an update is under way.
func (u *phoneUpdater) isRunning() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.running
}

// StartFromPC is the taskbar icon's Update (#59): the same way as a
// phone's, started by the person at the PC.
func (u *phoneUpdater) StartFromPC(want string, w api.Work) error {
	return u.start(updateOrigin{}, want, w)
}

func (u *phoneUpdater) start(o updateOrigin, want string, w api.Work) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running {
		return api.ErrUpdateRunning
	}
	cfg0, err := config.Load(u.dir)
	if err != nil || updateWhy(cfg0) != "" {
		return api.ErrUpdateOff
	}
	if !u.allowed(o) {
		return api.ErrUpdateNotAllowed
	}
	cfg, err := config.Load(u.dir)
	if err != nil {
		return err
	}
	exe, err := selfUpdatable(cfg)
	if err != nil {
		return api.ErrUpdateOff
	}
	// A version that did not come up a moment ago is not tried again at
	// once: each try holds the questions and restarts the agent (R-133).
	if p, ok := update.ReadProgress(u.dir); ok && p.To == want && (p.State == update.ProgressRolledBack || p.State == update.ProgressFailed) {
		if since := updateNow().Sub(p.At); since >= 0 && since < updateRetryAfter {
			return api.ErrUpdateFailedRecently
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// What the phone saw came from the remembered check: a version that is
	// not the one remembered is refused without asking GitHub (R-133).
	if f, err := u.checker.Check(ctx, false); err == nil && f.Latest != "" && f.Latest != want {
		return api.ErrUpdateChanged
	}
	f, err := u.checker.Check(ctx, true)
	if err != nil {
		return err
	}
	if !f.Newer || f.Latest != want {
		return api.ErrUpdateChanged
	}
	u.running = true
	u.logger.Info("update started", "by", o.by(), "from", version, "to", f.Latest)
	go u.run(o, cfg, exe, f, w)
	return nil
}

// updateRetryAfter is how long a version that did not come up waits
// before the phone may try it again (R-133).
var updateRetryAfter = time.Hour

// stillGo checks again, after the wait, what Start checked (R-132): the
// update and this phone may have been turned off, the phone disconnected,
// or the release changed or expired meanwhile. It returns the release to
// take.
func (u *phoneUpdater) stillGo(o updateOrigin, f update.Found) (update.Found, error) {
	cfg, err := config.Load(u.dir)
	if err != nil || updateWhy(cfg) != "" || !u.allowed(o) {
		return update.Found{}, errors.New("updates were turned off, or this phone was disconnected or turned off, while the agent waited")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	now, err := u.checker.Check(ctx, true)
	if err != nil {
		return update.Found{}, err
	}
	if !now.Newer || now.Latest != f.Latest {
		return update.Found{}, errors.New("the latest release changed while the agent waited")
	}
	return now, nil
}

// run is the update after the go: hold, wait, hand over, end.
func (u *phoneUpdater) run(o updateOrigin, cfg config.Config, exe string, f update.Found, w api.Work) {
	to := f.Latest
	w.Hold(true)
	ctx, cancel := context.WithTimeout(context.Background(), updateWorkWait)
	_ = w.WaitIdle(ctx) // after ten minutes what still runs is cut off, as the phone said
	cancel()
	err := error(nil)
	if f, err = u.stillGo(o, f); err == nil {
		err = handOver(u.dir, cfg, exe, f, os.Getpid(), true, o.by())
	}
	if err != nil {
		// Nothing was changed (or it was put back): work goes on. When the
		// locks are nobody's, the record is left for the next start.
		if p, ok := update.ReadProgress(u.dir); !errors.Is(err, errHandOverUnsettled) && (!ok || p.To != to || p.State == update.ProgressSwapped || p.State == update.ProgressFinishing) {
			_ = update.WriteProgress(u.dir, update.Progress{From: version, To: to, State: update.ProgressNotTaken, Reason: err.Error(), At: updateNow(), By: o.by()})
		}
		u.logger.Warn("update not taken", "by", o.by(), "to", to, "err", err.Error())
		w.Hold(false)
		u.mu.Lock()
		u.running = false
		u.mu.Unlock()
		return
	}
	u.logger.Info("update handed over", "by", o.by(), "to", to)
	u.end() // the new program waits for this agent to end
}

// settleProgress tidies the last update's record when an agent starts: an
// update-finish that never wrote its end (the PC went off) is read from
// which version is running now. An update under way holds the update lock
// (update-finish starts this agent and watches it); one the PC lost holds
// it no more, and its record is settled however soon the PC is back (#72).
// A lock whose pid runs again after a restart belongs to another program
// once the update would have ended long ago.
//
// With no update under way, it also removes what one the PC lost left: the
// lock, and a new program it was downloading (askorus-agent.new), which
// would otherwise stay until the next update.
// settleThenSync settles the last update's record and only then starts
// shell-sync: shell-sync takes the update's locks, and while it held them
// settleProgress would take the update for one under way and leave its
// record as Finishing (#88 review).
func settleThenSync(dir string, logger interface{ Warn(string, ...any) }) {
	settleProgress(dir)
	shellSyncStart(logger)
}

// shellSyncStart is shellSyncLater; tests hold the locks in its place.
var shellSyncStart = shellSyncLater

func settleProgress(dir string) {
	// An update by an agent before 0.7.0 holds only the agent folder's
	// lock, one by this version both (changeLocks, #88 review).
	locks, _ := changeLocks(dir)
	if !lockHeld(locks...) {
		// Taken while the files are removed and the record is settled (a
		// lock left behind is taken over), so that no update starts
		// meanwhile. When another took it first, it is under way.
		if unlock, err := lockAll(locks...); err == nil {
			if exe, err := updateExe(); err == nil {
				_ = os.Remove(update.Sibling(exe, runtime.GOOS, "new"))
			}
			settleRecord(dir, false)
			unlock()
		}
		return
	}
	settleRecord(dir, true)
}

// settleRecord is settleProgress's change of the record. underWay: a
// running program holds a lock, and the record is settled only when the
// update would have ended long ago (the pid is another program's after a
// restart, #72).
func settleRecord(dir string, underWay bool) {
	p, ok := update.ReadProgress(dir)
	if !ok || (p.State != update.ProgressSwapped && p.State != update.ProgressFinishing) {
		return
	}
	if underWay && updateNow().Sub(p.At) < updateLongest() {
		return
	}
	switch version {
	case p.To:
		p.State, p.Reason = update.ProgressDone, "seen when the agent started again"
	case p.From:
		p.State, p.Reason = update.ProgressRolledBack, "the old agent started again"
	default:
		return
	}
	p.At = updateNow()
	_ = update.WriteProgress(dir, p)
}
