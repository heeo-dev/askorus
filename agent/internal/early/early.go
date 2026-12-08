// Package early runs first, in package init, before the agent's other
// packages (it imports the standard library only). On Windows a console
// program opened from Explorer, a shortcut or the logon entry gets a
// console window of its own, which stays while the program runs. Then it
// starts itself again at once without a console window and ends, so the
// black window shows for some 30 ms only (#59, plan part 29; 11-22 probe).
// The decision is the pure function Relaunch, tried on every OS.
package early

// The kinds of a standard handle.
const (
	KindConsole = "console"
	KindPipe    = "pipe"
	KindFile    = "file"
	KindNone    = "none"
	KindOther   = "other"
)

// Facts is what the program knows about how it was started.
type Facts struct {
	// Console is the number of processes on this program's console (with
	// this one); 0 without a console.
	Console int
	// Window says the console has a window. A program started without one
	// (CREATE_NO_WINDOW, as the relaunch does) is alone on a console too:
	// without this the relaunched program would relaunch itself without end
	// (the probe's trap 2).
	Window bool
	// In, Out and Err are the kinds of standard input, output and error. A
	// program relaunched gets new ones, so a program with any of them
	// pointed elsewhere (2>log.txt in a console of its own) is not
	// relaunched (#88 review).
	In, Out, Err string
	Args         []string
	// Minimized says it was started minimized, as the Start menu shortcut
	// the agent makes does.
	Minimized bool
}

// How the relaunched program was opened, in LaunchEnv.
const (
	LaunchClick    = "click"    // the program itself, from Explorer
	LaunchShortcut = "shortcut" // the Start menu shortcut: start, minimized
	LaunchLogon    = "logon"    // start in a console of its own: the logon entry
)

// LaunchEnv carries Launch to the relaunched program, which takes it out
// of its environment at once so its own children do not see it.
const LaunchEnv = "ASKORUS_LAUNCH"

// Launch is how this program was opened by a person: one of the Launch
// values, or "" from a terminal, a script or another program.
var Launch string

// Relaunch says how a program with facts f was opened when it should start
// itself again without a console window; "" when it should not. That is
// when it is alone on a console with a window, its standard input, output
// and error are that console, and it has no argument (a double click) or only
// start (the Start menu shortcut and the logon entry). In a terminal
// another process (the shell) shares the console; with a pipe or a file
// the handles are not the console; started without a window there is no
// window. Every other command (serve, update-finish, version, the dialogs,
// tray-ui) is never relaunched.
func Relaunch(f Facts) string {
	if f.Console != 1 || !f.Window || f.In != KindConsole || f.Out != KindConsole || f.Err != KindConsole {
		return ""
	}
	switch {
	case len(f.Args) == 0:
		return LaunchClick
	case len(f.Args) == 1 && f.Args[0] == "start" && f.Minimized:
		return LaunchShortcut
	case len(f.Args) == 1 && f.Args[0] == "start":
		return LaunchLogon
	}
	return ""
}

// FromEnv is Launch as the relaunched program reads it from v (LaunchEnv):
// a value it does not know counts as "".
func FromEnv(v string) string {
	switch v {
	case LaunchClick, LaunchShortcut, LaunchLogon:
		return v
	}
	return ""
}
