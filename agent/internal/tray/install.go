package tray

import "fmt"

// The install window, the uninstall window and the message boxes of the
// agent opened from Explorer (part 29, PR-5): a form of a few lines of
// text, check boxes and two buttons, in the Windows display language. The
// words follow docs/brand/README.md: 버전 and 업데이트, no long dash, and
// Askorus takes 가/를/는.

// FormCheck is a check box of a form.
type FormCheck struct {
	Label string `json:"label"`
	On    bool   `json:"on"`
}

// FormView is a form: a title, lines of text, check boxes, and the OK and
// Cancel buttons.
type FormView struct {
	Title  string      `json:"title"`
	Texts  []string    `json:"texts"`
	Checks []FormCheck `json:"checks"`
	OK     string      `json:"ok"`
	Cancel string      `json:"cancel"`
}

// The check boxes of the install form, in order (decision L).
const (
	InstallCheckAutostart = 0
	InstallCheckPath      = 1
)

// UninstallCheckAll is the uninstall form's check box (decision M).
const UninstallCheckAll = 0

type installText struct {
	installTitle, installAsk, installWhere, installNoAdmin, notOfficial string
	autostart, path, install, cancel                                    string
	uninstallTitle, uninstallAsk, uninstallWhat, uninstallKeeps         string
	uninstallAll, uninstall                                             string

	elevated, devBuild, installed, installFailed, installPartly string
	startFailed, newerFile, oldInstall, brokenInstall           string
	busy, running, uninstalled, uninstalledAll, uninstallLeft   string
	failed, uninstallRefused, uninstallStopped                  string

	// The steps named in what did not work (#88 review).
	steps map[string]string
}

var installTexts = map[string]installText{
	LangKo: {
		installTitle:   "Askorus 설치",
		installAsk:     "Askorus PC 에이전트를 이 Windows 사용자에게 설치할까요?",
		installWhere:   "설치 위치: %s",
		installNoAdmin: "관리자 권한은 필요 없습니다. 이 사용자의 폴더에만 설치합니다.",
		notOfficial:    "Askorus는 Anthropic, OpenAI, Google의 공식 제품이 아닙니다.",
		autostart:      "로그인할 때 켜기",
		path:           "터미널에서 쓰기 (PATH에 넣기)",
		install:        "설치",
		cancel:         "취소",
		uninstallTitle: "Askorus 제거",
		uninstallAsk:   "Askorus PC 에이전트를 이 PC에서 지울까요?",
		uninstallWhat:  "에이전트를 끄고, 로그인할 때 켜기와 PATH, 시작 메뉴 바로 가기를 없애고, 설치 폴더(%s)를 지웁니다. 폰에서 이 PC에 연결할 수 없게 됩니다.",
		uninstallKeeps: "AI 프로그램(Claude Code 등)과 그 로그인은 그대로 둡니다.",
		uninstallAll:   "설정, 짝 맺은 폰, 이 PC의 Tailscale 로그인까지 지우기",
		uninstall:      "제거",

		elevated:         "관리자 권한으로 열었습니다. Askorus는 일반 권한으로 돌아야 합니다. 이 창을 닫고 파일을 그냥 두 번 누르세요(관리자 권한으로 실행 말고).",
		devBuild:         "이 askorus-agent는 개발용 빌드(%s)라 스스로 설치하지 않습니다. 터미널에서 askorus-agent help로 쓰는 법을 보세요.",
		installed:        "Askorus를 설치했습니다. 받은 파일은 지워도 됩니다.\n\n이제 설정 도우미가 열립니다. 작업표시줄 아이콘과 시작 메뉴의 Askorus에서도 열 수 있습니다.",
		installFailed:    "Askorus를 설치하지 못했습니다. 바뀐 것은 없습니다.\n\n%s",
		installPartly:    "Askorus를 설치했지만 다음을 하지 못했습니다.\n\n%s\n\n터미널에서 askorus-agent check로 확인하세요.",
		startFailed:      "Askorus를 설치했지만 에이전트가 켜지지 않았습니다. 시작 메뉴의 Askorus를 눌러 다시 켜 보세요.\n\n%s",
		newerFile:        "이 파일(%s)은 설치된 Askorus(%s)보다 새 버전이지만, 설치된 것을 덮어쓰지 않았습니다. 작업표시줄 아이콘 메뉴의 [업데이트 확인]으로 서명된 새 버전을 받으세요.",
		oldInstall:       "설치된 Askorus(%s)는 스스로 업데이트하지 못하는 옛 버전이라 이 파일로 바꾸지 않았습니다. PowerShell에 아래 한 줄을 붙여 넣어 실행하세요(클립보드에 복사했습니다).\n\n%s",
		brokenInstall:    "설치된 Askorus(%s)가 버전을 말하지 않아 이 파일로 바꾸지 않았습니다. PowerShell에 아래 한 줄을 붙여 넣어 실행하세요(클립보드에 복사했습니다).\n\n%s",
		busy:             "Askorus 업데이트가 진행 중입니다. 끝난 뒤 다시 해 보세요.",
		running:          "Askorus가 이미 돌고 있습니다. 작업표시줄 아이콘이 꺼져 있어 설정 도우미를 열지 못했습니다. 터미널에서 askorus-agent tray on을 실행하세요.",
		uninstalled:      "Askorus를 지웠습니다. 설정과 짝 맺은 폰은 %s에 남아 있어, 다시 설치하면 이어서 씁니다.",
		uninstalledAll:   "Askorus를 지웠습니다.",
		uninstallLeft:    "Askorus를 지웠지만 다음은 남았습니다.\n\n%s",
		failed:           "Askorus가 하지 못했습니다.\n\n%s",
		uninstallRefused: "Askorus를 지우지 않았습니다. 아무것도 바꾸지 않았습니다.\n\n%s",
		uninstallStopped: "Askorus를 다 지우지 못하고 멈췄습니다. 남은 설치는 '설정 › 앱'에서 다시 지울 수 있습니다.\n\n%s",
		steps: map[string]string{
			StepPath: "PATH에 넣기", StepAutostart: "로그인할 때 켜기", StepShell: "시작 메뉴 바로 가기와 '설정 › 앱' 항목",
			StepStop: "에이전트 끄기와 등록 지우기", StepSettings: "설정 지우기", StepShortcut: "시작 메뉴 바로 가기 지우기",
			StepProgram: "프로그램과 설치 폴더 지우기", StepEntry: "'설정 › 앱' 항목 지우기", StepLock: "업데이트 잠금",
		},
	},
	LangEn: {
		installTitle:   "Install Askorus",
		installAsk:     "Install the Askorus PC agent for this Windows user?",
		installWhere:   "Location: %s",
		installNoAdmin: "No administrator rights are needed: it goes into this user's folders only.",
		notOfficial:    "Askorus is not an official product of Anthropic, OpenAI or Google.",
		autostart:      "Start at sign-in",
		path:           "Use from a terminal (add to PATH)",
		install:        "Install",
		cancel:         "Cancel",
		uninstallTitle: "Uninstall Askorus",
		uninstallAsk:   "Remove the Askorus PC agent from this PC?",
		uninstallWhat:  "This stops the agent, removes Start at sign-in, the PATH entry and the Start menu shortcut, and deletes the install folder (%s). Phones can no longer reach this PC.",
		uninstallKeeps: "The AI programs (Claude Code and others) and their sign-ins stay as they are.",
		uninstallAll:   "Also delete the settings, the paired phones and this PC's Tailscale sign-in",
		uninstall:      "Uninstall",

		elevated:         "This was opened as administrator. Askorus must run with normal rights: close this and just double-click the file (not Run as administrator).",
		devBuild:         "This askorus-agent is a development build (%s), so it does not install itself. In a terminal, see askorus-agent help.",
		installed:        "Askorus is installed. You can delete the downloaded file.\n\nThe setup window opens now. You can also open it from the taskbar icon and from Askorus in the Start menu.",
		installFailed:    "Askorus could not be installed. Nothing was changed.\n\n%s",
		installPartly:    "Askorus is installed, but these steps did not work:\n\n%s\n\nSee askorus-agent check in a terminal.",
		startFailed:      "Askorus is installed, but the agent did not start. Open Askorus in the Start menu to start it again.\n\n%s",
		newerFile:        "This file (%s) is newer than the installed Askorus (%s), but it did not replace it. Get the signed new version with Check for updates in the taskbar icon's menu.",
		oldInstall:       "The installed Askorus (%s) is too old to update itself, so this file did not replace it. Paste this line into PowerShell and run it (it is on the clipboard):\n\n%s",
		brokenInstall:    "The installed Askorus (%s) did not say its version, so this file did not replace it. Paste this line into PowerShell and run it (it is on the clipboard):\n\n%s",
		busy:             "An Askorus update is under way. Try again when it is done.",
		running:          "Askorus already runs. Its taskbar icon is off, so the setup window could not open. In a terminal, run askorus-agent tray on.",
		uninstalled:      "Askorus is uninstalled. The settings and the paired phones stay in %s, so a new install goes on with them.",
		uninstalledAll:   "Askorus is uninstalled.",
		uninstallLeft:    "Askorus is uninstalled, but these are left:\n\n%s",
		failed:           "Askorus could not do that.\n\n%s",
		uninstallRefused: "Askorus was not uninstalled. Nothing was changed.\n\n%s",
		uninstallStopped: "Askorus could not be uninstalled completely and stopped. Uninstall what is left from Settings › Apps again.\n\n%s",
		steps: map[string]string{
			StepPath: "Add to PATH", StepAutostart: "Start at sign-in", StepShell: "Start menu shortcut and Settings › Apps entry",
			StepStop: "Stop the agent and remove its entries", StepSettings: "Delete the settings", StepShortcut: "Remove the Start menu shortcut",
			StepProgram: "Delete the program and its folder", StepEntry: "Remove the Settings › Apps entry", StepLock: "The update lock",
		},
	},
}

func installTextFor(lang string) installText {
	if t, ok := installTexts[lang]; ok {
		return t
	}
	return installTexts[LangEn]
}

// InstallForm is the install window: place is the install folder.
func InstallForm(lang, place string) FormView {
	t := installTextFor(lang)
	return FormView{
		Title:  t.installTitle,
		Texts:  []string{t.installAsk, fmt.Sprintf(t.installWhere, place), t.installNoAdmin, t.notOfficial},
		Checks: []FormCheck{{Label: t.autostart, On: true}, {Label: t.path, On: true}},
		OK:     t.install, Cancel: t.cancel,
	}
}

// UninstallForm is the uninstall window: place is the install folder.
func UninstallForm(lang, place string) FormView {
	t := installTextFor(lang)
	return FormView{
		Title:  t.uninstallTitle,
		Texts:  []string{t.uninstallAsk, fmt.Sprintf(t.uninstallWhat, place), t.uninstallKeeps},
		Checks: []FormCheck{{Label: t.uninstallAll}},
		OK:     t.uninstall, Cancel: t.cancel,
	}
}

// The message boxes of installing and uninstalling.
const (
	SayElevated       = "elevated"
	SayDevBuild       = "dev-build" // arg: the version
	SayInstalled      = "installed"
	SayInstallFailed  = "install-failed" // arg: why
	SayInstallPartly  = "install-partly" // arg: the steps that failed
	SayStartFailed    = "start-failed"   // arg: why
	SayNewerFile      = "newer-file"     // args: this file's version, the installed one
	SayOldInstall     = "old-install"    // args: the installed version, the install line
	SayBrokenInstall  = "broken-install" // args: the installed file, the install line
	SayBusy           = "busy"
	SayRunning        = "running"
	SayUninstalled    = "uninstalled" // arg: the agent folder kept
	SayUninstalledAll = "uninstalled-all"
	SayUninstallLeft  = "uninstall-left" // arg: what is left
	// SayFailed: the agent opened from Explorer or the Start menu could not
	// do its work, and there is no terminal to say why. arg: why.
	SayFailed = "failed"
	// SayUninstallRefused: uninstall changed nothing. arg: why.
	SayUninstallRefused = "uninstall-refused"
	// SayUninstallStopped: uninstall stopped at a step; the Settings ›
	// Apps entry stays. arg: the step and why.
	SayUninstallStopped = "uninstall-stopped"
)

// The steps of installing and uninstalling, as InstallStep names them.
const (
	StepPath      = "path"
	StepAutostart = "autostart"
	StepShell     = "shell"
	StepStop      = "stop"
	StepSettings  = "settings"
	StepShortcut  = "shortcut"
	StepProgram   = "program"
	StepEntry     = "entry"
	StepLock      = "lock"
)

// InstallStep is the name of a step in lang.
func InstallStep(lang, step string) string {
	if s := installTextFor(lang).steps[step]; s != "" {
		return s
	}
	return step
}

// InstallSay is the message of kind in lang, with its arguments; the
// title is the install window's.
func InstallSay(lang, kind string, args ...any) (title, text string) {
	t := installTextFor(lang)
	f := map[string]string{
		SayElevated: t.elevated, SayDevBuild: t.devBuild, SayInstalled: t.installed,
		SayInstallFailed: t.installFailed, SayInstallPartly: t.installPartly, SayStartFailed: t.startFailed,
		SayNewerFile: t.newerFile, SayOldInstall: t.oldInstall, SayBrokenInstall: t.brokenInstall,
		SayBusy: t.busy, SayRunning: t.running,
		SayUninstalled: t.uninstalled, SayUninstalledAll: t.uninstalledAll, SayUninstallLeft: t.uninstallLeft,
		SayFailed: t.failed, SayUninstallRefused: t.uninstallRefused, SayUninstallStopped: t.uninstallStopped,
	}[kind]
	if f == "" {
		return "Askorus", fmt.Sprint(args...)
	}
	title = t.installTitle
	if kind == SayFailed {
		title = "Askorus"
	}
	switch kind {
	case SayUninstalled, SayUninstalledAll, SayUninstallLeft, SayUninstallRefused, SayUninstallStopped:
		title = t.uninstallTitle
	}
	if len(args) == 0 {
		return title, f
	}
	return title, fmt.Sprintf(f, args...)
}
