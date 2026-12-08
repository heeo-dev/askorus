package tray

import (
	"net/url"
	"strings"
	"testing"
)

// R-241: each AI's line in the setup window, by state (decision N): the
// mark, what the note says and the buttons. Not found: the install page,
// and the install command where the AI has one for PowerShell. Not signed
// in, or ending soon: the AI's own sign-in, except Antigravity (terms on
// hold, 11-25), which only says how. Ready: nothing to press.
func TestAIRows(t *testing.T) {
	type want struct {
		mark, note string
		buttons    []string // Local or Do of each button
	}
	page, copyCmd, login := LocalInstallPage, LocalCopyInstall, DoAILogin
	cases := map[string]map[string]want{
		AIMissing: {
			"claude":   {MarkWait, "Not on this PC", []string{page, copyCmd}},
			"codex":    {MarkWait, "Not on this PC", []string{page, copyCmd}},
			"opencode": {MarkWait, "Not on this PC", []string{page}},
			"agy":      {MarkWait, "Not on this PC", []string{page}},
		},
		AISignedOut: {
			"claude":   {MarkTodo, "Not signed in", []string{login}},
			"codex":    {MarkTodo, "Not signed in", []string{login}},
			"opencode": {MarkTodo, "Not signed in", []string{login}},
			"agy":      {MarkTodo, "Run agy once", nil},
		},
		AIExpiring: {
			"claude":   {MarkTodo, "ends soon", []string{login}},
			"codex":    {MarkTodo, "ends soon", []string{login}},
			"opencode": {MarkTodo, "ends soon", []string{login}},
			"agy":      {MarkTodo, "Run agy once", nil},
		},
		AIReady: {
			"claude":   {MarkOK, "Ready", nil},
			"codex":    {MarkOK, "Ready", nil},
			"opencode": {MarkOK, "Ready", nil},
			"agy":      {MarkOK, "Ready", nil},
		},
	}
	for st, byID := range cases {
		for id, w := range byID {
			s := helperSnap(LangEn)
			s.AIs = []AI{{ID: id, State: st}}
			v := Helper(s)
			if len(v.AIs) != len(AIIDs) {
				t.Fatalf("%d lines", len(v.AIs))
			}
			var r HelperAI
			for _, a := range v.AIs {
				if a.ID == id {
					r = a
				}
			}
			var got []string
			for _, b := range r.Buttons {
				if !b.Enabled {
					t.Errorf("%s %s: a button that does nothing", id, st)
				}
				switch {
				case b.Local != "":
					got = append(got, b.Local)
					if b.Arg != id {
						t.Errorf("%s %s: %+v", id, st, b)
					}
				case b.Request != nil:
					got = append(got, b.Request.Do)
					if *b.Request != (Request{Do: DoAILogin, Arg: id}) || b.Request.Check() != nil {
						t.Errorf("%s %s: %+v", id, st, b.Request)
					}
				}
			}
			if r.Mark != w.mark || !strings.Contains(r.Note, w.note) || strings.Join(got, ",") != strings.Join(w.buttons, ",") {
				t.Errorf("%s %s: %+v, buttons %v", id, st, r, got)
			}
		}
	}
	// An AI the agent has not read yet is shown as not found.
	v := Helper(helperSnap(LangKo))
	for _, a := range v.AIs {
		if a.Mark != MarkWait || len(a.Buttons) == 0 || a.Buttons[0].Local != LocalInstallPage {
			t.Errorf("%+v", a)
		}
	}
}

// The pages and commands are the official ones, fixed here (the README's
// table): https pages of the AI makers, and a command only where it is
// one line for PowerShell.
func TestInstallTable(t *testing.T) {
	hosts := map[string]string{"claude": "code.claude.com", "codex": "developers.openai.com", "opencode": "opencode.ai", "agy": "antigravity.google"}
	for _, id := range AIIDs {
		u, err := url.Parse(InstallPage(id))
		if err != nil || u.Scheme != "https" || u.Host != hosts[id] {
			t.Errorf("%s: %q", id, InstallPage(id))
		}
	}
	if InstallPage("nope") != "" || InstallCommand("nope") != "" {
		t.Error("an AI the agent does not ask has a page")
	}
	for id, host := range map[string]string{"claude": "https://claude.ai/install.ps1", "codex": "https://chatgpt.com/codex/install.ps1"} {
		if c := InstallCommand(id); !strings.Contains(c, host) || strings.ContainsAny(c, "\r\n") {
			t.Errorf("%s: %q", id, c)
		}
	}
	for _, id := range []string{"opencode", "agy"} {
		if InstallCommand(id) != "" {
			t.Errorf("%s has a command", id)
		}
	}
}
