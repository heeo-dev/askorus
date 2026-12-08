// Package claude is the Claude Code adapter. It is the only package that
// runs claude, reads Claude Code transcripts or knows their formats
// (principle 2). It never reads Claude login files (N10).
package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/proc"
)

// Name is the agent name used in session ids ("claude:<uuid>").
const Name = "claude"

// Warning and notice codes. The app turns them into text (N9).
const (
	WarnAgentsUnavailable = "claude_agents_unavailable"
	NoticeNotFound        = "claude_not_found"
	NoticeVersionFailed   = "claude_version_failed"
	NoticeRCDisabledEnv   = "claude_remote_control_disabled_env"
)

// listPromptRunes is how much of the last prompt the list shows.
const listPromptRunes = 80

const versionTTL = 5 * time.Minute

// `claude agents --json --all` takes over a second, so its result is
// reused: fresh results directly, older ones while a refresh runs in the
// background (N5). Actions that change state call Invalidate.
const (
	agentsFresh = 2 * time.Second
	agentsStale = time.Minute
)

// Options configures the adapter.
type Options struct {
	ClaudeDir  string // ~/.claude, or $CLAUDE_CONFIG_DIR
	ClaudePath string // empty: look up claude on PATH
	// DefaultModel and DefaultEffort are passed when a request names none.
	// Empty leaves Claude Code's own defaults.
	DefaultModel  string
	DefaultEffort string
	// AskTiers overrides the ask tier models (settings ask.tiers.claude).
	AskTiers map[string]core.AskModel
	// OutsideScreen reports whether the agent runs on a Mac outside the
	// screen's session, where claude cannot read its sign-in (#62). Nil
	// asks the system (proc.OutsideScreenSession).
	OutsideScreen func() bool
}

// Adapter implements core.Adapter for Claude Code.
type Adapter struct {
	// runner is claude, nil when it was not found; looked for again on
	// Refind (#89 review). claudePath is the setting it is looked for by.
	runner      atomic.Pointer[runnerFound]
	claudePath  string
	transcripts *Transcripts

	// claude --version, kept versionTTL and read again in the background
	// (core.Kept, R-187).
	verOnce sync.Once
	ver     *core.Kept[versionRead]

	// The usage the last call's stream reported (#20, usage.go).
	usageMu sync.Mutex
	usage   []core.UsageGroup
	usageAt time.Time

	// The sign-in state (#60, login.go), kept loginTTL and checked again in
	// the background (R-187). loginCheck is nil outside tests.
	loginOnce  sync.Once
	login      *core.Kept[loginState]
	loginCheck func(context.Context) loginState
	// outsideScreen: the agent runs outside the Mac's screen session (#62).
	outsideScreen func() bool

	fetchMu    sync.Mutex // one agents run at a time
	amu        sync.Mutex
	agentsList []agentEntry
	agentsAt   time.Time // zero: nothing usable cached
	agentsGen  int       // bumped by Invalidate; a fetch started before it is dropped
	refreshing bool

	defaultModel, defaultEffort string
	askTiers                    map[string]core.AskModel

	opMu sync.Mutex
	busy map[string]bool // sessions with an action in progress

	linkWait time.Duration // linkTimeout by default; tests shorten it
	poll     time.Duration

	srv *servers // folder servers (F10)

	// live returns the running session processes and their remote links
	// (~/.claude/sessions/<pid>.json, see livesessions.go).
	live func() map[string]liveSession

	// alive reports whether a process still runs (processAlive).
	alive func(pid int, procStart string) bool

	// serviceCheck reports an elevated Claude service (daemon.go).
	serviceCheck func() (elevated bool, pid int)

	// folderExists tells whether a session's folder is still on the PC.
	folderExists func(string) bool
}

// DefaultClaudeDir is $CLAUDE_CONFIG_DIR or ~/.claude.
func DefaultClaudeDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

// New builds the adapter. A missing claude executable is not an error: the
// list still works from transcripts and /v1/info reports the problem.
func New(opts Options) *Adapter {
	projects := filepath.Join(opts.ClaudeDir, "projects")
	a := &Adapter{
		claudePath:    opts.ClaudePath,
		transcripts:   NewTranscripts(projects),
		defaultModel:  opts.DefaultModel,
		defaultEffort: opts.DefaultEffort,
		askTiers:      opts.AskTiers,
	}
	r, err := NewRunner(opts.ClaudePath)
	a.runner.Store(&runnerFound{r, err})
	a.srv = &servers{
		exe: func() (string, error) {
			r := a.run()
			if r == nil {
				return "", ErrNotFound
			}
			// Checked at every start, as every other run of claude.
			return r.Path(), proc.CheckExe(r.Path())
		},
		start:   startPTY,
		pointer: livePointer(projects),
	}
	sessionsDir := filepath.Join(opts.ClaudeDir, "sessions")
	a.alive = processAlive
	a.live = func() map[string]liveSession { return readLiveSessions(sessionsDir, processAlive) }
	a.serviceCheck = func() (bool, int) { return serviceElevated(opts.ClaudeDir, processAlive, processElevated) }
	a.folderExists = dirExists
	a.outsideScreen = opts.OutsideScreen
	if a.outsideScreen == nil {
		a.outsideScreen = proc.OutsideScreenSession
	}
	return a
}

// Folder servers (core.Server). See server.go.

func (a *Adapter) StartServer(folder string, opts core.ServeOptions) error {
	if a.run() == nil {
		return core.Fail(core.ErrCodeAgentUnavailable, "claude was not found")
	}
	if !ptySupported() {
		return core.Fail(core.ErrCodeLaunchFailed, "folder servers are only supported on Windows for now")
	}
	return a.srv.StartServer(folder, opts)
}
func (a *Adapter) StopServer(folder string) error              { return a.srv.StopServer(folder) }
func (a *Adapter) ServerStatus(folder string) core.ServeStatus { return a.srv.ServerStatus(folder) }
func (a *Adapter) ServerFolders() []string                     { return a.srv.ServerFolders() }
func (a *Adapter) StopAllServers()                             { a.srv.StopAllServers() }

// OnServerState reports folder server state changes (for the agent log).
// Call it before starting any server.
func (a *Adapter) OnServerState(f func(folder string, st core.ServeStatus)) { a.srv.notify = f }

// Agent returns "claude".
func (a *Adapter) Agent() string { return Name }

// runnerFound is the lookup of claude: the runner, or why there is none.
type runnerFound struct {
	r   *Runner
	err error
}

// run is claude's runner, nil when it was not found.
func (a *Adapter) run() *Runner { return a.runner.Load().r }

// runErr is why claude was not found.
func (a *Adapter) runErr() error { return a.runner.Load().err }

// Refind looks for claude again when it was not found, the same way New
// did, and reports whether it is found now (core.Refinder). A claude
// found once is kept: a run of one that went away fails on its own.
func (a *Adapter) Refind() bool {
	if a.run() != nil {
		return false
	}
	r, err := NewRunner(a.claudePath)
	a.runner.Store(&runnerFound{r, err})
	return r != nil
}

// LoginCommand is claude's own sign-in, for the setup window's AI step
// (#59): the exe found at start and `auth login`, nothing else.
func (a *Adapter) LoginCommand() (string, []string, error) {
	f := a.runner.Load()
	if f.r == nil {
		if f.err != nil {
			return "", nil, f.err
		}
		return "", nil, ErrNotFound
	}
	return f.r.Path(), []string{"auth", "login"}, nil
}

// capabilities lists what works here; serve needs a pseudo console.
func (a *Adapter) capabilities() []core.Capability {
	caps := []core.Capability{core.CapList, core.CapPreview} // preview only reads transcripts
	if a.run() != nil {
		caps = append(caps, core.CapStart, core.CapResume, core.CapStop, core.CapRemove, core.CapOpenOfficial, core.CapAsk)
		if ptySupported() {
			caps = append(caps, core.CapServe)
		}
	}
	return caps
}

// Info reports the Claude Code version and what works.
func (a *Adapter) Info(ctx context.Context) core.AdapterInfo {
	info := core.AdapterInfo{Agent: Name, Capabilities: a.capabilities()}
	if a.run() == nil {
		info.Notices = append(info.Notices, NoticeNotFound)
	} else if v, err := a.cachedVersion(ctx); err != nil {
		info.Notices = append(info.Notices, NoticeVersionFailed)
	} else {
		info.Version, info.Available = v, true
		a.loginNotices(ctx, &info)
		if !slices.Contains(info.Notices, NoticeSignedOut) {
			info.Usage = a.keptUsage()
		}
	}
	if os.Getenv("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC") != "" || os.Getenv("DISABLE_GROWTHBOOK") != "" {
		info.Notices = append(info.Notices, NoticeRCDisabledEnv)
	}
	if elevated, _ := a.serviceCheck(); elevated {
		info.Notices = append(info.Notices, NoticeServiceElevated)
	}
	return info
}

// versionRead is one claude --version.
type versionRead struct {
	version string
	err     error
}

// cachedVersion returns claude's version, at most versionTTL old or being
// read again in the background (R-187: a slow claude --version, up to its
// own limit, held up /v1/info whenever the kept one had aged). The read is
// not the phone's request's: a request that goes away is not kept as a
// broken claude.
func (a *Adapter) cachedVersion(ctx context.Context) (string, error) {
	a.verOnce.Do(func() {
		a.ver = &core.Kept[versionRead]{TTL: versionTTL, Read: func(ctx context.Context) versionRead {
			if a.run() == nil {
				return versionRead{err: ErrNotFound}
			}
			v, err := a.run().Version(ctx)
			return versionRead{v, err}
		}}
	})
	r, ok := a.ver.Get(ctx)
	switch {
	case !ok:
		return "", errors.New("claude's version is not known yet")
	case r.err == nil && r.version == "":
		return "", errors.New("claude --version: no version number")
	}
	return r.version, r.err
}

// ListSessions merges the transcripts with the live process list. Both are
// read at the same time.
func (a *Adapter) ListSessions(ctx context.Context) (core.ListResult, error) {
	type agentsResult struct {
		entries []agentEntry
		ok      bool
	}
	ch := make(chan agentsResult, 1)
	go func() {
		e, ok := a.agents(ctx)
		ch <- agentsResult{e, ok}
	}()
	ts, err := a.transcripts.Scan()
	ar := <-ch
	if err != nil {
		return core.ListResult{}, err
	}
	entries, agentsOK := ar.entries, ar.ok
	live := a.live()
	if agentsOK {
		entries = withLive(entries, live)
	}
	res := core.ListResult{Sessions: merge(ts, entries, agentsOK)}
	markServerSessions(res.Sessions, a.srv.serverSessions(entries, processParents))
	applyLive(res.Sessions, live)
	markMissingFolders(res.Sessions, a.folderExists)
	if !agentsOK {
		res.Warnings = append(res.Warnings, WarnAgentsUnavailable)
	}
	return res, nil
}

// agents returns the process list, from the cache when it is recent enough.
func (a *Adapter) agents(ctx context.Context) ([]agentEntry, bool) {
	if a.run() == nil {
		return nil, false
	}
	a.amu.Lock()
	age := time.Since(a.agentsAt)
	cached := !a.agentsAt.IsZero()
	switch {
	case cached && age < agentsFresh:
		list := a.agentsList
		a.amu.Unlock()
		return list, true
	case cached && age < agentsStale:
		list := a.agentsList
		if !a.refreshing {
			a.refreshing = true
			go func() {
				a.fetchAgents(context.Background())
				a.amu.Lock()
				a.refreshing = false
				a.amu.Unlock()
			}()
		}
		a.amu.Unlock()
		return list, true
	}
	a.amu.Unlock()
	return a.fetchAgents(ctx)
}

func (a *Adapter) fetchAgents(ctx context.Context) ([]agentEntry, bool) {
	a.fetchMu.Lock()
	defer a.fetchMu.Unlock()
	a.amu.Lock()
	if !a.agentsAt.IsZero() && time.Since(a.agentsAt) < agentsFresh {
		list := a.agentsList // another caller just fetched
		a.amu.Unlock()
		return list, true
	}
	gen := a.agentsGen
	a.amu.Unlock()
	start := time.Now()
	list, err := a.run().Agents(ctx)
	a.amu.Lock()
	defer a.amu.Unlock()
	if err != nil {
		a.agentsList, a.agentsAt = nil, time.Time{}
		return nil, false
	}
	if gen == a.agentsGen {
		a.agentsList, a.agentsAt = list, start
	}
	return list, true
}

// Invalidate drops the cached process list, so the next list call runs
// claude agents again.
func (a *Adapter) Invalidate() {
	a.amu.Lock()
	a.agentsList, a.agentsAt = nil, time.Time{}
	a.agentsGen++
	a.amu.Unlock()
}

// Warm fills the caches so the first request from the phone is fast.
func (a *Adapter) Warm(ctx context.Context) {
	_, _ = a.ListSessions(ctx)
	_ = a.Info(ctx)
}

// merge builds the session list. Without the process list every state is
// unknown, because a "history" guess could make the app resume a session
// that is open elsewhere.
// applyLive takes the current remote link from the running process when
// remote control is on. A terminal session with it on gets an "rc" badge:
// the app can open it directly instead of asking for /rc.
func applyLive(ss []core.Session, live map[string]liveSession) {
	if len(live) == 0 {
		return
	}
	for i := range ss {
		_, native, _ := core.ParseID(ss[i].ID)
		u := live[native].remoteURL()
		if u == "" {
			continue
		}
		ss[i].RemoteURL = u
		if ss[i].State == core.StateTerminal {
			ss[i].Badges = append(ss[i].Badges, "rc")
		}
	}
}

// markServerSessions shows sessions a folder server runs as running with a
// "server" badge: claude lists them as interactive, but nobody types in a
// terminal there; they are reached through the official app.
func markServerSessions(ss []core.Session, server map[string]bool) {
	if len(server) == 0 {
		return
	}
	for i := range ss {
		_, native, _ := core.ParseID(ss[i].ID)
		if server[native] {
			ss[i].State = core.StateRunning
			ss[i].AttachCommand = ""
			ss[i].Badges = append(ss[i].Badges, "server")
		}
	}
}

// markMissingFolders flags stopped and history sessions whose folder is
// gone: resuming them would fail, so they offer no open mode. Each folder
// is checked once per list.
func markMissingFolders(ss []core.Session, exists func(string) bool) {
	seen := map[string]bool{}
	for i := range ss {
		s := &ss[i]
		if (s.State != core.StateStopped && s.State != core.StateHistory) || s.Folder == "" {
			continue
		}
		ok, done := seen[s.Folder]
		if !done {
			ok = exists(s.Folder)
			seen[s.Folder] = ok
		}
		if !ok {
			s.Badges = append(s.Badges, core.BadgeFolderMissing)
			s.OpenModes = []string{}
			s.AttachCommand = ""
		}
	}
}

func merge(ts []Transcript, entries []agentEntry, agentsOK bool) []core.Session {
	best := map[string]agentEntry{}
	for _, e := range entries {
		if !ValidUUID(e.SessionID) {
			continue
		}
		if old, ok := best[e.SessionID]; !ok || stateRank(e.state()) > stateRank(old.state()) {
			best[e.SessionID] = e
		}
	}
	out := make([]core.Session, 0, len(ts)+len(best))
	seen := map[string]bool{}
	for _, t := range ts {
		e, hasEntry := best[t.SessionID]
		out = append(out, build(t, e, hasEntry, agentsOK))
		seen[t.SessionID] = true
	}
	for id, e := range best {
		if seen[id] {
			continue
		}
		t := Transcript{SessionID: id, Cwd: e.Cwd}
		if e.StartedAt > 0 {
			t.LastActive = time.UnixMilli(e.StartedAt).UTC()
		}
		out = append(out, build(t, e, true, agentsOK))
	}
	return out
}

func build(t Transcript, e agentEntry, hasEntry, agentsOK bool) core.Session {
	s := core.Session{
		ID:         core.MakeID(Name, t.SessionID),
		Agent:      Name,
		Title:      firstNonEmpty(t.Title, e.Name),
		Name:       e.Name,
		Folder:     firstNonEmpty(t.Cwd, e.Cwd),
		LastActive: t.LastActive,
		RemoteURL:  t.RemoteURL,
		Model:      t.Model,
		LastPrompt: clip(t.LastPrompt, listPromptRunes),
		SearchText: t.LastPrompt,
		OpenModes:  []string{core.OpenModeOfficial},
	}
	s.Worktree = worktreeOf(s.Folder, t.Worktree)
	switch {
	case !agentsOK:
		s.State = core.StateUnknown
	case hasEntry:
		s.State = e.state()
		if s.State == core.StateRunning || s.State == core.StateTerminal {
			s.Activity = e.activity()
		}
	default:
		s.State = core.StateHistory
	}
	switch s.State {
	case core.StateRunning, core.StateStopped:
		s.AttachCommand = attachCommand(e.Name, e.ID, t.SessionID)
	case core.StateHistory:
		if plainID(t.SessionID) {
			s.AttachCommand = "claude --resume " + t.SessionID
		}
	}
	if t.Entrypoint == "claude-desktop" {
		s.Badges = append(s.Badges, "desktop")
	}
	return s
}

// attachCommand is the copyable `claude attach` line for a running or
// stopped session, or "" when nothing safe can be shown. The user pastes it
// into cmd, PowerShell or a POSIX shell, and a session name can be anything
// (the phone sends it, or the user named the session elsewhere). So the name
// goes in only when every one of those shells reads it as plain text: inside
// double quotes PowerShell still runs $(...) and `, cmd expands %VAR% and sh
// expands $, `, \ and ! (security review 11-08, R-86). Any other name falls
// back to the first plain id: claude attach takes the short id as well.
func attachCommand(name string, ids ...string) string {
	if a := shellArg(name); a != "" {
		return "claude attach " + a
	}
	for _, id := range ids {
		if plainID(id) {
			return "claude attach " + id
		}
	}
	return ""
}

// shellArg returns s as one argument every shell reads the same way: bare
// when it holds letters, digits and _ . - only, in double quotes when it
// also holds spaces or punctuation that stays literal inside double quotes
// in cmd, PowerShell and sh. Anything else, and a leading - (read as an
// option even when quoted), gives "".
func shellArg(s string) string {
	if s == "" || strings.HasPrefix(s, "-") {
		return ""
	}
	bare := true
	for _, r := range s {
		switch {
		case plainLetter(r), unicode.IsDigit(r), r == '_', r == '.', r == '-':
		case r == ' ', strings.ContainsRune(",:+=@#()[]'&/", r):
			bare = false
		default:
			return ""
		}
	}
	if bare {
		return s
	}
	return `"` + s + `"`
}

// plainLetter is a letter that no Windows code page conversion turns into
// punctuation. A program that reads its command line through the ANSI
// functions gets "best fit" characters: modifier letters (Lm, e.g. U+02BA
// to ", U+02CB to `), combining marks (U+030E to ") and the Latin click
// letters U+01C0–U+01C3 (to | and !) become shell punctuation there, so
// they are left out (Codex cross-review 11-08). Hangul, kana, CJK and
// ordinary Latin, Greek and Cyrillic letters stay.
func plainLetter(r rune) bool {
	if r >= 0x01C0 && r <= 0x01C3 {
		return false
	}
	return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Lo)
}

// plainID reports whether s is an id made of ASCII letters, digits, - and _
// only, not starting with -: safe to show in a command line as it is.
func plainID(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
