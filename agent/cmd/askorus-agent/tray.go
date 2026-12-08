package main

// The taskbar icon (#59, Phase 1 plan part 29): serve runs it as a child
// process, `askorus-agent tray-ui`, and talks to it over the child's
// standard input and output only (no socket, no port). The icon draws;
// serve does the work: it sends what to show (package tray's Snapshot) and
// checks and carries out what the person chose there.
//
// The child is not inside serve on purpose: in the 11-22 probe a bug of an
// icon inside the agent killed the agent, after an update had written that
// it was done, so it could not be rolled back. A child that dies is
// started again after a while; one that keeps dying is left off, and
// check says so.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// trayUIArg is the hidden command of the icon's process.
const trayUIArg = "tray-ui"

// The icon's restarts (part 29): a child that ends while serve runs is
// started again after trayRetry; more than trayDeathsMax ends within
// trayDeathWindow and serve leaves it off until it starts again or the icon
// is turned off and on.
var (
	trayRetry       = 30 * time.Second
	trayDeathWindow = 10 * time.Minute
	trayDeathsMax   = 3
	trayTick        = 2 * time.Second
	// trayResend sends the snapshot again even when nothing changed, so
	// expiry the icon judges by Now stays right.
	trayResend = time.Minute
)

// trayStoppedFile is left in the agent's folder while serve has given the
// icon up; check reads it.
const trayStoppedFile = "tray-stopped"

// Test switches (docs/testing.md), taken only in a run without the
// Tailscale node: ASKORUS_TEST_TRAY=headless runs the icon as `tray-ui
// -headless` (no window, see trayheadless.go) even though such a run has
// no icon otherwise, and ASKORUS_TEST_TRAY_RETRY_MS shortens trayRetry.
const (
	testTrayEnv      = "ASKORUS_TEST_TRAY"
	testTrayRetryEnv = "ASKORUS_TEST_TRAY_RETRY_MS"
)

func testTrayHeadless() bool {
	return os.Getenv(noNodeEnv) == "1" && os.Getenv(testTrayEnv) == "headless"
}

// trayChild is a running icon process.
type trayChild interface {
	// Send writes one line to the icon.
	Send(line []byte) error
	// Lines are the icon's lines; closed when its output ends.
	Lines() <-chan []byte
	// Done is closed when the process has ended.
	Done() <-chan struct{}
	// Stop ends the icon: its input closes (it takes the icon away and
	// ends), and after a while it is ended.
	Stop()
	PID() int
	// NoScreen says the ended icon found no screen to show itself on
	// (trayExitNoScreen): it is not started again.
	NoScreen() bool
}

// trayHost runs the icon for serve.
type trayHost struct {
	dir    string
	logger *slog.Logger
	// wanted says whether the icon should run now (the setting, and a
	// session with a screen).
	wanted func() bool
	spawn  func() (trayChild, error)
	// snapshot is what the icon shows now.
	snapshot func() tray.Snapshot
	// act carries out a checked request; it may take a while (it runs on
	// its own goroutine) and tells the person through the host.
	act func(h *trayHost, r tray.Request)
	// due shows with show what the icon tells by itself now, each thing
	// once (nil: nothing). show says whether the balloon was sent; answer
	// is called later with true once the icon says Windows took it, or
	// with false when no answer can come (the icon ended), #89 second
	// review.
	due  func(s tray.Snapshot, show func(n tray.Notice, answer func(shown bool)) bool)
	now  func() time.Time
	kick chan struct{}
	out  chan trayOut
	done chan struct{}

	// announce: the agent was started from Explorer or the Start menu
	// (PR-5), so the first icon says it runs when the setup is done.
	announce bool

	// up: an icon runs now (/v1/info's desktop.tray, decision S).
	up atomic.Bool

	mu        sync.Mutex
	busy      map[string]bool // requests being carried out, by Do
	lastCheck time.Time       // when the last update-check was taken
	lastRead  time.Time       // when the last ai-read was taken
}

func newTrayHost(dir string, logger *slog.Logger) *trayHost {
	return &trayHost{dir: dir, logger: logger, now: time.Now,
		kick: make(chan struct{}, 1), out: make(chan trayOut, 8), done: make(chan struct{}), busy: map[string]bool{}}
}

// trayOut is a line for the icon, and for a balloon what to do with the
// icon's answer (nil: nothing): true once Windows took it, false when no
// answer comes (dropped, or the icon ended).
type trayOut struct {
	m      tray.ToIcon
	answer func(shown bool)
}

// trayAcksMax is the most balloons that wait for the icon's answer; an
// icon that never answers does not make the list grow.
const trayAcksMax = 64

// refresh sends the snapshot soon (after a request changed something).
func (h *trayHost) refresh() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

// tell sends the icon a balloon or a link to open.
func (h *trayHost) tell(m tray.ToIcon) { h.tellThen(m, nil) }

// tellThen sends m, a balloon, and gives answer the icon's answer.
func (h *trayHost) tellThen(m tray.ToIcon, answer func(shown bool)) {
	select {
	case h.out <- trayOut{m: m, answer: answer}:
	default:
		if answer != nil {
			answer(false)
		}
	}
}

// note is a balloon in the icon's language.
func (h *trayHost) note(kind, arg string) { h.noteThen(kind, arg, nil) }

// noteThen is note, with the icon's answer.
func (h *trayHost) noteThen(kind, arg string, answer func(shown bool)) {
	h.tellThen(tray.ToIcon{Type: tray.TypeNotify, Notice: noticePtr(tray.Note(h.snapshot().Lang, kind, arg))}, answer)
}

func noticePtr(n tray.Notice) *tray.Notice { return &n }

// run keeps the icon going until ctx ends, then stops it.
func (h *trayHost) run(ctx context.Context) {
	defer close(h.done)
	os.Remove(filepath.Join(h.dir, trayStoppedFile))
	var (
		child    trayChild
		lines    <-chan []byte // child's, until they end
		deaths   []time.Time
		gaveUp   bool
		next     time.Time // no start before
		last     []byte    // the last snapshot sent, without its time
		lastSent time.Time
		opened   bool // the first icon of this run has come up
		// acks are the balloons sent to this icon that wait for its
		// answer, by ID; an icon that ends takes them with it (told again
		// the next time, #89 second review).
		acks = map[string]func(bool){}
		seq  uint64
	)
	// unanswered: no answer comes for the balloons waiting.
	unanswered := func() {
		for _, f := range acks {
			go f(false)
		}
		clear(acks)
	}
	tick := time.NewTicker(trayTick)
	defer tick.Stop()
	stop := func() {
		if child != nil {
			child.Stop()
			child, lines = nil, nil
		}
		h.up.Store(false)
		unanswered()
	}
	// notify sends m; answer waits for the icon's answer.
	notify := func(m tray.ToIcon, answer func(bool)) bool {
		if child == nil {
			if answer != nil {
				go answer(false)
			}
			return false
		}
		if answer != nil {
			if len(acks) >= trayAcksMax {
				unanswered()
			}
			seq++
			m.ID = strconv.FormatUint(seq, 10)
			acks[m.ID] = answer
		}
		b, err := tray.EncodeToIcon(m)
		if err == nil && child.Send(b) == nil {
			return true
		}
		if answer != nil {
			delete(acks, m.ID)
			go answer(false)
		}
		return false
	}
	defer stop()
	send := func(force bool) {
		if child == nil {
			return
		}
		s := h.snapshot()
		// The balloons after the state, while an icon is there to show
		// them (what it could not show is told when one is).
		defer func() {
			if h.due == nil || child == nil {
				return
			}
			h.due(s, func(n tray.Notice, answer func(bool)) bool {
				return notify(tray.ToIcon{Type: tray.TypeNotify, Notice: noticePtr(n)}, answer)
			})
		}()
		key := s
		key.Now = time.Time{}
		k, _ := tray.EncodeToIcon(tray.ToIcon{Type: tray.TypeState, State: &key})
		if !force && bytes.Equal(k, last) && h.now().Sub(lastSent) < trayResend {
			return
		}
		b, err := tray.EncodeToIcon(tray.ToIcon{Type: tray.TypeState, State: &s})
		if err != nil {
			h.logger.Warn("tray: state not sent", "err", err.Error())
			return
		}
		if err := child.Send(b); err == nil {
			last, lastSent = k, h.now()
		}
	}
	for {
		if !h.wanted() {
			stop()
			deaths, next = nil, time.Time{}
			if gaveUp {
				gaveUp = false
				os.Remove(filepath.Join(h.dir, trayStoppedFile))
			}
		} else if child == nil && !gaveUp && !h.now().Before(next) {
			c, err := h.spawn()
			if err != nil {
				h.logger.Warn("tray: icon not started", "err", err.Error())
				next = h.now().Add(trayRetry)
			} else {
				child, lines, last = c, c.Lines(), nil
				h.up.Store(true)
				h.logger.Info("tray: icon started", "pid", c.PID())
				send(true)
				// The setup window opens by itself when the agent starts
				// before the setup is done (part 29); not again when the
				// icon is started again.
				if !opened {
					opened = true
					first := tray.ToIcon{Type: tray.TypeShowSetup}
					if s := h.snapshot(); s.SetupDone {
						first = tray.ToIcon{}
						if h.announce {
							first = tray.ToIcon{Type: tray.TypeNotify, Notice: noticePtr(tray.Note(s.Lang, tray.NoteStarted, ""))}
						}
					}
					if first.Type != "" {
						if b, err := tray.EncodeToIcon(first); err == nil {
							_ = child.Send(b)
						}
					}
				}
			}
		}
		var ended <-chan struct{}
		if child != nil {
			ended = child.Done()
		}
		select {
		case <-ctx.Done():
			return
		case line, ok := <-lines:
			if !ok {
				lines = nil
				continue
			}
			r, err := tray.DecodeRequest(line)
			if err != nil {
				h.logger.Warn("tray: request refused", "err", err.Error())
				continue
			}
			if r.Do == tray.DoShown {
				// Not a choice of the person: the answer to a balloon.
				if f := acks[r.Arg]; f != nil {
					delete(acks, r.Arg)
					go f(true)
				}
				continue
			}
			if why := h.take(r); why != "" {
				h.logger.Info("tray: request dropped", "do", r.Do, "why", why)
				continue
			}
			h.logger.Info("tray: request", "do", r.Do)
			go func() {
				defer h.release(r)
				h.act(h, r)
				h.refresh()
			}()
		case <-ended:
			now := h.now()
			if child.NoScreen() {
				h.logger.Info("tray: no screen in this session; no icon")
				child, lines, gaveUp = nil, nil, true
				h.up.Store(false)
				unanswered()
				continue
			}
			h.logger.Warn("tray: the icon ended", "pid", child.PID())
			child, lines = nil, nil
			h.up.Store(false)
			unanswered()
			deaths = append(deaths, now)
			for len(deaths) > 0 && now.Sub(deaths[0]) > trayDeathWindow {
				deaths = deaths[1:]
			}
			if len(deaths) > trayDeathsMax {
				gaveUp = true
				h.logger.Error("tray: the icon ended too often; it stays off until the agent starts again", "ends", len(deaths))
				_ = config.WriteFileAtomic(filepath.Join(h.dir, trayStoppedFile), []byte(now.UTC().Format(time.RFC3339)+"\n"))
			} else {
				next = now.Add(trayRetry)
			}
		case o := <-h.out:
			notify(o.m, o.answer)
		case <-h.kick:
			send(true)
		case <-tick.C:
			send(false)
		}
	}
}

// wait waits for run to have stopped the icon.
func (h *trayHost) wait() { <-h.done }

// waitUpTo waits for run to have stopped the icon, but not longer than d:
// the agent ends whatever its icon does (R-206).
func (h *trayHost) waitUpTo(d time.Duration) bool {
	select {
	case <-h.done:
		return true
	case <-time.After(d):
		return false
	}
}

// trayCheckGap is the least time between two update-checks from the icon:
// each asks GitHub now (R-207).
var trayCheckGap = 10 * time.Second

// trayReadGap is the least time between two ai-reads from the icon.
var trayReadGap = 3 * time.Second

// take says why r is not carried out now ("" when it is): one request of a
// kind at a time, so a broken icon cannot start the same work over and over
// and Start at sign-in on and off never race (R-207).
func (h *trayHost) take(r tray.Request) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.busy[r.Do] {
		return "the same request is under way"
	}
	if r.Do == tray.DoAIRead {
		// The setup window shown again and again reads the AIs once a while.
		now := h.now()
		if !h.lastRead.IsZero() && now.Sub(h.lastRead) >= 0 && now.Sub(h.lastRead) < trayReadGap {
			return "read a moment ago"
		}
		h.lastRead = now
	}
	if r.Do == tray.DoUpdateCheck {
		now := h.now()
		if !h.lastCheck.IsZero() && now.Sub(h.lastCheck) >= 0 && now.Sub(h.lastCheck) < trayCheckGap {
			return "checked a moment ago"
		}
		h.lastCheck = now
	}
	h.busy[r.Do] = true
	return ""
}

func (h *trayHost) release(r tray.Request) {
	h.mu.Lock()
	delete(h.busy, r.Do)
	h.mu.Unlock()
}

// trayStopped is when serve gave the icon up, if it has.
func trayStopped(dir string) (time.Time, bool) {
	b, err := os.ReadFile(filepath.Join(dir, trayStoppedFile))
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return t, err == nil
}

// The icon process's pipes (R-206, R-208). An icon that is alive but does
// not read never holds serve up: lines to it wait in a short queue and are
// dropped when it is full, a line it does not take within trayWriteLimit
// ends it, and Stop ends it after trayStopWait at the latest.
var (
	trayWriteLimit = 5 * time.Second
	trayStopWait   = 3 * time.Second
)

// trayQueue is how many lines wait for the icon.
const trayQueue = 16

// errTrayFull is a line dropped because the icon has not taken the ones
// before it.
var errTrayFull = errors.New("the icon takes no lines")

// procChild is a trayChild that is a real process.
type procChild struct {
	pid   int
	queue chan []byte
	lines chan []byte
	quit  chan struct{} // closed by Stop
	done  chan struct{} // closed once the process has ended and its pipes are read
	kill  func()
	code  atomic.Int32 // the exit code, once done
	once  sync.Once
}

// startTrayProcess runs this program as the icon.
func startTrayProcess(logger *slog.Logger, headless bool) (trayChild, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{trayUIArg}
	if headless {
		args = append(args, "-headless")
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = trayProcAttr()
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	errOut, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	wait := func() int {
		_ = cmd.Wait()
		if cmd.ProcessState == nil {
			return -1
		}
		return cmd.ProcessState.ExitCode()
	}
	return newProcChild(cmd.Process.Pid, in, out, errOut, func() { _ = cmd.Process.Kill() }, wait, logger), nil
}

// newProcChild runs the pipes of a started icon process. wait waits for
// the process's end and gives its exit code; it is called only once both
// outputs are read to their end, as os/exec asks.
func newProcChild(pid int, in io.WriteCloser, out, errOut io.Reader, kill func(), wait func() int, logger *slog.Logger) *procChild {
	c := &procChild{pid: pid, queue: make(chan []byte, trayQueue), lines: make(chan []byte, 8),
		quit: make(chan struct{}), done: make(chan struct{}), kill: kill}
	var readers sync.WaitGroup
	readers.Add(2)
	go c.write(in)
	go func() {
		defer readers.Done()
		defer close(c.lines)
		lr := tray.NewLineReader(out, tray.MaxRequestLine)
		for {
			line, err := lr.Next()
			if err != nil {
				return
			}
			select {
			case c.lines <- append([]byte(nil), line...):
			case <-c.quit:
				// No one takes them any more: read on to the end, so the
				// icon is never stuck on a full pipe while it ends.
				_, _ = io.Copy(io.Discard, out)
				return
			}
		}
	}()
	go func() {
		defer readers.Done()
		// What the icon says about itself goes to the agent's log, cut
		// short: it never holds a link or an account.
		lr := tray.NewLineReader(errOut, 4096)
		for {
			line, err := lr.Next()
			if err != nil {
				_, _ = io.Copy(io.Discard, errOut)
				return
			}
			logger.Warn("tray: the icon says", "line", short(string(line), 200))
		}
	}()
	go func() {
		readers.Wait()
		c.code.Store(int32(wait()))
		close(c.done)
	}()
	return c
}

// write is the only writer of the icon's input. It closes the input when
// the icon is to stop (the icon then ends by itself), and ends an icon that
// does not take a line in time.
func (c *procChild) write(in io.WriteCloser) {
	defer in.Close()
	for {
		select {
		case <-c.quit:
			return
		case <-c.done:
			return
		case line := <-c.queue:
			t := time.AfterFunc(trayWriteLimit, c.kill)
			_, err := in.Write(line)
			t.Stop()
			if err != nil {
				return
			}
		}
	}
}

// Send never waits: a line that does not fit in the queue is dropped (the
// next snapshot says it all again).
func (c *procChild) Send(line []byte) error {
	select {
	case <-c.done:
		return io.ErrClosedPipe
	default:
	}
	select {
	case c.queue <- append([]byte(nil), line...):
		return nil
	default:
		return errTrayFull
	}
}

func (c *procChild) Lines() <-chan []byte  { return c.lines }
func (c *procChild) Done() <-chan struct{} { return c.done }
func (c *procChild) PID() int              { return c.pid }

func (c *procChild) NoScreen() bool {
	select {
	case <-c.done:
		return c.code.Load() == trayExitNoScreen
	default:
		return false
	}
}

// Stop closes the icon's input and waits for it to end; one that does not
// end in time is ended. It returns within twice trayStopWait whatever the
// icon does.
func (c *procChild) Stop() {
	c.once.Do(func() { close(c.quit) })
	select {
	case <-c.done:
		return
	case <-time.After(trayStopWait):
	}
	c.kill()
	select {
	case <-c.done:
	case <-time.After(trayStopWait):
	}
}

// errNoShowSetup is a tray show with no agent here that has an icon.
var errNoShowSetup = errors.New("no running agent with a taskbar icon in this Windows session")

// trayCmd is `askorus-agent tray on | off | status | show`.
func trayCmd(dir string, args []string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off" && args[0] != "status" && args[0] != "show") {
		return fail("usage: askorus-agent tray on | off | status | show", "사용법: askorus-agent tray on | off | status | show")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	switch args[0] {
	case "show":
		if !traySupported() {
			return fail("the taskbar icon and its setup window are for Windows only", "작업표시줄 아이콘과 설정 도우미는 Windows에만 있습니다")
		}
		if !cfg.TrayOn() {
			return fail("the taskbar icon is off, and the setup window comes with it: askorus-agent tray on", "작업표시줄 아이콘이 꺼져 있어 설정 도우미도 열 수 없습니다: askorus-agent tray on")
		}
		if err := signalShowSetup(dir, cfg.Port); err != nil {
			return fail("no running agent with a taskbar icon here (askorus-agent start)", "아이콘이 있는 에이전트가 돌고 있지 않습니다 (askorus-agent start)")
		}
		say(out, m("the setup window opens on this PC's screen", "이 PC 화면에 설정 도우미가 열립니다"))
		return nil
	case "on", "off":
		on := args[0] == "on"
		cfg.Tray = &on
		if err := config.Save(dir, cfg); err != nil {
			return err
		}
		if on {
			say(out, m("the taskbar icon is on: a running agent shows it in a few seconds", "작업표시줄 아이콘을 켰습니다. 돌고 있는 에이전트가 몇 초 안에 보입니다"))
		} else {
			say(out, m("the taskbar icon is off: a running agent takes it away in a few seconds", "작업표시줄 아이콘을 껐습니다. 돌고 있는 에이전트가 몇 초 안에 없앱니다"))
		}
	default:
		if cfg.TrayOn() {
			say(out, m("on", "켜짐"))
		} else {
			say(out, m("off", "꺼짐"))
		}
		if l, ok := trayLine(dir, cfg); ok {
			say(out, l)
		}
	}
	if !traySupported() {
		say(out, m("the taskbar icon is for Windows only; on this system the agent works from the terminal", "작업표시줄 아이콘은 Windows에만 있습니다. 이 시스템에서는 터미널에서 씁니다"))
	}
	return nil
}

// trayLine is what check says of the icon when something is off.
func trayLine(dir string, cfg config.Config) (msg, bool) {
	if !traySupported() {
		return msg{}, false
	}
	if !cfg.TrayOn() {
		return m("the taskbar icon is off: askorus-agent tray on", "작업표시줄 아이콘이 꺼져 있습니다: askorus-agent tray on"), true
	}
	if at, ok := trayStopped(dir); ok && agentRunning(cfg.Port) {
		return m("the taskbar icon ended %d times in %d minutes (%s) and the agent left it off; the agent itself runs. agent.log in the logs folder says why. It comes back when the agent starts again, or with askorus-agent tray off and then tray on",
			"작업표시줄 아이콘이 %[2]d분 안에 %[1]d번 끝나(%[3]s) 에이전트가 다시 띄우지 않았습니다. 에이전트는 돌고 있습니다. 까닭은 기록 폴더의 agent.log에 있습니다. 에이전트를 다시 켜거나 askorus-agent tray off 뒤 tray on을 하면 돌아옵니다",
			trayDeathsMax+1, int(trayDeathWindow/time.Minute), at.Local().Format("2006-01-02 15:04")), true
	}
	return msg{}, false
}

// trayRetryFromEnv is the test's shorter wait before a restart.
func trayRetryFromEnv() {
	if os.Getenv(noNodeEnv) != "1" {
		return
	}
	if ms, err := strconv.Atoi(os.Getenv(testTrayRetryEnv)); err == nil && ms > 0 {
		trayRetry = time.Duration(ms) * time.Millisecond
	}
}

// trayAutostartBlocked says why the icon's Start at sign-in does not touch
// the Run value: an agent with a folder of its own (ASKORUS_AGENT_DIR: a
// test, a second agent) leaves it alone, as the value is the PC's one
// agent's and the line it holds would start that agent, not this one
// (R-204).
func trayAutostartBlocked() error {
	if os.Getenv("ASKORUS_AGENT_DIR") != "" {
		return errors.New("an agent with ASKORUS_AGENT_DIR does not change the Run value")
	}
	return nil
}

// errTrayRefused is a request serve does not carry out (it says why in
// the log).
var errTrayRefused = errors.New("refused")

func trayLog(logger *slog.Logger, r tray.Request, err error) {
	if err != nil {
		logger.Warn("tray: request not done", "do", r.Do, "err", fmt.Sprint(err))
	}
}
