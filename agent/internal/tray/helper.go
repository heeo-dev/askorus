package tray

import "fmt"

// The setup window (part 29): the steps of `askorus-agent setup` as one
// checklist, each with a mark and at most one button, and the paired
// devices with a button to disconnect each. The order is a suggestion
// only; nothing is locked. It has no way to pair a phone (decision I): a
// phone pairs from the app, and the PC answers in the window that comes up
// then. The AI step has a line for each AI (ai.go).

// The marks of a step.
const (
	MarkOK   = "ok"   // ✓ done
	MarkTodo = "todo" // ! wants the person
	MarkWait = "wait" // ○ not yet
)

// MarkText is the mark as the window draws it.
func MarkText(mark string) string {
	switch mark {
	case MarkOK:
		return "✓"
	case MarkTodo:
		return "!"
	}
	return "○"
}

// HelperStep is one line of the checklist.
type HelperStep struct {
	ID     string `json:"id"` // one of the Step values
	Mark   string `json:"mark"`
	Title  string `json:"title"`
	Note   string `json:"note"`
	Button *Item  `json:"button,omitempty"`
}

// The steps, in order.
const (
	StepAgent     = "agent"
	StepTailscale = "tailscale"
	StepAI        = "ai"
	StepPhone     = "phone"
)

// HelperDevice is a paired device with its Disconnect button.
type HelperDevice struct {
	Name   string `json:"name"`
	Button Item   `json:"button"`
}

// HelperView is everything the setup window shows.
type HelperView struct {
	Title string       `json:"title"`
	Intro string       `json:"intro"`
	Steps []HelperStep `json:"steps"`
	// AIs are the AI step's lines, drawn under it.
	AIs          []HelperAI     `json:"ais,omitempty"`
	DevicesTitle string         `json:"devicesTitle"`
	NoDevices    string         `json:"noDevices,omitempty"` // shown when Devices is empty
	Devices      []HelperDevice `json:"devices,omitempty"`
	// More is the number of paired devices not listed (HelperMaxDevices).
	More  int    `json:"more,omitempty"`
	Close string `json:"close"`
	lang  string // for MoreText
}

// helperText is the setup window's strings in one language. Words follow
// docs/brand/README.md: 버전 and 업데이트, no long dash.
type helperText struct {
	title, intro                                       string
	agent, agentOn, agentAutostartOff, autostartButton string
	tailscale, tsSignedIn, tsSignedInAs, tsSignIn      string
	tsExpiring, signInButton                           string
	ai, aiSome, aiNone                                 string
	aiReadyOne, aiEnding, aiSignedOut, agySignIn       string
	aiMissing                                          string
	// codexInstall: what Codex's install command does, on its line before
	// the copy (the balloon after it does not show with notifications off).
	codexInstall                           string
	installPage, copyInstall               string
	phone, phoneNone, phoneSome, phoneAsks string
	playStore                              string
	devices, noDevices, disconnect, close  string
	moreDevices                            string
}

// PlayStorePage is the phone app's page on Google Play (the README's link).
const PlayStorePage = "https://play.google.com/store/apps/details?id=app.askorus"

// HelperMaxDevices is the most devices the setup window lists; the rest
// are a line that points at askorus-agent devices. The window does not
// scroll.
const HelperMaxDevices = 8

// MoreText is the line for n devices not listed.
func (v HelperView) MoreText(n int) string {
	return fmt.Sprintf(helperTextFor(v.lang).moreDevices, n)
}

var helperTexts = map[string]helperText{
	LangKo: {
		title:             "Askorus 설정 도우미",
		intro:             "아래 단계를 마치면 폰에서 이 PC의 AI에게 물을 수 있습니다. 순서대로 하지 않아도 됩니다.",
		agent:             "1. 에이전트",
		agentOn:           "켜져 있고, 로그인할 때 켜집니다.",
		agentAutostartOff: "켜져 있습니다. 로그인할 때는 켜지지 않습니다.",
		autostartButton:   "로그인할 때 켜기",
		tailscale:         "2. Tailscale",
		tsSignedIn:        "로그인되어 있습니다. 폰에서도 같은 계정으로 로그인하세요.",
		tsSignedInAs:      "%s 계정으로 로그인되어 있습니다. 폰에서도 같은 계정으로 로그인하세요.",
		tsSignIn:          "폰과 같은 Tailscale 계정으로 로그인하세요. 로그인은 브라우저에서 합니다.",
		tsExpiring:        "로그인이 %s에 끝납니다. 끝나면 여기서 다시 로그인하세요.",
		signInButton:      "로그인",
		ai:                "3. AI",
		aiSome:            "%d개 준비됨. 하나만 있어도 폰에서 물을 수 있습니다.",
		aiNone:            "쓸 수 있는 AI가 없습니다. 아래에서 하나를 설치하고 로그인하세요.",
		aiReadyOne:        "준비됨",
		aiEnding:          "로그인이 곧 끝납니다.",
		aiSignedOut:       "로그인이 필요합니다.",
		agySignIn:         "터미널에서 agy를 한 번 실행하고 Google 계정으로 로그인하세요.",
		aiMissing:         "이 PC에 없습니다.",
		codexInstall:      "설치 명령(출처: OpenAI의 공식 Codex 저장소 안내)은 인터넷에서 받은 스크립트를 PowerShell 실행 정책을 우회해 바로 실행합니다.",
		installPage:       "설치 페이지",
		copyInstall:       "설치 명령 복사",
		phone:             "4. 폰",
		phoneNone:         "Google Play에서 폰에 Askorus 앱을 설치하세요. 앱에서 이 PC를 고르고 짝 맺기를 누르면, 이 PC에 묻는 창이 뜹니다.",
		phoneSome:         "짝 맺은 폰 %d대. 다른 폰도 앱에서 이 PC를 고르고 짝 맺기를 누르면, 이 PC에 묻는 창이 뜹니다.",
		phoneAsks:         "폰이 이 PC와 짝 맺기를 기다립니다. 화면에 뜬 창에서 답하세요.",
		playStore:         "Google Play 열기",
		devices:           "짝 맺은 기기",
		noDevices:         "짝 맺은 폰이 없습니다.",
		disconnect:        "연결 끊기",
		close:             "닫기",
		moreDevices:       "외 %d대는 터미널에서 askorus-agent devices로 보고 끊을 수 있습니다.",
	},
	LangEn: {
		title:             "Askorus setup",
		intro:             "Finish the steps below to ask this PC's AIs from your phone. Any order is fine.",
		agent:             "1. Agent",
		agentOn:           "Running, and starts at sign-in.",
		agentAutostartOff: "Running. It does not start at sign-in.",
		autostartButton:   "Start at sign-in",
		tailscale:         "2. Tailscale",
		tsSignedIn:        "Signed in. Sign in with the same account on your phone.",
		tsSignedInAs:      "Signed in as %s. Sign in with the same account on your phone.",
		tsSignIn:          "Sign in with the same Tailscale account as your phone. You sign in in your browser.",
		tsExpiring:        "The sign-in ends on %s. Then sign in again here.",
		signInButton:      "Sign in",
		ai:                "3. AI",
		aiSome:            "%d ready. One is enough to ask from your phone.",
		aiNone:            "No AI is ready. Install one below and sign in.",
		aiReadyOne:        "Ready",
		aiEnding:          "The sign-in ends soon.",
		aiSignedOut:       "Not signed in.",
		agySignIn:         "Run agy once in a terminal and sign in with your Google account.",
		aiMissing:         "Not on this PC.",
		codexInstall:      "Its install command (from OpenAI's official Codex repository) runs a script downloaded from the internet, bypassing PowerShell's execution policy.",
		installPage:       "Install page",
		copyInstall:       "Copy install command",
		phone:             "4. Phone",
		phoneNone:         "Install the Askorus app on your phone from Google Play. In the app, pick this PC and tap pair: a window then asks on this PC.",
		phoneSome:         "%d paired. Another phone pairs the same way: pick this PC in the app and tap pair, and a window asks on this PC.",
		phoneAsks:         "A phone waits to pair with this PC. Answer in the window on the screen.",
		playStore:         "Open Google Play",
		devices:           "Paired devices",
		noDevices:         "No phone is paired.",
		disconnect:        "Disconnect",
		close:             "Close",
		moreDevices:       "%d more: see and disconnect them with askorus-agent devices in a terminal.",
	},
}

func helperTextFor(lang string) helperText {
	if t, ok := helperTexts[lang]; ok {
		return t
	}
	return helperTexts[LangEn]
}

// Helper is the setup window for s.
func Helper(s Snapshot) HelperView {
	t := helperTextFor(s.Lang)
	v := HelperView{Title: t.title, Intro: t.intro, DevicesTitle: t.devices, Close: t.close, lang: s.Lang}

	agent := HelperStep{ID: StepAgent, Mark: MarkOK, Title: t.agent, Note: t.agentOn}
	if !s.Autostart {
		agent.Mark, agent.Note = MarkTodo, t.agentAutostartOff
		agent.Button = &Item{Label: t.autostartButton, Enabled: true, Request: autostartRequest(true)}
	}

	ts := HelperStep{ID: StepTailscale, Mark: MarkOK, Title: t.tailscale}
	switch {
	case !s.Tailnet.SignedIn:
		ts.Mark, ts.Note = MarkTodo, t.tsSignIn
		ts.Button = &Item{Label: t.signInButton, Enabled: true, Request: &Request{Do: DoTailscaleLogin}}
	case !s.Tailnet.KeyExpiry.IsZero() && s.Tailnet.KeyExpiry.Sub(s.Now) < KeyWarn:
		ts.Mark, ts.Note = MarkTodo, fmt.Sprintf(t.tsExpiring, s.Tailnet.KeyExpiry.Local().Format("2006-01-02 15:04"))
	case s.Tailnet.Account != "":
		ts.Note = fmt.Sprintf(t.tsSignedInAs, s.Tailnet.Account)
	default:
		ts.Note = t.tsSignedIn
	}

	ai := HelperStep{ID: StepAI, Title: t.ai}
	ai.Mark, ai.Note = aiStepNote(t, s)
	v.AIs = aiRows(t, s)

	// The button only opens the app's page: pairing starts on the phone
	// (decision I).
	phone := HelperStep{ID: StepPhone, Mark: MarkWait, Title: t.phone, Note: t.phoneNone,
		Button: &Item{Label: t.playStore, Enabled: true, Local: LocalPlayStore}}
	switch {
	case s.PairAsks:
		phone.Mark, phone.Note = MarkTodo, t.phoneAsks
	case len(s.Devices) > 0:
		phone.Mark, phone.Note = MarkOK, fmt.Sprintf(t.phoneSome, len(s.Devices))
	}
	v.Steps = []HelperStep{agent, ts, ai, phone}

	if len(s.Devices) == 0 {
		v.NoDevices = t.noDevices
	}
	for i, d := range s.Devices {
		if i == HelperMaxDevices {
			v.More = len(s.Devices) - i
			break
		}
		v.Devices = append(v.Devices, HelperDevice{Name: d.Name,
			Button: Item{Label: t.disconnect, Enabled: true, Request: &Request{Do: DoRevoke, Arg: d.ID}, Confirm: true}})
	}
	return v
}
