package agy

import (
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/core"
)

// R-241: Antigravity has no sign-in button while its terms are on hold
// (11-25): the setup window only says how to sign in.
func TestNoLoginCommand(t *testing.T) {
	var a core.Adapter = New(Options{})
	if _, ok := a.(core.LoginStarter); ok {
		t.Error("agy has a sign-in command")
	}
}
