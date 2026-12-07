package tray

import "strings"

// The two languages the icon speaks (decision P of part 29): Korean when
// Windows shows Korean, English otherwise.
const (
	LangKo = "ko"
	LangEn = "en"
)

// PickLang turns a language tag (such as "ko-KR" or "en-US") into LangKo
// or LangEn.
func PickLang(tag string) string {
	t := strings.ToLower(strings.TrimSpace(tag))
	if t == "ko" || strings.HasPrefix(t, "ko-") || strings.HasPrefix(t, "ko_") {
		return LangKo
	}
	return LangEn
}

// text is every string the icon shows, in one language. Words follow
// docs/brand/README.md: 버전 and 업데이트, no long dash.
type text struct {
	connected, attention, updating, updateKnown              string
	phones, phone1, ais, ai1                                 string
	pairAsks, signIn, keyExpiring, noAI, aiExpiring, noPhone string

	openSetup, devices, noDevices, disconnect                             string
	tailscaleIn, tailscaleOut                                             string
	checkUpdate, updateTo, updatesOff, updateRunning, autostart, openLogs string
	about, quit                                                           string
}

var texts = map[string]text{
	LangKo: {
		connected:   "연결됨",
		attention:   "확인 필요",
		updating:    "업데이트 중",
		updateKnown: "새 버전 %s",
		phones:      "폰 %d대",
		phone1:      "폰 %d대",
		ais:         "AI %d개",
		ai1:         "AI %d개",
		pairAsks:    "폰이 연결을 기다림",
		signIn:      "Tailscale 로그인 필요",
		keyExpiring: "Tailscale 로그인이 곧 끝남",
		noAI:        "쓸 수 있는 AI 없음",
		aiExpiring:  "%s 로그인이 곧 끝남",
		noPhone:     "짝 맺은 폰 없음",

		openSetup:     "설정 도우미 열기",
		devices:       "짝 맺은 기기",
		noDevices:     "짝 맺은 폰 없음",
		disconnect:    "%s 연결 끊기…",
		tailscaleIn:   "Tailscale 로그인",
		tailscaleOut:  "Tailscale 로그아웃…",
		checkUpdate:   "업데이트 확인",
		updateTo:      "%s 버전으로 업데이트…",
		updatesOff:    "업데이트 꺼짐",
		updateRunning: "업데이트 중…",
		autostart:     "로그인할 때 켜기",
		openLogs:      "기록 폴더 열기",
		about:         "정보",
		quit:          "끝내기…",
	},
	LangEn: {
		connected:   "Connected",
		attention:   "Needs attention",
		updating:    "Updating",
		updateKnown: "New version %s",
		phones:      "%d phones",
		phone1:      "%d phone",
		ais:         "%d AIs",
		ai1:         "%d AI",
		pairAsks:    "A phone is waiting to connect",
		signIn:      "Sign in to Tailscale",
		keyExpiring: "Tailscale sign-in ends soon",
		noAI:        "No AI ready",
		aiExpiring:  "%s sign-in ends soon",
		noPhone:     "No paired phone",

		openSetup:     "Open setup",
		devices:       "Paired devices",
		noDevices:     "No paired phones",
		disconnect:    "Disconnect %s…",
		tailscaleIn:   "Sign in to Tailscale",
		tailscaleOut:  "Sign out of Tailscale…",
		checkUpdate:   "Check for updates",
		updateTo:      "Update to %s…",
		updatesOff:    "Updates are off",
		updateRunning: "Updating…",
		autostart:     "Start at sign-in",
		openLogs:      "Open logs folder",
		about:         "About",
		quit:          "Quit…",
	},
}

// textFor is the strings of lang, English for a language it does not know.
func textFor(lang string) text {
	if t, ok := texts[lang]; ok {
		return t
	}
	return texts[LangEn]
}
