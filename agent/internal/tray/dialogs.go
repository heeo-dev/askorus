package tray

import "fmt"

// The words of the icon's message boxes and balloons, in both languages.
// Like the menu they follow docs/brand/README.md: 버전 and 업데이트, no
// long dash, and Askorus takes 가/를/는.

type words struct {
	confirmRevoke, confirmLogout, confirmUpdate, busy, confirmQuit string
	about                                                          string
	newer, upToDate, checkFailed                                   string
	updateRefused, updateChanged, updateFailedRecently, updateOff  string
	noLoginLink, autostartFailed, failed                           string
	started                                                        string
	keyEnds, aiEnds, aiSignedOut, pairAsks, updated, rolledBack    string
	installCopied, aiLoginFailed                                   string
	copiedClaude, copiedCodex                                      string
}

var wordsBy = map[string]words{
	LangKo: {
		confirmRevoke: "%s 연결을 끊을까요?\n\n이 폰은 다시 짝 맺을 때까지 이 PC에 닿지 못합니다.",
		confirmLogout: "이 PC를 Tailscale에서 로그아웃할까요?\n\n다시 로그인할 때까지 폰에서 이 PC에 닿지 못합니다. 짝 맺은 폰은 그대로입니다.",
		confirmUpdate: "%s 버전으로 업데이트할까요?\n\n업데이트하는 동안 폰이 잠깐 끊깁니다. 답을 기다리는 질문이 있으면 끝날 때까지 10분까지 기다립니다.",
		busy:          "\n\n지금 답을 기다리는 질문 %d개, 열어 둔 폴더 %d개",
		confirmQuit:   "Askorus 에이전트를 끌까요?\n\n폰에서 이 PC에 연결할 수 없게 됩니다. 다시 켜려면 시작 메뉴의 Askorus를 누르거나 터미널에서 askorus-agent start를 실행하세요.",
		about: "Askorus PC 에이전트 %s\n\n" +
			"Anthropic, OpenAI, Google의 공식 제품이 아닙니다.\n" +
			"라이선스: Apache-2.0\n" +
			"https://github.com/heeo-dev/askorus\n\n" +
			"업데이트는 기본으로 켜져 있습니다. 끄려면 터미널에서 askorus-agent update off를 실행하세요.",
		newer:                "새 버전이 있습니다: %s. 메뉴에서 업데이트할 수 있습니다.",
		upToDate:             "지금 버전(%s)이 최신입니다.",
		checkFailed:          "새 버전을 확인하지 못했습니다. 잠시 뒤 다시 해 보세요.",
		updateRefused:        "업데이트를 시작하지 못했습니다. 터미널에서 askorus-agent update status로 확인하세요.",
		updateChanged:        "최신 버전이 바뀌었습니다. 업데이트 확인을 다시 눌러 보세요.",
		updateFailedRecently: "이 버전은 방금 켜지지 않아 되돌렸습니다. 한 시간 뒤 다시 해 보세요.",
		updateOff:            "이 에이전트는 스스로 업데이트하지 않습니다. 터미널에서 askorus-agent update status로 확인하세요.",
		noLoginLink:          "Tailscale 로그인 링크를 받지 못했습니다. 터미널에서 askorus-agent login을 실행해 보세요.",
		autostartFailed:      "로그인할 때 켜기를 바꾸지 못했습니다. 터미널에서 askorus-agent autostart를 실행해 보세요.",
		failed:               "하지 못했습니다. 기록 폴더의 agent.log에 까닭이 있습니다.",
		started:              "Askorus가 켜졌습니다. 폰에서 이 PC를 쓸 수 있습니다.",
		keyEnds:              "이 PC의 Tailscale 로그인이 %s에 끝납니다. 끝나면 설정 도우미에서 다시 로그인하세요.",
		aiEnds:               "%s 로그인이 곧 끝납니다. 설정 도우미에서 다시 로그인하세요.",
		aiSignedOut:          "%s 로그인이 끝났습니다. 설정 도우미에서 다시 로그인하세요.",
		pairAsks:             "폰이 이 PC와 짝 맺기를 기다립니다. 화면에 뜬 창에서 답하세요.",
		updated:              "Askorus 에이전트를 %s 버전으로 업데이트했습니다.",
		rolledBack:           "%s 버전이 켜지지 않아 이전 버전으로 되돌렸습니다.",
		installCopied:        "설치 명령을 복사했습니다. PowerShell에 붙여 넣어 실행하세요.",
		copiedClaude:         "Claude Code 설치 명령을 복사했습니다(출처: Anthropic의 공식 Claude Code 설치 안내). 인터넷에서 받은 스크립트를 바로 실행하는 명령입니다. PowerShell에 붙여 넣어 실행하세요.",
		copiedCodex:          "Codex 설치 명령을 복사했습니다(출처: OpenAI의 공식 Codex 저장소 안내). 인터넷에서 받은 스크립트를 PowerShell 실행 정책을 우회해 바로 실행하는 명령입니다. PowerShell에 붙여 넣어 실행하세요.",
		aiLoginFailed:        "로그인 창을 열지 못했습니다. 터미널에서 askorus-agent check로 확인하세요.",
	},
	LangEn: {
		confirmRevoke: "Disconnect %s?\n\nThis phone cannot reach this PC until it pairs again.",
		confirmLogout: "Sign this PC out of Tailscale?\n\nPhones cannot reach this PC until it signs in again. Paired phones stay paired.",
		confirmUpdate: "Update to %s?\n\nPhones lose this PC for a moment while it updates. Questions still being answered are waited for, up to 10 minutes.",
		busy:          "\n\nRight now: %d questions being answered, %d folders kept open",
		confirmQuit:   "Quit the Askorus agent?\n\nPhones cannot reach this PC until it runs again. To start it again, open Askorus in the Start menu or run askorus-agent start in a terminal.",
		about: "Askorus PC agent %s\n\n" +
			"Not an official product of Anthropic, OpenAI or Google.\n" +
			"License: Apache-2.0\n" +
			"https://github.com/heeo-dev/askorus\n\n" +
			"Updates are on by default. To turn them off, run askorus-agent update off in a terminal.",
		newer:                "A new version is out: %s. Update from the menu.",
		upToDate:             "This version (%s) is the newest.",
		checkFailed:          "Could not check for a new version. Try again in a while.",
		updateRefused:        "The update did not start. See askorus-agent update status in a terminal.",
		updateChanged:        "The newest version changed. Check for updates again.",
		updateFailedRecently: "This version did not come up a moment ago and was rolled back. Try again in an hour.",
		updateOff:            "This agent does not update itself. See askorus-agent update status in a terminal.",
		noLoginLink:          "No Tailscale sign-in link came. Try askorus-agent login in a terminal.",
		autostartFailed:      "Start at sign-in could not be changed. Try askorus-agent autostart in a terminal.",
		failed:               "That did not work. agent.log in the logs folder says why.",
		started:              "Askorus is running. Phones can use this PC.",
		keyEnds:              "This PC's Tailscale sign-in ends on %s. Then sign in again in the setup window.",
		aiEnds:               "The %s sign-in ends soon. Sign in again in the setup window.",
		aiSignedOut:          "The %s sign-in has ended. Sign in again in the setup window.",
		pairAsks:             "A phone waits to pair with this PC. Answer in the window on the screen.",
		updated:              "The Askorus agent was updated to %s.",
		rolledBack:           "Version %s did not come up, so the agent went back to the version before.",
		installCopied:        "The install command was copied. Paste it into PowerShell and run it.",
		copiedClaude:         "The Claude Code install command was copied (from Anthropic's official Claude Code setup page). It runs a script downloaded from the internet. Paste it into PowerShell and run it.",
		copiedCodex:          "The Codex install command was copied (from OpenAI's official Codex repository). It runs a script downloaded from the internet, bypassing PowerShell's execution policy. Paste it into PowerShell and run it.",
		aiLoginFailed:        "The sign-in window did not open. See askorus-agent check in a terminal.",
	},
}

func wordsFor(lang string) words {
	if w, ok := wordsBy[lang]; ok {
		return w
	}
	return wordsBy[LangEn]
}

// Confirm is what the icon asks before it sends r (Item.Confirm).
func Confirm(s Snapshot, r Request) string {
	w := wordsFor(s.Lang)
	switch r.Do {
	case DoRevoke:
		name := r.Arg
		for _, d := range s.Devices {
			if d.ID == r.Arg {
				name = d.Name
			}
		}
		return fmt.Sprintf(w.confirmRevoke, name)
	case DoTailscaleLogout:
		return w.confirmLogout
	case DoUpdateStart:
		text := fmt.Sprintf(w.confirmUpdate, r.Arg)
		if s.Update.BusyAsks > 0 || s.Update.BusyFolders > 0 {
			text += fmt.Sprintf(w.busy, s.Update.BusyAsks, s.Update.BusyFolders)
		}
		return text
	case DoQuit:
		return w.confirmQuit
	}
	return ""
}

// About is the About box.
func About(s Snapshot) string {
	return fmt.Sprintf(wordsFor(s.Lang).about, s.Update.Current)
}

// The balloons the agent sends after a request (decision O: one per event).
const (
	NoteNewer                = "newer"
	NoteUpToDate             = "up-to-date"
	NoteCheckFailed          = "check-failed"
	NoteUpdateRefused        = "update-refused"
	NoteUpdateChanged        = "update-changed"
	NoteUpdateFailedRecently = "update-failed-recently"
	NoteUpdateOff            = "update-off"
	NoteNoLoginLink          = "no-login-link"
	NoteAutostartFailed      = "autostart-failed"
	NoteFailed               = "failed"
	// NoteStarted is said when the agent was started from Explorer or the
	// Start menu and its setup is done (part 29).
	NoteStarted = "started"
	// Told once each (decision O, Due): arg is a date or a version or an
	// AI's name.
	NoteKeyEnds     = "key-ends"
	NoteAIEnds      = "ai-ends"
	NoteAISignedOut = "ai-signed-out"
	NotePairAsks    = "pair-asks"
	NoteUpdated     = "updated"
	NoteRolledBack  = "rolled-back"
	// The setup window's AI step.
	NoteInstallCopied = "install-copied"
	NoteAILoginFailed = "ai-login-failed"
)

// Note is the balloon of kind in lang; arg fills a version where the kind
// has one.
func Note(lang, kind, arg string) Notice {
	w := wordsFor(lang)
	var text string
	switch kind {
	case NoteNewer:
		text = fmt.Sprintf(w.newer, arg)
	case NoteUpToDate:
		text = fmt.Sprintf(w.upToDate, arg)
	case NoteCheckFailed:
		text = w.checkFailed
	case NoteUpdateRefused:
		text = w.updateRefused
	case NoteUpdateChanged:
		text = w.updateChanged
	case NoteUpdateFailedRecently:
		text = w.updateFailedRecently
	case NoteUpdateOff:
		text = w.updateOff
	case NoteNoLoginLink:
		text = w.noLoginLink
	case NoteAutostartFailed:
		text = w.autostartFailed
	case NoteStarted:
		text = w.started
	case NoteKeyEnds:
		text = fmt.Sprintf(w.keyEnds, arg)
	case NoteAIEnds:
		text = fmt.Sprintf(w.aiEnds, arg)
	case NoteAISignedOut:
		text = fmt.Sprintf(w.aiSignedOut, arg)
	case NotePairAsks:
		text = w.pairAsks
	case NoteUpdated:
		text = fmt.Sprintf(w.updated, arg)
	case NoteRolledBack:
		text = fmt.Sprintf(w.rolledBack, arg)
	case NoteInstallCopied: // arg: the AI's id; where the command is from and what it does
		switch arg {
		case "claude":
			text = w.copiedClaude
		case "codex":
			text = w.copiedCodex
		default:
			text = w.installCopied
		}
	case NoteAILoginFailed:
		text = w.aiLoginFailed
	default:
		text = w.failed
	}
	return Notice{Title: "Askorus", Text: text}.Fit()
}
