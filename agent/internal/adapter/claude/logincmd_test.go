package claude

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/core"
)

// R-241: the setup window's sign-in (#59) is the real exe and a fixed
// argument array; a claude that was not found, or only as a script, has none.
func TestLoginCommand(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "claude.exe")
	var a core.Adapter = New(Options{ClaudeDir: t.TempDir(), ClaudePath: exe})
	ls, ok := a.(core.LoginStarter)
	if !ok {
		t.Fatal("no sign-in command")
	}
	got, args, err := ls.LoginCommand()
	if err != nil || got != exe || !slices.Equal(args, []string{"auth", "login"}) {
		t.Errorf("%q %q %v", got, args, err)
	}
	script := New(Options{ClaudeDir: t.TempDir(), ClaudePath: filepath.Join(t.TempDir(), "claude.cmd")})
	if _, _, err := script.LoginCommand(); err == nil {
		t.Error("claude.cmd has a sign-in command")
	}
}
