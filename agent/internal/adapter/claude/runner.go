package claude

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/proc"
)

// Runner runs the claude executable directly, never through a shell, and
// only with arguments that pass checkArgs (N2, principle 7).
type Runner struct {
	exe     string
	timeout time.Duration
}

// Result is the captured output of one run.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

var (
	ErrNotFound = errors.New("claude executable not found")
	// ErrScript: the setting names a script, or only claude.cmd is on
	// PATH. The same error as the other AIs' (proc.ErrScript).
	ErrScript      = proc.ErrScript
	ErrArgRejected = errors.New("argument not allowed")
)

const (
	defaultTimeout = 15 * time.Second
	maxStdout      = 8 << 20
	maxStderr      = 64 << 10
)

// NewRunner finds claude: exe if given, otherwise as the other AIs are
// found (proc.LookExe: on Windows claude.exe on PATH, never claude.cmd; on
// macOS and Linux PATH, then the folders Claude Code's own installer
// uses, #52). The file is checked as theirs is (proc.CheckExe): an
// existing executable, not a script that Windows would run through
// cmd.exe (security check after #89).
func NewRunner(exe string) (*Runner, error) {
	if exe == "" {
		p, _, err := proc.LookExe("claude")
		switch {
		case errors.Is(err, proc.ErrScript):
			return nil, ErrScript
		case err != nil:
			return nil, ErrNotFound
		}
		exe = p
	}
	exe, err := filepath.Abs(exe)
	if err != nil {
		return nil, err
	}
	if err := proc.CheckExe(exe); err != nil {
		return nil, err
	}
	return &Runner{exe: exe, timeout: defaultTimeout}, nil
}

// Path is the resolved executable.
func (r *Runner) Path() string { return r.exe }

// Subcommands and flags the agent may pass. Everything else is refused, so
// a permission-relaxing flag can only get in by being added here.
var (
	allowedSubcommands = map[string]bool{"agents": true, "stop": true, "rm": true, "logs": true, "remote-control": true, "auth": true}
	// Subcommands that take exactly one session id or name.
	subcommandsWithTarget = map[string]bool{"stop": true, "rm": true, "logs": true}
	// Subcommands that must be followed by exactly this word: the agent only
	// reads the sign-in state (#60); auth login and logout are the person's,
	// in their own terminal.
	subcommandWord = map[string]string{"auth": "status"}
	allowedFlags   = map[string]bool{
		"--version": true, "--json": true, "--all": true,
		"--bg": true, "--resume": true, "--remote-control": true,
		"-n": true, "--model": true, "--effort": true,
		"--name": true, "--spawn": true, "--capacity": true, // remote-control (F10)
	}
	flagsWithValue = map[string]bool{
		"--resume": true, "-n": true, "--model": true, "--effort": true,
		"--name": true, "--spawn": true, "--capacity": true,
	}
	// --remote-control takes the session name when given one.
	flagsWithOptionalValue = map[string]bool{"--remote-control": true}
)

// deniedFlags are refused even if someone adds them to allowedFlags.
var deniedFlags = []string{
	"--dangerously", "--allow-dangerously", "--permission-mode", "--permission-prompt-tool",
	"--allowedtools", "--allowed-tools", "--disallowedtools", "--disallowed-tools",
	"--add-dir", "--settings", "--mcp-config", "--strict-mcp-config", "--plugin-dir",
}

func checkArgs(args []string) error {
	sub, targets, words := "", 0, 0
	for _, a := range args {
		if strings.ContainsAny(a, "\x00\r\n") {
			return fmt.Errorf("%w: control character", ErrArgRejected)
		}
		lower := strings.ToLower(a)
		for _, d := range deniedFlags {
			if strings.HasPrefix(lower, d) {
				return fmt.Errorf("%w: %s", ErrArgRejected, a)
			}
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "-"):
			if !allowedFlags[a] {
				return fmt.Errorf("%w: %s", ErrArgRejected, a)
			}
			// A value never starts with "-", so it cannot smuggle in a flag.
			hasValue := i+1 < len(args) && !strings.HasPrefix(args[i+1], "-")
			switch {
			case flagsWithValue[a] && !hasValue:
				return fmt.Errorf("%w: %s needs a value", ErrArgRejected, a)
			case flagsWithValue[a], flagsWithOptionalValue[a] && hasValue:
				i++
			}
		case i == 0 && allowedSubcommands[a]:
			sub = a
		case subcommandsWithTarget[sub] && targets == 0:
			targets++
		case subcommandWord[sub] != "" && words == 0 && a == subcommandWord[sub]:
			words++
		default:
			return fmt.Errorf("%w: %q", ErrArgRejected, a)
		}
	}
	if subcommandsWithTarget[sub] && targets != 1 {
		return fmt.Errorf("%w: %s needs one session", ErrArgRejected, sub)
	}
	if w := subcommandWord[sub]; w != "" && words != 1 {
		return fmt.Errorf("%w: %s takes only %s", ErrArgRejected, sub, w)
	}
	return nil
}

// Run executes claude with args in dir (empty: current directory).
func (r *Runner) Run(ctx context.Context, dir string, args ...string) (Result, error) {
	return r.RunFor(ctx, r.timeout, dir, args...)
}

// RunFor is Run with its own time limit.
func (r *Runner) RunFor(ctx context.Context, timeout time.Duration, dir string, args ...string) (Result, error) {
	if err := checkArgs(args); err != nil {
		return Result{}, err
	}
	// Checked at every run, as proc.Run does for the other AIs: the file
	// found at start may have been swapped for a script meanwhile.
	if err := proc.CheckExe(r.exe); err != nil {
		return Result{}, err
	}
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
			return Result{}, fmt.Errorf("working folder %q is not an absolute existing folder", dir)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.exe, args...)
	cmd.Dir = dir
	stdout := &capBuffer{max: maxStdout}
	stderr := &capBuffer{max: maxStderr}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 2 * time.Second
	hideWindow(cmd)
	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return res, fmt.Errorf("claude %s: timed out after %s", argNames(args), timeout)
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
		return res, fmt.Errorf("claude %s: exit code %d", argNames(args), res.ExitCode)
	case err != nil:
		return res, err
	}
	return res, nil
}

var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+`)

// Version runs claude --version and returns "2.1.310".
func (r *Runner) Version(ctx context.Context) (string, error) {
	res, err := r.Run(ctx, "", "--version")
	if err != nil {
		return "", err
	}
	v := versionRe.Find(res.Stdout)
	if v == nil {
		return "", errors.New("claude --version: no version number")
	}
	return string(v), nil
}

// Agents runs claude agents --json --all. This never starts the Claude
// background service.
func (r *Runner) Agents(ctx context.Context) ([]agentEntry, error) {
	res, err := r.Run(ctx, "", "agents", "--json", "--all")
	if err != nil {
		return nil, err
	}
	return parseAgents(res.Stdout)
}

// capBuffer keeps the first max bytes and drops the rest. The buffer is a
// field, not embedded: an embedded bytes.Buffer brings its ReadFrom along,
// and io.Copy (which exec uses) would call that and skip the cap (R-18).
type capBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *capBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *capBuffer) Bytes() []byte { return b.buf.Bytes() }

// argNames is what an error says about a claude command: the subcommand and
// the option names, never a value (R-102, #44). A value can be a session
// name, which may be words from a conversation, and the error text reaches
// agent.log, which keeps only time, device, action and result (N8).
func argNames(args []string) string {
	var out []string
	for i, a := range args {
		switch {
		case strings.HasPrefix(a, "-"):
			if j := strings.IndexByte(a, '='); j > 0 {
				a = a[:j]
			}
			out = append(out, a)
		case i == 0:
			out = append(out, a) // the subcommand: agents, stop, remote-control
		}
	}
	return strings.Join(out, " ")
}
