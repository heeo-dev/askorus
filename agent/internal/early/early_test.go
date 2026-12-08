package early

import "testing"

// The ways the agent is started, as the 11-22 probe saw them on Windows
// (#59): only a program alone on a console window of its own relaunches.
func TestRelaunch(t *testing.T) {
	cases := []struct {
		name string
		f    Facts
		want string
	}{
		// A person opens it from Explorer: a console window of its own.
		{"explorer", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole}, LaunchClick},
		// The Start menu shortcut: start, minimized.
		{"shortcut", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"start"}, Minimized: true}, LaunchShortcut},
		// The logon entry ("…exe" start) gets a console window of its own.
		{"logon entry", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"start"}}, LaunchLogon},
		// cmd and PowerShell share their console with the agent.
		{"cmd", Facts{Console: 2, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole}, ""},
		{"cmd start", Facts{Console: 2, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"start"}}, ""},
		{"powershell", Facts{Console: 3, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole}, ""},
		// Git Bash (mintty) gives pipes and a console without a window.
		{"git bash", Facts{Console: 1, Window: false, In: KindPipe, Out: KindPipe}, ""},
		// Output into a pipe or a file, as install.ps1 and scripts do.
		{"pipe", Facts{Console: 2, Window: true, In: KindConsole, Out: KindPipe}, ""},
		{"pipe alone", Facts{Console: 1, Window: true, In: KindConsole, Out: KindPipe}, ""},
		{"file", Facts{Console: 2, Window: true, In: KindConsole, Out: KindFile}, ""},
		{"file alone", Facts{Console: 1, Window: true, In: KindFile, Out: KindConsole}, ""},
		// Started without a window (CREATE_NO_WINDOW): start's serve, the
		// icon, and the relaunched program itself.
		{"stderr to a file alone", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindFile}, ""},
		{"stderr to a pipe alone, start", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindPipe, Args: []string{"start"}}, ""},
		{"no window", Facts{Console: 1, Window: false, In: KindConsole, Out: KindConsole, Err: KindConsole}, ""},
		{"no console", Facts{Console: 0, In: KindNone, Out: KindNone}, ""},
		// Other commands are never relaunched, even alone on a console.
		{"serve", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"serve"}}, ""},
		{"version", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"version"}}, ""},
		{"start with more", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"start", "x"}}, ""},
		{"tray-ui", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"tray-ui"}}, ""},
		{"uninstall-ui", Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: []string{"uninstall-ui"}}, ""},
	}
	for _, c := range cases {
		if got := Relaunch(c.f); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// R-216: the relaunched program is alone on a console too, without a
// window. Were the window left out of the rule, start would relaunch
// itself without end (the probe saw it). Its facts never relaunch again.
func TestRelaunchedDoesNotRelaunch(t *testing.T) {
	for _, args := range [][]string{nil, {"start"}} {
		first := Facts{Console: 1, Window: true, In: KindConsole, Out: KindConsole, Err: KindConsole, Args: args}
		if Relaunch(first) == "" {
			t.Fatalf("%v: not relaunched", args)
		}
		again := first
		again.Window = false // CREATE_NO_WINDOW
		if got := Relaunch(again); got != "" {
			t.Fatalf("%v: the relaunched program relaunches again (%q)", args, got)
		}
	}
}

func TestFromEnv(t *testing.T) {
	for _, v := range []string{LaunchClick, LaunchShortcut, LaunchLogon} {
		if FromEnv(v) != v {
			t.Errorf("%q not taken", v)
		}
	}
	for _, v := range []string{"", "Click", "serve", "click "} {
		if FromEnv(v) != "" {
			t.Errorf("%q taken", v)
		}
	}
}
