package main

// The icon's process: `askorus-agent tray-ui`, run by serve only (it is
// not in the usage). `tray-ui -headless` is the same process without a
// window, for the tests (docs/testing.md): it takes only a run without the
// Tailscale node, and talks through files in <agent folder>/test-tray:
//
//   pid         its process id, written at start
//   crash       when there, it ends at once with an error (an icon's bug)
//   state.json  the last snapshot, with the picture, status line and menu
//   notes.txt   the balloons, one per line
//   urls.txt    the links it was told to open, one per line
//   shown.txt   a line each time it was told to open the setup window
//   setup.json  the setup window as the last state makes it (tray.Helper)
//   send        lines to send to the agent as they are; taken and removed
//   noack       when there, balloons are not answered as shown (the agent
//               then does not record them, #89 second review)
//   ended       written when the agent's pipe ended

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/tray"
)

// The icon's exit codes that mean something to serve.
const (
	trayExitNoScreen = 3 // no screen here: serve does not start it again
	trayExitCrash    = 4 // the headless icon's crash on purpose
)

// trayUICmd runs the icon process and returns its exit code.
func trayUICmd(args []string) int {
	switch {
	case len(args) == 0:
		return trayWindow()
	case len(args) == 1 && args[0] == "-headless" && os.Getenv(noNodeEnv) == "1":
		dir, err := config.Dir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return trayHeadless(filepath.Join(dir, "test-tray"), os.Stdin, os.Stdout)
	}
	fmt.Fprintln(os.Stderr, "tray-ui is run by the agent only")
	return 2
}

// headlessView is state.json.
type headlessView struct {
	State   tray.Snapshot `json:"state"`
	Icon    string        `json:"icon"`
	Tooltip string        `json:"tooltip"`
	Menu    []string      `json:"menu"`
}

func trayHeadless(folder string, in io.Reader, out io.Writer) int {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = config.WriteFileAtomic(filepath.Join(folder, "pid"), []byte(strconv.Itoa(os.Getpid())+"\n"))
	if _, err := os.Stat(filepath.Join(folder, "crash")); err == nil {
		fmt.Fprintln(os.Stderr, "the test icon crashes on purpose")
		return trayExitCrash
	}
	var outMu sync.Mutex
	write := func(line string) {
		outMu.Lock()
		defer outMu.Unlock()
		_, _ = io.WriteString(out, line+"\n")
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
			p := filepath.Join(folder, "send")
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			os.Remove(p)
			// As written: what the agent does with a line it should not
			// take is part of the test.
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					write(line)
				}
			}
		}
	}()
	lr := tray.NewLineReader(in, tray.MaxIconLine)
	for {
		line, err := lr.Next()
		if err != nil {
			close(stop)
			_ = config.WriteFileAtomic(filepath.Join(folder, "ended"), []byte(strconv.Itoa(os.Getpid())+"\n"))
			if errors.Is(err, io.EOF) {
				return 0
			}
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		m, err := tray.DecodeToIcon(line)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		switch m.Type {
		case tray.TypeState:
			v := headlessView{State: *m.State, Icon: tray.IconFor(*m.State).String(), Tooltip: tray.Tooltip(*m.State)}
			var labels func(items []tray.Item, prefix string)
			labels = func(items []tray.Item, prefix string) {
				for _, it := range items {
					if it.Separator {
						v.Menu = append(v.Menu, "-")
						continue
					}
					v.Menu = append(v.Menu, prefix+it.Label)
					labels(it.Children, prefix+"> ")
				}
			}
			labels(tray.Menu(*m.State), "")
			b, _ := json.MarshalIndent(v, "", "  ")
			_ = config.WriteFileAtomic(filepath.Join(folder, "state.json"), append(b, '\n'))
			b, _ = json.MarshalIndent(tray.Helper(*m.State), "", "  ")
			_ = config.WriteFileAtomic(filepath.Join(folder, "setup.json"), append(b, '\n'))
		case tray.TypeNotify:
			appendLine(filepath.Join(folder, "notes.txt"), m.Notice.Text)
			if _, err := os.Stat(filepath.Join(folder, "noack")); err != nil && m.ID != "" {
				if b, err := tray.EncodeRequest(tray.Request{Do: tray.DoShown, Arg: m.ID}); err == nil {
					write(strings.TrimSpace(string(b)))
				}
			}
		case tray.TypeOpenURL:
			appendLine(filepath.Join(folder, "urls.txt"), m.URL)
		case tray.TypeShowSetup:
			appendLine(filepath.Join(folder, "shown.txt"), "show-setup")
		}
	}
}

func appendLine(file, line string) {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, strings.ReplaceAll(line, "\n", " "))
}
