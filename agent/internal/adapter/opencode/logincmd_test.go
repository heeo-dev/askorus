package opencode

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/core"
)

// R-241: the setup window's sign-in (#59) is the real exe and a fixed
// argument array; an AI that was not found has none.
func TestLoginCommand(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "opencode.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	var a core.Adapter = New(Options{Path: exe})
	ls, ok := a.(core.LoginStarter)
	if !ok {
		t.Fatal("no sign-in command")
	}
	got, args, err := ls.LoginCommand()
	if err != nil || got != exe || !slices.Equal(args, []string{"auth", "login"}) {
		t.Errorf("%q %q %v", got, args, err)
	}
	missing := New(Options{Path: filepath.Join(t.TempDir(), "opencode.exe")})
	if _, _, err := missing.LoginCommand(); err == nil {
		t.Error("a missing opencode has a sign-in command")
	}
}
