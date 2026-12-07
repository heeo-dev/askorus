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
	act  func(h *trayHost, r tray.Request)
	now  func() time.Time
	kick chan struct{}
	out  chan tray.ToIcon
	done chan struct{}
}

func newTrayHost(dir string, logger *slog.Logger) *trayHost {
	return &trayHost{dir: dir, logger: logger, now: time.Now,
		kick: make(chan struct{}, 1), out: make(chan tray.ToIcon, 8), done: make(chan struct{})}
}

// refresh sends the snapshot soon (after a request changed something).
func (h *trayHost) refresh() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

// tell sends the icon a balloon or a link to open.
func (h *trayHost) tell(m tray.ToIcon) {
	select {
	case h.out <- m:
	default:
	}
}

// note is a balloon in the icon's language.
func (h *trayHost) note(kind, arg string) {
	h.tell(tray.ToIcon{Type: tray.TypeNotify, Notice: noticePtr(tray.Note(h.snapshot().Lang, kind, arg))})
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
	)
	tick := time.NewTicker(trayTick)
	defer tick.Stop()
	stop := func() {
		if child != nil {
			child.Stop()
			child, lines = nil, nil
		}
	}
	defer stop()
	send := func(force bool) {
		if child == nil {
			return
		}
		s := h.snapshot()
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
				h.logger.Info("tray: icon started", "pid", c.PID())
				send(true)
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
			h.logger.Info("tray: request", "do", r.Do)
			go func() {
				h.act(h, r)
				h.refresh()
			}()
		case <-ended:
			now := h.now()
			if child.NoScreen() {
				h.logger.Info("tray: no screen in this session; no icon")
				child, lines, gaveUp = nil, nil, true
				continue
			}
			h.logger.Warn("tray: the icon ended", "pid", child.PID())
			child, lines = nil, nil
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
		case m := <-h.out:
			if child != nil {
				if b, err := tray.EncodeToIcon(m); err == nil {
					_ = child.Send(b)
				}
			}
		case <-h.kick:
			send(true)
		case <-tick.C:
			send(false)
		}
	}
}

// wait waits for run to have stopped the icon.
func (h *trayHost) wait() { <-h.done }

// trayStopped is when serve gave the icon up, if it has.
func trayStopped(dir string) (time.Time, bool) {
	b, err := os.ReadFile(filepath.Join(dir, trayStoppedFile))
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return t, err == nil
}

// procChild is a trayChild that is a real process.
type procChild struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	mu    sync.Mutex
	lines chan []byte
	done  chan struct{}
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
	c := &procChild{cmd: cmd, in: in, lines: make(chan []byte, 8), done: make(chan struct{})}
	go func() {
		defer close(c.lines)
		lr := tray.NewLineReader(out, tray.MaxRequestLine)
		for {
			line, err := lr.Next()
			if err != nil {
				return
			}
			c.lines <- append([]byte(nil), line...)
		}
	}()
	go func() {
		// What the icon says about itself goes to the agent's log, cut
		// short: it never holds a link or an account.
		lr := tray.NewLineReader(errOut, 4096)
		for {
			line, err := lr.Next()
			if err != nil {
				return
			}
			logger.Warn("tray: the icon says", "line", short(string(line), 200))
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()
	return c, nil
}

func (c *procChild) Send(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.in.Write(line)
	return err
}

func (c *procChild) Lines() <-chan []byte  { return c.lines }
func (c *procChild) Done() <-chan struct{} { return c.done }
func (c *procChild) PID() int              { return c.cmd.Process.Pid }

func (c *procChild) NoScreen() bool {
	return c.cmd.ProcessState != nil && c.cmd.ProcessState.ExitCode() == trayExitNoScreen
}

func (c *procChild) Stop() {
	c.once.Do(func() {
		c.mu.Lock()
		c.in.Close()
		c.mu.Unlock()
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
			_ = c.cmd.Process.Kill()
			<-c.done
		}
	})
}

// trayCmd is `askorus-agent tray on | off | status`.
func trayCmd(dir string, args []string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off" && args[0] != "status") {
		return fail("usage: askorus-agent tray on | off | status", "사용법: askorus-agent tray on | off | status")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	switch args[0] {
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
