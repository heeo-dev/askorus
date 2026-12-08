package tray

import (
	"fmt"
	"slices"
)

// The setup window's AI step (part 29, decision N): one line for each AI
// the agent asks, with its state and what the person can do about it.
// Nothing here installs an AI: the icon opens the official install page or
// copies the official install command, and the person runs it. Sign-in is
// the AI's own command, which the agent starts in a terminal window of its
// own (DoAILogin); Antigravity has no sign-in button while its terms are on
// hold (2026-11-25), only a line that says how.

// aiInstall is where an AI's official installer is, on Windows (the icon
// is Windows'). The same as the README's table.
type aiInstall struct {
	name, page, command string
}

var aiInstalls = map[string]aiInstall{
	"claude": {name: "Claude Code", page: "https://code.claude.com/docs/en/setup",
		command: "irm https://claude.ai/install.ps1 | iex"},
	"codex": {name: "Codex", page: "https://developers.openai.com/codex/cli",
		command: `powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"`},
	// OpenCode on Windows is a download from its page.
	"opencode": {name: "OpenCode", page: "https://opencode.ai/docs"},
	"agy":      {name: "Antigravity", page: "https://antigravity.google/docs/features?tab=cli"},
}

// InstallPage is the official install page of the AI id ("" for an id the
// agent does not ask).
func InstallPage(id string) string { return aiInstalls[id].page }

// InstallCommand is the official install command of the AI id, for
// PowerShell ("" when it has none: install it from its page).
func InstallCommand(id string) string { return aiInstalls[id].command }

// AIName is how the window names the AI id.
func AIName(id string) string {
	if a, ok := aiInstalls[id]; ok {
		return a.name
	}
	return id
}

// aiSignIn says whether the agent starts the AI's own sign-in for it
// (DoAILogin). Not Antigravity: its terms are on hold (2026-11-25).
func aiSignIn(id string) bool { return id != "agy" }

// HelperAI is one AI's line in the AI step.
type HelperAI struct {
	ID      string `json:"id"`
	Mark    string `json:"mark"`
	Name    string `json:"name"`
	Note    string `json:"note"`
	Buttons []Item `json:"buttons,omitempty"`
}

// aiRows are the AI step's lines for s, in the order of AIIDs. An AI the
// agent has not read yet is shown as not found.
func aiRows(t helperText, s Snapshot) []HelperAI {
	var rows []HelperAI
	for _, id := range AIIDs {
		st := AIMissing
		if i := slices.IndexFunc(s.AIs, func(a AI) bool { return a.ID == id }); i >= 0 {
			st = s.AIs[i].State
		}
		rows = append(rows, aiRow(t, id, st))
	}
	return rows
}

// aiRow is one AI's line in state st.
func aiRow(t helperText, id, st string) HelperAI {
	r := HelperAI{ID: id, Name: AIName(id)}
	signIn := Item{Label: t.signInButton, Enabled: true, Request: &Request{Do: DoAILogin, Arg: id}}
	switch st {
	case AIReady:
		r.Mark, r.Note = MarkOK, t.aiReadyOne
	case AIExpiring:
		r.Mark, r.Note = MarkTodo, t.aiEnding
		if aiSignIn(id) {
			r.Buttons = []Item{signIn}
		} else {
			r.Note = t.aiEnding + " " + t.agySignIn
		}
	case AISignedOut:
		r.Mark, r.Note = MarkTodo, t.aiSignedOut
		if aiSignIn(id) {
			r.Buttons = []Item{signIn}
		} else {
			r.Note = t.agySignIn
		}
	default:
		// The balloon after the copy says to run it in PowerShell.
		r.Mark, r.Note = MarkWait, t.aiMissing
		r.Buttons = []Item{{Label: t.installPage, Enabled: true, Local: LocalInstallPage, Arg: id}}
		// Codex's command passes PowerShell's execution policy by: the
		// line says so, and where it is from, before the copy (R-257).
		if id == "codex" {
			r.Note += " " + t.codexInstall
		}
		if InstallCommand(id) != "" {
			r.Buttons = append(r.Buttons, Item{Label: t.copyInstall, Enabled: true, Local: LocalCopyInstall, Arg: id})
		}
	}
	return r
}

// aiStepNote is the AI step's own line: one ready AI is enough; one
// whose sign-in ends soon wants the person too.
func aiStepNote(t helperText, s Snapshot) (mark, note string) {
	ready, ending := 0, false
	for _, a := range s.AIs {
		switch a.State {
		case AIReady:
			ready++
		case AIExpiring:
			ready++
			ending = true
		}
	}
	switch {
	case ready == 0:
		return MarkTodo, t.aiNone
	case ending:
		return MarkTodo, fmt.Sprintf(t.aiSome, ready)
	}
	return MarkOK, fmt.Sprintf(t.aiSome, ready)
}
