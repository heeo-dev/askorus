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

// R-257 (security check after #89): Codex's line says, before the copy,
// that its install command runs an internet script past PowerShell's
// execution policy, and where it is from; the balloon after the copy does
// not show with notifications off. The other lines do not say it.
func TestCodexLineSaysWhatItsCommandDoes(t *testing.T) {
	for lang, want := range map[string][]string{
		LangEn: {"Not on this PC.", "OpenAI's official Codex repository", "bypassing PowerShell's execution policy"},
		LangKo: {"이 PC에 없습니다.", "OpenAI의 공식 Codex 저장소", "PowerShell 실행 정책을 우회해"},
	} {
		s := helperSnap(lang)
		s.AIs = nil
		for _, a := range Helper(s).AIs {
			has := strings.Contains(a.Note, want[2])
			if a.ID != "codex" {
				if has {
					t.Errorf("%s %s: %q", lang, a.ID, a.Note)
				}
				continue
			}
			for _, w := range want {
				if !strings.Contains(a.Note, w) {
					t.Errorf("%s codex: %q lacks %q", lang, a.Note, w)
				}
			}
		}
		s.AIs = []AI{{ID: "codex", State: AISignedOut}}
		for _, a := range Helper(s).AIs {
			if a.ID == "codex" && strings.Contains(a.Note, want[2]) {
				t.Errorf("%s: a signed-out Codex says how to install: %q", lang, a.Note)
			}
		}
	}
}
