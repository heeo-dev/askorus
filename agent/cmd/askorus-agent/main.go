// Command askorus-agent is the Askorus PC agent.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/heeo-dev/askorus/agent/internal/adapter/agy"
	"github.com/heeo-dev/askorus/agent/internal/adapter/claude"
	"github.com/heeo-dev/askorus/agent/internal/adapter/codex"
	"github.com/heeo-dev/askorus/agent/internal/adapter/opencode"
	"github.com/heeo-dev/askorus/agent/internal/api"
	"github.com/heeo-dev/askorus/agent/internal/compares"
	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/dialog"
	"github.com/heeo-dev/askorus/agent/internal/early"
	"github.com/heeo-dev/askorus/agent/internal/hidden"
	"github.com/heeo-dev/askorus/agent/internal/logx"
	"github.com/heeo-dev/askorus/agent/internal/made"
	"github.com/heeo-dev/askorus/agent/internal/pairing"
	"github.com/heeo-dev/askorus/agent/internal/uploads"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "0.7.0"

const usage = `Askorus PC agent (not an official Anthropic product)
Askorus PC 에이전트 (Anthropic의 공식 제품이 아닙니다)

Usage / 사용법:
  askorus-agent serve [-port N]
      run the agent in this window; phones reach it inside your Tailscale network only
      이 창에서 에이전트를 돌립니다. 폰은 내 Tailscale 망 안에서만 닿습니다
  askorus-agent login | logout [-yes]
      sign this PC in to Tailscale with a link (once), or sign it out.
      To change the account: logout, then login
      이 PC를 링크로 Tailscale에 로그인합니다 (한 번). logout은 로그아웃합니다.
      계정을 바꾸려면 logout 뒤 login
  askorus-agent pair [-light-terminal]
      open a pairing window for 5 minutes: a phone signed in to the same
      Tailscale account taps this PC in the app and is taken at once
      (the QR code is there for a phone that does not list the PC)
      짝 맺기 창을 5분 동안 엽니다. 같은 Tailscale 계정으로 로그인한 폰이 앱에서
      이 PC를 누르면 바로 받습니다 (QR은 PC가 목록에 안 보이는 폰을 위한 것)
  askorus-agent sessions [-state S] [-q TEXT] [-folder DIR] [-json]
      print the session list
      세션 목록을 보여 줍니다
  askorus-agent info
      print what the agent can do
      에이전트가 할 수 있는 일을 보여 줍니다
  askorus-agent devices [list]
      list paired devices
      짝을 맺은 기기를 보여 줍니다
  askorus-agent devices revoke ID|NAME
      disconnect a device
      기기 연결을 끊습니다
  askorus-agent devices update ID|NAME on|off
      let a phone update this agent, or not (every paired phone may by default)
      폰이 이 에이전트를 업데이트할 수 있게 하거나 막습니다 (짝 맺은 폰은 처음부터 됩니다)
  askorus-agent folders [list] | folders add [-id ID] PATH | folders remove ID
      folders new sessions may start in
      새 세션을 열 수 있는 폴더
  askorus-agent folders serve ID on|off [-spawn same-dir|worktree] [-capacity N]
      keep a folder open so the Claude app can start sessions there (off by default)
      폴더를 열어 두어 Claude 앱에서 바로 새 세션을 만들게 합니다 (기본은 꺼짐)
  askorus-agent open SESSION_ID
      wake a session and print its remote link
      세션을 켜고 원격 링크를 보여 줍니다
  askorus-agent new -folder ID [-name N] [-model M] [-effort E]
      start a new remote session
      새 원격 세션을 시작합니다
  askorus-agent ask [-agents claude,codex,opencode] [-tier quick|standard|deep] [-follow ID,ID] QUESTION
      ask several AIs at once, answer only (web search on, no file writes)
      여러 AI에게 한 번에 묻습니다 (답만, 웹 검색 켬, 파일 쓰기 없음)
  askorus-agent stop SESSION_ID
      stop a background session
      백그라운드 세션을 멈춥니다
  askorus-agent rm SESSION_ID
      remove a session from the list (the transcript stays)
      세션을 목록에서 지웁니다 (대화 기록은 남습니다)
  askorus-agent hidden [list | unhide SESSION_ID]
      sessions removed from the list
      목록에서 지운 세션
  askorus-agent setup
      set up this PC step by step: PATH, AI programs, start, logon, Tailscale sign-in, pairing
      이 PC를 차례로 설정합니다: PATH, AI 프로그램, 켜기, 로그인할 때 켜기, Tailscale 로그인, 짝 맺기
  askorus-agent check
      check everything the agent needs and print fixes
      에이전트에 필요한 것을 점검하고 고칠 방법을 보여 줍니다
  askorus-agent start | shutdown | status
      run the agent in the background, stop it, or show whether it runs
      에이전트를 백그라운드로 켜고, 끄고, 상태를 봅니다
  askorus-agent autostart on | off | status
      start the agent at logon, with normal rights
      로그인할 때 에이전트를 일반 권한으로 켭니다
  askorus-agent tray on | off | status | show
      show the agent's icon in the Windows taskbar while it runs (on by default); show opens its setup window
      에이전트가 도는 동안 Windows 작업표시줄에 아이콘을 보입니다 (기본은 켬). show는 설정 도우미를 엽니다
  askorus-agent path on | off | status
      put the folder of this askorus-agent program on this user's PATH
      이 askorus-agent 프로그램이 있는 폴더를 이 사용자의 PATH에 넣습니다
  askorus-agent update status | check | now | on | off
      look for a newer signed release and take it; on by default, and asked only when a phone asks
      서명된 새 버전을 찾아 업데이트합니다. 기본으로 켜져 있고, 폰이 물을 때만 묻습니다
  askorus-agent uninstall [-yes] [-all]
      undo the setup (logon entry, PATH entry, the Tailscale sign-in, paired phones)
      설치한 것을 되돌립니다 (자동 시작, PATH, Tailscale 로그인, 짝 맺은 폰)
  askorus-agent version
      print the version
      버전 번호를 보여 줍니다

Settings live in %s (override with ASKORUS_AGENT_DIR).
설정 폴더: %s (ASKORUS_AGENT_DIR로 바꿀 수 있습니다)
`

// refineOn turns 질문 정제 (the answer formats, milestone C) on. Off since
// 2026-11-04: the C4 quality experiments found it did not make the
// combined answer better. The code stays; check says nothing of it while
// it is off.
var refineOn = false

func main() {
	// The agent runs itself to show a question on the screen (#58): see
	// internal/dialog. Not a command for people, so it is not in the usage.
	if len(os.Args) == 4 && os.Args[1] == dialog.SelfArg {
		os.Exit(dialog.Show(os.Args[2], os.Args[3]))
	}
	// The taskbar icon is the agent run by serve as its child (#59): see
	// tray.go. Not a command for people either.
	if len(os.Args) >= 2 && os.Args[1] == trayUIArg {
		os.Exit(trayUICmd(os.Args[2:]))
	}
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		if !clickFailed(err) {
			printError(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	// Opened from Explorer (early took its console window away): install,
	// start or open the setup window (part 29, PR-5).
	if len(args) == 0 && early.Launch == early.LaunchClick {
		return clickCmd(dir)
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintf(out, usage, dir, dir)
		return nil
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(out, "askorus-agent", version)
		return nil
	case "serve":
		return serve(dir, args[1:])
	case "pair":
		return pair(dir, args[1:], in, out)
	case "login":
		return loginCmd(dir, out)
	case "logout":
		return logoutCmd(dir, args[1:], in, out)
	case "sessions":
		return sessions(dir, args[1:], out)
	case "info":
		return info(dir, out)
	case "devices":
		return devicesCmd(dir, args[1:], out)
	case "folders":
		return foldersCmd(dir, args[1:], out)
	case "open":
		return openCmd(dir, args[1:], out)
	case "new":
		return newCmd(dir, args[1:], out)
	case "ask":
		return askCmd(dir, args[1:], out)
	case "stop":
		return stopCmd(dir, args[1:], out)
	case "rm":
		return rmCmd(dir, args[1:], out)
	case "hidden":
		return hiddenCmd(dir, args[1:], out)
	case "start":
		return startCmd(dir, args[1:], out)
	case "shutdown":
		return shutdownCmd(dir, out)
	case "status":
		return statusCmd(dir, out)
	case "autostart":
		return autostartCmd(args[1:], out)
	case "path":
		return pathCmd(args[1:], out)
	case "tray":
		return trayCmd(dir, args[1:], out)
	case "setup":
		return setupCmd(dir, args[1:], in, out)
	case "check":
		return checkCmd(dir, out)
	case "uninstall":
		return uninstallCmd(dir, args[1:], in, out)
	case "update":
		return updateCmd(dir, args[1:], out)
	case updateFinishArg:
		return updateFinishCmd(dir, args[1:])
	case uninstallUIArg: // Settings › Apps' (part 29), not a command for people
		return uninstallUICmd(dir)
	case shellSyncArg: // serve's (decision G), not a command for people
		return shellSyncCmd(dir)
	case "end-stuck": // install.sh's (R-178), not a command for people
		return endStuckCmd(dir, args[1:], out)
	}
	return fail("unknown command %q (try: askorus-agent help)", "모르는 명령 %q입니다 (askorus-agent help로 확인하세요)", args[0])
}

func newAdapter(cfg config.Config) (*claude.Adapter, error) {
	claudeDir, err := claude.DefaultClaudeDir()
	if err != nil {
		return nil, err
	}
	return claude.New(claude.Options{
		ClaudeDir: claudeDir, ClaudePath: cfg.ClaudePath,
		DefaultModel: cfg.DefaultModel, DefaultEffort: cfg.DefaultEffort,
		AskTiers: cfg.Ask.Tiers[claude.Name],
	}), nil
}

// judgeMinVersions maps each AI to the oldest version of its CLI the
// locked-down one-off command (the judging days', now the combined
// answer's and refining's) was tested with. An AI not listed never writes.
func judgeMinVersions() map[string]string {
	return map[string]string{
		claude.Name:   claude.JudgeMinVersion,
		codex.Name:    codex.JudgeMinVersion,
		opencode.Name: opencode.JudgeMinVersion,
		agy.Name:      agy.JudgeMinVersion,
	}
}

// judgeGate decides which AIs may write combined answers, as serve's API
// does: the settings' judge block, the tested versions and the judge
// folder inside the ask folder ("" without an ask folder, and then no AI
// writes).
func judgeGate(cfg config.Config) compares.Gate {
	g := compares.Gate{Settings: cfg.Judge, MinVersions: judgeMinVersions()}
	if ask, err := cfg.AskFolder(); err == nil {
		g.Folder = core.JudgeFolder(ask)
	}
	return g
}

// askOnlyAdapters are the AIs that only answer questions for now (Phase 2;
// their sessions come in Phase 3). A missing one is reported, not an error.
// With follow their tier models follow the newest model of their lines
// (#64) unless agent.json ask.noFollow; a command that shows or uses them
// once waits for the lists first (waitModels).
func askOnlyAdapters(cfg config.Config, follow bool) []core.Adapter {
	follow = follow && !cfg.Ask.NoFollow
	return []core.Adapter{
		codex.New(codex.Options{Path: cfg.CodexPath, Tiers: cfg.Ask.Tiers[codex.Name], Follow: follow}),
		opencode.New(opencode.Options{Path: cfg.OpenCodePath, Tiers: cfg.Ask.Tiers[opencode.Name], Follow: follow}),
		agy.New(agy.Options{Path: cfg.AgyPath, Tiers: cfg.Ask.Tiers[agy.Name], Follow: follow}),
	}
}

// modelWaiter is an adapter whose model list can be waited for (#64).
type modelWaiter interface {
	WaitModels(ctx context.Context)
}

// waitModels starts the model lists of the adapters (their Info does) and
// waits for them at most wait, for a command that runs once: serve's
// lists run behind the requests instead.
//
// The AIs are asked side by side and waitModels returns at wait whatever
// is still running (an Info bounds its own calls, which may outlast ctx;
// 2ho's 0.5.1 review). A command that calls it also calls stopReads when
// it returns, so no list outlives it.
func waitModels(ctx context.Context, adapters []core.Adapter, wait time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var wg sync.WaitGroup
	for _, a := range adapters {
		if w, ok := a.(modelWaiter); ok {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a.Info(ctx) // starts the list
				w.WaitModels(ctx)
			}()
		}
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// stopReads ends the model lists and usage reads a one-shot command
// started in the background, and waits for them a moment (later commands
// in the same process, the tests', may start new ones).
func stopReads() { core.EndUsageReads(3 * time.Second) }

// modelsWait bounds waitModels: a list takes a few seconds.
const modelsWait = 40 * time.Second

// foldersFrom rereads the allowed folders from the settings file, so
// `folders add` applies to a running server. A broken file keeps the last
// good list.
func foldersFrom(dir string, initial []config.Folder) func() []config.Folder {
	var mu sync.Mutex
	last := initial
	return func() []config.Folder {
		mu.Lock()
		defer mu.Unlock()
		if cfg, err := config.Load(dir); err == nil {
			last = cfg.Folders
		}
		return last
	}
}

func loadAdapter(dir string) (*claude.Adapter, error) {
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	return newAdapter(cfg)
}

func serve(dir string, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", 0, "port inside the Tailscale network (default from settings)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// N3: every session the agent starts inherits its rights.
	if claude.SelfElevated() {
		return errElevated()
	}
	cleanRemoved() // what an earlier uninstall left in the temp folder
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Port = *port
		if err := cfg.Validate(); err != nil {
			return err
		}
	}
	if agentRunning(cfg.Port) {
		if startedByService() {
			// An error would have systemd start it again every 5 seconds, until
			// one of them comes up right after a shutdown (R-176).
			say(os.Stderr, m("an agent already runs; the service has nothing to do", "에이전트가 이미 돌고 있어 서비스가 할 일이 없습니다"))
			return nil
		}
		return fail("an agent already runs with port %d; stop it first: askorus-agent shutdown",
			"포트 %d로 에이전트가 이미 돌고 있습니다. 먼저 끄세요: askorus-agent shutdown", cfg.Port)
	}
	detached := os.Getenv(detachedEnv) == "1" // openLog takes the mark away
	announce := os.Getenv(announceEnv) == "1" // not for the AI programs either
	os.Unsetenv(announceEnv)
	logger, closeLog, err := openLog(dir)
	if err != nil {
		return err
	}
	// The last update's record, then the Start menu shortcut and the
	// Settings › Apps entry of an agent an update or the one-line install
	// put in place (decision G).
	settleThenSync(dir, logger)
	if announce {
		logger.Info("started from Explorer or the Start menu")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	stopReq := listenStop(cfg.Port) // `askorus-agent shutdown`; also what marks the agent as running
	// An update from a phone ends this agent once the new program waits
	// to take over (#35, update_phone.go).
	handedOver := make(chan struct{})
	var handOverOnce sync.Once
	// However a stop goes, the process ends (R-174). Registered before the
	// node and the stores, so that their Close is inside the limit too.
	bound := &stopBound{limit: stopLimit, end: func(code int) {
		endProcess(code, func() {
			os.Remove(filepath.Join(dir, pidFile))
			os.Remove(filepath.Join(dir, nodeFile))
			logger.Error("stopping took too long; ending now")
		}, os.Exit)
	}}
	defer bound.finishAfter(func() { closeLog() })
	bound.beginWhenAsked(ctx, stopReq, handedOver)

	// The agent's own device on the person's Tailscale network (#57): the
	// only way phones reach the API, and what says who each request is from.
	host, _ := os.Hostname()
	node, err := startNode(dir, host)
	if err != nil {
		return fail("cannot start the agent's Tailscale node (%v)", "에이전트의 Tailscale 기기를 켜지 못했습니다 (%v)", err)
	}
	defer node.Close()
	watch := &nodeWatch{node: node, dir: dir, port: cfg.Port, logger: logger, out: os.Stderr, quiet: detached}
	defer os.Remove(filepath.Join(dir, nodeFile))

	store, err := devices.Open(dir)
	if err != nil {
		return err
	}
	hid, err := hidden.Open(dir)
	if err != nil {
		return err
	}
	adapter, err := newAdapter(cfg)
	if err != nil {
		return err
	}
	rec := newReconciler(dir, adapter, logger)
	adapter.OnServerState(func(folder string, st core.ServeStatus) {
		logger.Info("folder server", "folder", folder, "state", st.State, "restarts", st.Restarts, "err", claude.ServeLogReason(st))
	})
	// Without an ask folder asks are off; remote sessions still work.
	askFolder, err := cfg.AskFolder()
	if err != nil {
		logger.Error("no ask folder; asks are off", "err", err.Error())
		askFolder = ""
	}
	askOnly := askOnlyAdapters(cfg, true)
	// Photos sent with a question (#14) are kept in their own folder for a
	// few minutes. Without it questions still work, without photos.
	var photos *uploads.Store
	if askFolder != "" {
		// The errors name the folder, which holds the person's user name: the
		// log says only that photos are off.
		if folder, err := config.UploadsFolder(dir); err != nil {
			logger.Error("no uploads folder; photos are off")
		} else if photos, err = uploads.Open(folder); err != nil {
			logger.Error("the uploads folder cannot be used; photos are off")
			photos = nil
		} else {
			defer photos.Close()
		}
	}
	// Copies of the pictures AIs make (#14) wait in their own folder until
	// the phone has taken them. Without it the AIs make none.
	var madeStore *made.Store
	if askFolder != "" {
		if folder, err := config.MadeFolder(dir); err != nil {
			logger.Error("no made pictures folder; made pictures are off")
		} else if madeStore, err = made.Open(folder); err != nil {
			logger.Error("the made pictures folder cannot be used; made pictures are off")
			madeStore = nil
		} else {
			defer madeStore.Close()
		}
	}
	pairer := &pairing.Pairer{Dir: dir, Devices: store, Confirm: screenConfirm()}
	updater := newPhoneUpdater(dir, store, logger, func() { handOverOnce.Do(func() { close(handedOver) }) })
	// The taskbar icon, once it runs (below): the phone then points to it
	// instead of a terminal (#59, decision S).
	var icon *trayHost
	desktop := func() *api.DesktopInfo {
		if icon != nil && icon.up.Load() {
			return &api.DesktopInfo{Tray: true}
		}
		return nil
	}
	// How every side here disconnects a phone: its record, then its photos (#87).
	forget := api.Forget{Devices: store, Uploads: photos, Made: madeStore, Logger: logger}
	apiSrv := api.New(api.Options{
		Version:         version,
		Hostname:        host,
		Adapters:        append([]core.Adapter{adapter}, askOnly...),
		Devices:         store,
		Pairer:          pairer,
		Logger:          logger,
		Hosts:           watch.hosts,
		Owner:           watch.owner,
		HiddenFolders:   cfg.HiddenFolders,
		Hidden:          hid,
		Folders:         foldersFrom(dir, cfg.Folders),
		SetFolderServer: setFolderServer(dir),
		ApplyFolders:    rec.trigger,
		HistoryFolders:  historyFoldersOn(dir),
		AddFolder:       addFolder(dir),
		AskFolder:       askFolder,
		// Combined answers (P2-3): the writers run in <askFolder>\judge,
		// each only with a CLI as new as its one-off command was tested
		// with.
		Judge:            cfg.Judge,
		JudgeMinVersions: judgeMinVersions(),
		Refine:           refineOn,
		Uploads:          photos,
		Made:             madeStore,
		Updater:          updater,
		Desktop:          desktop,
	})
	// The API listens inside the tailnet only: no port is opened on the
	// PC's own addresses, not even 127.0.0.1.
	ln, err := node.Listen(cfg.Port)
	if err != nil {
		return fail("cannot listen on port %d of the Tailscale node (%v)", "Tailscale 기기의 포트 %d를 열 수 없습니다 (%v)", cfg.Port, err)
	}
	srv := api.HTTPServer(viaNode(node, apiSrv.Handler()))
	logger.Info("listening", "port", cfg.Port, "version", version)
	_ = config.WriteFileAtomic(filepath.Join(dir, pidFile), []byte(strconv.Itoa(os.Getpid())+"\n"))
	defer os.Remove(filepath.Join(dir, pidFile))
	say(os.Stderr, m("askorus-agent %s is running (Ctrl+C to stop)", "askorus-agent %s가 돌고 있습니다 (Ctrl+C로 멈춤)", version))
	watch.once(ctx) // says at once whether the PC is signed in to Tailscale
	if list, _ := store.List(); len(list) == 0 {
		say(os.Stderr, m("no paired phone yet: in the Askorus app tap this PC (a window on this PC asks), or run `askorus-agent pair` in another window",
			"아직 짝 맺은 폰이 없습니다. Askorus 앱에서 이 PC를 누르거나(이 PC 화면에 묻는 창이 뜹니다) 다른 창에서 `askorus-agent pair`를 실행하세요"))
	}

	go adapter.Warm(ctx)
	for _, a := range askOnly {
		go a.Info(ctx) // reads each version once, so the first phone request is fast
	}
	recCtx, stopRec := context.WithCancel(ctx)
	go rec.run(recCtx)
	go watch.run(recCtx)
	go awakeWatch(recCtx, dir, adapter, adapter, time.Minute)
	// A phone disconnected from another window (`devices revoke`) takes its
	// photos with it here too, as when the phone disconnects itself (#87).
	go watchRevoked(recCtx, store, forget, revokedEvery)
	// The taskbar icon (#59), on Windows in a session with a screen. Its
	// Quit stops the agent (decision K).
	quitReq := make(chan struct{})
	var quitOnce sync.Once
	trayCtx, stopTray := context.WithCancel(ctx)
	defer stopTray()
	if trayMayRun() {
		icon = startTray(trayCtx, &trayDeps{dir: dir, port: cfg.Port, announce: announce, logger: logger, watch: watch, store: store, forget: forget, pairer: pairer,
			adapters: append([]core.Adapter{adapter}, askOnly...), updater: updater, work: apiSrv,
			quit: func() { quitOnce.Do(func() { close(quitReq) }) }})
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	var serveErr error
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
			bound.begin(1)
		}
	case <-ctx.Done():
	case <-stopReq:
		logger.Info("stop requested")
	case <-handedOver:
		logger.Info("stopping for an update")
	case <-quitReq:
		logger.Info("quit from the taskbar icon")
	}
	logger.Info("stopping")
	// The icon goes first: it shows nothing true once the agent stops.
	stopTray()
	if icon != nil && !icon.waitUpTo(3*trayStopWait) {
		logger.Warn("tray: the icon did not stop in time; the agent stops without it")
	}
	bound.begin(0)
	stopHTTP(srv, requestsWait, logger)
	apiSrv.Close()                       // ends asks still running, with their AI processes
	core.StopUsageReads(3 * time.Second) // and the usage reads (R-147)
	// Folder servers end with the agent; Ctrl+C lets each clean up.
	stopRec()
	<-rec.done
	if n := len(adapter.ServerFolders()); n > 0 {
		say(os.Stderr, m("stopping %d folder servers…", "폴더 서버 %d개를 멈추는 중…", n))
		adapter.StopAllServers()
	}
	return serveErr
}

// Log file sizes (R-87): agent.log rolls over to agent.log.1 at logMax, so
// the two hold at most about twice that. background.out, the console of an
// agent run by `start`, rolls over when that start finds it past consoleMax.
const (
	logMax     = 5 << 20
	consoleMax = 1 << 20
)

// detachedEnv is set by `start` for the agent it runs in the background:
// its console goes to background.out, so the log lines go to agent.log only
// instead of twice.
const detachedEnv = "ASKORUS_DETACHED"

// openLog writes JSON lines to <dir>/logs/agent.log, and to stderr unless
// the agent runs detached.
func openLog(dir string) (*slog.Logger, func(), error) {
	logDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, nil, err
	}
	f, err := logx.OpenFile(filepath.Join(logDir, "agent.log"), logMax)
	if err != nil {
		return nil, nil, err
	}
	var w io.Writer = io.MultiWriter(os.Stderr, f)
	if os.Getenv(detachedEnv) == "1" {
		w = f
	}
	os.Unsetenv(detachedEnv) // not for the AI programs the agent runs
	return logx.New(w, slog.LevelInfo), func() { f.Close() }, nil
}

// PairURL is what the QR code holds. The app also opens it as a deep link.
// v=2 (#57): host is the agent's own Tailscale node and the app reaches it
// through its own node; a v=1 link named a `tailscale serve` address.
func PairURL(host string, port int, code string) string {
	q := url.Values{}
	q.Set("v", "2")
	q.Set("host", host)
	q.Set("port", strconv.Itoa(port))
	q.Set("code", code)
	return "askorus://pair?" + q.Encode()
}

func pair(dir string, args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	light := fs.Bool("light-terminal", false, "draw the QR code for a light terminal background")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if !agentRunning(cfg.Port) {
		return fail("the agent is not running; start it first: %s",
			"에이전트가 돌고 있지 않습니다. 먼저 켜세요: %s", howToStart())
	}
	node, ok := readNodeInfo(dir)
	if !ok || !node.signedIn() {
		return fail("this PC is not signed in to Tailscale yet, so phones cannot reach it; run: %s",
			"이 PC가 아직 Tailscale에 로그인되지 않아 폰에서 닿을 수 없습니다. 실행하세요: %s", howToLogin())
	}
	// A click in a classic console window must not freeze the question (#37).
	defer holdConsole()()

	// The window must not outlive this command (#58): it takes a phone
	// without a question. A closed terminal (SIGHUP; on Windows the close of
	// the console arrives as SIGTERM) ends it like Ctrl+C, and so does a
	// stop from outside.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	host, port := node.Name, node.Port

	code, w, err := pairing.Open(dir, time.Now())
	if err != nil {
		return err
	}
	defer pairing.CloseWindow(dir, w.ID)
	// A command that is killed closes nothing. So it says every second that
	// it runs, and the agent lets a phone in by this window only while it
	// hears that.
	alive, err := pairing.KeepAlive(dir)
	if err != nil {
		return err
	}
	defer alive()
	link := PairURL(host, port, code)
	say(out, m("Pairing window open. In the Askorus app on your phone (signed in to the same Tailscale account), open 'Pair with a PC' and tap this PC: it is taken at once, with no question here.",
		"짝 맺기 창을 열었습니다. 폰의 Askorus 앱에서(같은 Tailscale 계정으로 로그인) 'PC와 짝 맺기'를 열고 이 PC를 누르세요. 여기서 묻지 않고 바로 받습니다."))
	scan := m("If the PC is not listed there, scan this instead:", "거기에 이 PC가 안 보이면 이 QR을 찍으세요:")
	pngPath := filepath.Join(dir, "pairing-qr.png")
	if png, err := qrPNG(link); err == nil && os.WriteFile(pngPath, png, 0o600) == nil {
		defer os.Remove(pngPath)
	} else {
		pngPath = ""
	}

	say(out, scan)
	fmt.Fprintln(out)
	if err := printQR(out, link, !*light); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nPC:                %s (port / 포트 %d, Tailscale account / 계정 %s)\n", host, port, node.Owner)

	fmt.Fprintf(out, "Link / 링크:       %s\n", link)
	fmt.Fprintf(out, "Code / 코드:       %s\n", groupCode(code))
	if pngPath != "" {
		fmt.Fprintf(out, "Image / 이미지:    %s\n", pngPath)
	}
	if clipboardSupported() {
		fmt.Fprintf(out, "Copy / 복사:       type c, then Enter: the link goes to the clipboard / c를 누르고 Enter: 링크를 클립보드에 복사\n")
	}
	expires := w.ExpiresAt.Local().Format("15:04:05")
	fmt.Fprintf(out, "Expires / 만료:    %s (Ctrl+C to cancel / Ctrl+C로 취소)\n\n", expires)

	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	// Lines typed before a phone asks: "c" copies the link (R-95), anything
	// else is dropped. An answer counts only once the question is on the
	// screen, so a stray Enter while waiting no longer refuses the phone.
	waiting := (<-chan string)(lines)
	for {
		select {
		case <-ctx.Done():
			say(out, m("cancelled", "취소했습니다"))
			return nil
		case line, ok := <-waiting:
			if !ok {
				waiting = nil // the input ended; decide still sees it ended
			} else {
				waitingLine(line, link, out)
			}
		case <-tick.C:
		}
		if req, ok := pairing.PendingRequest(dir, w.ID); ok {
			return decide(ctx, dir, w.ID, req, lines, out)
		}
		if res, ok := pairing.ResultFor(dir, w.ID); ok {
			return reportResult(res, out)
		}
		if !pairing.WindowOpen(dir, w.ID) {
			return fail("the pairing window was closed (too many wrong codes, or another pair window was opened); run pair again",
				"짝 맺기 창이 닫혔습니다 (틀린 코드가 너무 많았거나 다른 pair 창을 열었습니다). pair를 다시 실행하세요")
		}
		if time.Now().After(w.ExpiresAt) {
			return fail("the pairing window expired (5 minutes); run pair again", "짝 맺기 창이 만료됐습니다 (5분). pair를 다시 실행하세요")
		}
	}
}

// copyLink puts the pairing link on the clipboard; a variable so a test
// can stand in for the clipboard.
var copyLink = clipboardWrite

// waitingLine handles one line typed while pair waits for a phone: "c" (or
// the Korean keyboard's letter on that key) copies the link.
func waitingLine(line, link string, out io.Writer) {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "c", "ㅊ":
	default:
		return
	}
	if !clipboardSupported() {
		return
	}
	if err := copyLink(link); err != nil {
		say(out, m("could not copy the link: %v", "링크를 복사하지 못했습니다: %v", err))
		return
	}
	say(out, m("copied the link to the clipboard", "링크를 클립보드에 복사했습니다"))
}

func decide(ctx context.Context, dir, id string, req pairing.Request, lines <-chan string, out io.Writer) error {
	say(out, m("Allow %q to connect? (Tailscale account %s, address %s)",
		"%q 기기의 연결을 허용할까요? (Tailscale 계정 %s, 주소 %s)", req.DeviceName, req.Login, req.RemoteIP))
	yesNoPrompt(out, m("Type y and press Enter to allow it. Just Enter refuses.",
		"허용하려면 y를 누르고 Enter, 거절하려면 그냥 Enter를 누르세요."))
	var answer string
	select {
	case <-ctx.Done():
		pairing.Decide(dir, id, false)
		fmt.Fprintln(out)
		say(out, m("cancelled", "취소했습니다"))
		return nil
	case line, ok := <-lines:
		if !ok {
			fmt.Fprintln(out)
			say(out, m("(no input)", "(입력 없음)"))
		}
		answer = normalizeAnswer(line)
	}
	allow := yesAnswers[answer]
	if !allow && answer != "" && !noAnswers[answer] {
		say(out, m("(%q is not y; refusing)", "(%q는 y가 아니라서 거절합니다)", answer))
	}
	if err := pairing.Decide(dir, id, allow); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if res, ok := pairing.ResultFor(dir, id); ok {
			return reportResult(res, out)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fail("the agent did not confirm; check `askorus-agent devices`",
		"에이전트가 결과를 알려 주지 않았습니다. `askorus-agent devices`로 확인하세요")
}

// yesNoPrompt says how to answer on a line of its own first, then the
// [y/N] the answer is typed after (#37): a line that does not end yet can
// stay hidden when the output goes through a pipe, and the capital N
// alone ('Enter means no') is a convention people outside the command
// line do not know.
func yesNoPrompt(out io.Writer, how msg) {
	say(out, how)
	fmt.Fprint(out, "[y/N]: ")
}

var (
	yesAnswers = map[string]bool{"y": true, "yes": true, "예": true, "네": true}
	noAnswers  = map[string]bool{"n": true, "no": true, "아니오": true, "아니요": true}
)

func reportResult(res pairing.Result, out io.Writer) error {
	if res.OK && res.Match != "" {
		// It came in without a question: the two digits say whether it is the phone in the person's hand.
		say(out, m("Paired %s, number %s (id %s). The phone shows the same number. If this is not your phone: askorus-agent devices revoke %[3]s",
			"%s 기기와 짝을 맺었습니다. 숫자 %s (id %s). 폰에 같은 숫자가 보입니다. 내 폰이 아니면: askorus-agent devices revoke %[3]s", res.DeviceName, res.Match, res.DeviceID))
		return nil
	}
	if res.OK {
		say(out, m("Paired %s (id %s). Disconnect it any time with: askorus-agent devices revoke %[2]s",
			"%s 기기와 짝을 맺었습니다 (id %s). 끊으려면 언제든: askorus-agent devices revoke %[2]s", res.DeviceName, res.DeviceID))
		return nil
	}
	switch res.Reason {
	case "denied":
		say(out, m("Refused. The phone was not paired.", "거절했습니다. 폰과 짝을 맺지 않았습니다."))
		return nil
	case "timeout":
		return fail("no answer in time; run pair again", "제때 답이 없었습니다. pair를 다시 실행하세요")
	}
	return fail("pairing failed (%s)", "짝 맺기에 실패했습니다 (%s)", res.Reason)
}

// normalizeAnswer lowercases a y/N answer. PowerShell pipes can start the
// input with a byte order mark.
func normalizeAnswer(line string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, string(rune(0xFEFF)))))
}

func groupCode(code string) string {
	var parts []string
	for len(code) > 4 {
		parts = append(parts, code[:4])
		code = code[4:]
	}
	return strings.Join(append(parts, code), "-")
}

// sessionFilter is the CLI sessions filter: the settings' hidden folders
// and, like GET /v1/sessions, the judge folder inside the ask folder
// (P2-3), where only the one-off calls run. The settings' list is never
// appended to.
func sessionFilter(cfg config.Config, q, folder string) core.Filter {
	f := core.Filter{Query: q, Folder: folder, Hidden: cfg.HiddenFolders}
	if ask, err := cfg.AskFolder(); err == nil {
		if jf := core.JudgeFolder(ask); jf != "" {
			f.Hidden = slices.Concat(cfg.HiddenFolders, []string{jf})
		}
	}
	return f
}

func sessions(dir string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
	state := fs.String("state", "", "comma-separated states: running,stopped,terminal,history,unknown")
	q := fs.String("q", "", "search title, name and last prompt")
	folder := fs.String("folder", "", "only sessions in this folder or below")
	asJSON := fs.Bool("json", false, "print JSON like GET /v1/sessions")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	adapter, err := newAdapter(cfg)
	if err != nil {
		return err
	}
	f := sessionFilter(cfg, *q, *folder)
	if hid, err := hidden.Open(dir); err == nil {
		f.HiddenIDs = hid.Set()
	}
	if *state != "" {
		for _, s := range strings.Split(*state, ",") {
			st := core.State(strings.TrimSpace(s))
			if !core.ValidState(st) {
				return fail("unknown state %q", "모르는 상태 %q입니다", s)
			}
			f.States = append(f.States, st)
		}
	}
	start := time.Now()
	res, err := adapter.ListSessions(context.Background())
	if err != nil {
		return err
	}
	list := f.Apply(res.Sessions)
	took := time.Since(start)

	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(api.SessionsResponse{Sessions: list, Warnings: append([]string{}, res.Warnings...)})
	}
	// Korean column names go on their own line: tabwriter counts a Hangul
	// character as one column although terminals draw it two wide.
	fmt.Fprintln(out, "(상태 · 마지막 활동 · 제목 · 폴더 / running 실행 중, stopped 멈춤, terminal 터미널, history 기록만)")
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATE\tLAST ACTIVE\tTITLE\tFOLDER")
	for _, s := range list {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.State, s.LastActive.Local().Format("2006-01-02 15:04"), short(s.Title, 40), s.Folder)
	}
	tw.Flush()
	fmt.Fprintln(out)
	summary := m("%d sessions in %d ms", "세션 %d개, %dms", len(list), took.Milliseconds())
	if len(res.Warnings) > 0 {
		w := strings.Join(res.Warnings, ", ")
		summary.en += " (warnings: " + w + ")"
		summary.ko += " (경고: " + w + ")"
	}
	say(out, summary)
	return nil
}

func info(dir string, out io.Writer) error {
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	adapter, err := newAdapter(cfg)
	if err != nil {
		return err
	}
	adapters := append([]core.Adapter{adapter}, askOnlyAdapters(cfg, true)...)
	defer stopReads()
	waitModels(context.Background(), adapters, modelsWait)
	return printInfo(context.Background(), adapters, judgeGate(cfg), out)
}

// printInfo prints every AI's Info as GET /v1/info's agents shows it:
// with its ask tiers, and synthesize for an AI that writes combined
// answers (compares.Announce, as the API).
func printInfo(ctx context.Context, adapters []core.Adapter, g compares.Gate, out io.Writer) error {
	infos, _ := compares.Announce(ctx, adapters, g)
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(infos)
}

// errElevated refuses to run as administrator: what the agent starts
// would get full rights (N3).
func errElevated() error {
	return fail("refusing to run as administrator: sessions started from here would get full rights. Start the agent from a normal terminal",
		"관리자 권한으로는 실행하지 않습니다. 여기서 켠 세션이 모든 권한을 갖게 됩니다. 일반 터미널에서 에이전트를 켜세요")
}

func devicesCmd(dir string, args []string, out io.Writer) error {
	store, err := devices.Open(dir)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		list, err := store.List()
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "(id · 이름 · 짝 맺은 때 · 에이전트 업데이트)")
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tPAIRED\tUPDATE")
		for _, d := range list {
			upd := "on"
			if d.NoUpdate {
				upd = "off"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", d.ID, d.Name, d.CreatedAt.Local().Format("2006-01-02 15:04"), upd)
		}
		return tw.Flush()
	case "update":
		// Whether this phone may update the agent (#35); every paired phone may by default.
		if len(args) != 3 || (args[2] != "on" && args[2] != "off") {
			return fail("usage: askorus-agent devices update ID|NAME on|off", "사용법: askorus-agent devices update ID|이름 on|off")
		}
		d, err := store.SetUpdate(args[1], args[2] == "on")
		if errors.Is(err, devices.ErrNotFound) {
			return fail("no device %q", "%q 기기가 없습니다", args[1])
		}
		if err != nil {
			return err
		}
		if d.NoUpdate {
			say(out, m("%s (%s) can no longer update this PC's agent", "%s (%s) 폰은 이제 이 PC의 에이전트를 업데이트할 수 없습니다", d.Name, d.ID))
		} else {
			say(out, m("%s (%s) can update this PC's agent", "%s (%s) 폰이 이 PC의 에이전트를 업데이트할 수 있습니다", d.Name, d.ID))
		}
		return nil
	case "revoke":
		if len(args) != 2 {
			return fail("usage: askorus-agent devices revoke ID|NAME", "사용법: askorus-agent devices revoke ID|이름")
		}
		// The same disconnect as the phone's own (#87). This command keeps no
		// photos: the running agent holds them and drops the device's
		// photos when it sees the device gone (watchRevoked); an agent that
		// is not running keeps none.
		d, err := api.Forget{Devices: store}.Revoke(args[1])
		if errors.Is(err, devices.ErrNotFound) {
			return fail("no device %q", "%q 기기가 없습니다", args[1])
		}
		if err != nil {
			return err
		}
		say(out, m("revoked %s (%s)", "%s 기기의 연결을 끊었습니다 (%s)", d.Name, d.ID))
		// A folder that phone kept open stays open (R-103, #45): it is a
		// setting of this PC, and Claude's own apps reach it, not Askorus.
		if n := keptOpen(dir); n > 0 {
			say(out, m("%d folder(s) are still kept open for Claude's apps (see: askorus-agent folders). If that phone is lost, turn them off and sign that phone out of your Claude account too.",
				"열어 둔 폴더 %d개는 그대로 켜져 있습니다 (보기: askorus-agent folders). 폰을 잃어버렸다면 폴더를 끄고, Claude 계정에서도 그 폰을 로그아웃하세요.", n))
		}
		return nil
	}
	return fail("unknown devices command %q", "모르는 devices 명령 %q입니다", args[0])
}

func short(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// keptOpen is how many folders have a server kept open in the settings.
func keptOpen(dir string) int {
	cfg, err := config.Load(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range cfg.Folders {
		if f.Server.Enabled {
			n++
		}
	}
	return n
}
