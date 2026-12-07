package tray

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// ready is a PC with everything done: signed in, an AI, a phone.
func ready(lang string) Snapshot {
	return Snapshot{
		Lang:      lang,
		Tailnet:   Tailnet{SignedIn: true, Account: "someone@example.com", KeyExpiry: now.Add(90 * 24 * time.Hour)},
		Devices:   []Device{{ID: "a1b2c3d4e5f6", Name: "Galaxy S23"}, {ID: "0123456789ab", Name: "Galaxy S10"}},
		AIs:       []AI{{ID: "claude", Name: "Claude Code", State: AIReady}, {ID: "codex", Name: "Codex", State: AIReady}, {ID: "opencode", Name: "OpenCode", State: AIMissing}},
		Update:    Update{On: true, Can: true, Current: "0.7.0"},
		Autostart: true,
		SetupDone: true,
		Logs:      "logs",
		Now:       now,
	}
}

func TestIconAndReasons(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*Snapshot)
		icon    Icon
		reasons []Reason
	}{
		{"all done", func(*Snapshot) {}, IconConnected, nil},
		{"never expires", func(s *Snapshot) { s.Tailnet.KeyExpiry = time.Time{} }, IconConnected, nil},
		{"not signed in", func(s *Snapshot) { s.Tailnet = Tailnet{} }, IconAttention, []Reason{ReasonSignIn}},
		{"key ends in 6 days", func(s *Snapshot) { s.Tailnet.KeyExpiry = now.Add(6 * 24 * time.Hour) }, IconAttention, []Reason{ReasonKeyExpiring}},
		{"key ends in 8 days", func(s *Snapshot) { s.Tailnet.KeyExpiry = now.Add(8 * 24 * time.Hour) }, IconConnected, nil},
		{"no AI ready", func(s *Snapshot) {
			s.AIs = []AI{{ID: "claude", State: AISignedOut}, {ID: "codex", State: AIMissing}}
		}, IconAttention, []Reason{ReasonNoAI}},
		{"no AI at all", func(s *Snapshot) { s.AIs = nil }, IconAttention, []Reason{ReasonNoAI}},
		// One AI the person does not use, signed out, does not keep the dot on.
		{"one AI signed out", func(s *Snapshot) { s.AIs[1].State = AISignedOut }, IconConnected, nil},
		{"an AI's sign-in ends soon", func(s *Snapshot) { s.AIs[0].State = AIExpiring }, IconAttention, []Reason{ReasonAIExpiring}},
		{"no phone", func(s *Snapshot) { s.Devices = nil }, IconAttention, []Reason{ReasonNoPhone}},
		{"a phone asks", func(s *Snapshot) { s.PairAsks = true }, IconAttention, []Reason{ReasonPairAsks}},
		{"newer version known", func(s *Snapshot) { s.Update.Latest, s.Update.Newer = "0.7.1", true }, IconUpdate, nil},
		{"newer, but updates off", func(s *Snapshot) { s.Update.On, s.Update.Latest, s.Update.Newer = false, "0.7.1", true }, IconConnected, nil},
		{"updating", func(s *Snapshot) { s.Update.Running = true; s.Devices = nil }, IconUpdating, []Reason{ReasonNoPhone}},
		{"attention before an update", func(s *Snapshot) { s.Update.Latest, s.Update.Newer = "0.7.1", true; s.Tailnet = Tailnet{} }, IconAttention, []Reason{ReasonSignIn}},
		{"most urgent first", func(s *Snapshot) {
			s.Tailnet, s.Devices, s.PairAsks, s.AIs = Tailnet{}, nil, true, nil
		}, IconAttention, []Reason{ReasonPairAsks, ReasonSignIn, ReasonNoAI, ReasonNoPhone}},
	}
	for _, c := range cases {
		s := ready(LangEn)
		c.change(&s)
		if got := IconFor(s); got != c.icon {
			t.Errorf("%s: icon %v, want %v", c.name, got, c.icon)
		}
		if got := Reasons(s); !slices.Equal(got, c.reasons) {
			t.Errorf("%s: reasons %v, want %v", c.name, got, c.reasons)
		}
	}
}

func TestStatusLine(t *testing.T) {
	cases := []struct {
		lang   string
		change func(*Snapshot)
		want   string
	}{
		{LangKo, func(*Snapshot) {}, "Askorus · 연결됨 · 폰 2대 · AI 2개"},
		{LangEn, func(*Snapshot) {}, "Askorus · Connected · 2 phones · 2 AIs"},
		{LangEn, func(s *Snapshot) { s.Devices = s.Devices[:1]; s.AIs = s.AIs[:1] }, "Askorus · Connected · 1 phone · 1 AI"},
		{LangKo, func(s *Snapshot) { s.Tailnet = Tailnet{} }, "Askorus · 확인 필요: Tailscale 로그인 필요"},
		{LangEn, func(s *Snapshot) { s.AIs[0].State = AIExpiring }, "Askorus · Needs attention: Claude Code sign-in ends soon"},
		{LangKo, func(s *Snapshot) { s.PairAsks = true }, "Askorus · 확인 필요: 폰이 연결을 기다림"},
		{LangKo, func(s *Snapshot) { s.Update.Latest, s.Update.Newer = "0.7.1", true }, "Askorus · 새 버전 0.7.1"},
		{LangEn, func(s *Snapshot) { s.Update.Running = true }, "Askorus · Updating"},
		{"fr", func(*Snapshot) {}, "Askorus · Connected · 2 phones · 2 AIs"},
	}
	for _, c := range cases {
		s := ready(c.lang)
		c.change(&s)
		if got := StatusLine(s); got != c.want {
			t.Errorf("%s: %q, want %q", c.lang, got, c.want)
		}
	}
}

// The tooltip fits the 127 UTF-16 units Windows keeps, cut between
// characters, also when an AI's name is long and holds characters outside
// the BMP (two units each).
func TestTooltipFits(t *testing.T) {
	s := ready(LangEn)
	s.AIs[0].State = AIExpiring
	s.AIs[0].Name = strings.Repeat("😀a", 80)
	tip := Tooltip(s)
	if n := len(utf16.Encode([]rune(tip))); n > TipMax {
		t.Fatalf("%d units", n)
	}
	if !strings.HasSuffix(tip, "…") || strings.ContainsRune(tip, '�') {
		t.Fatalf("cut badly: %q", tip)
	}
	if short := ready(LangEn); Tooltip(short) != StatusLine(short) {
		t.Fatal("a short line was cut")
	}
}

func TestIconString(t *testing.T) {
	for i, want := range []string{"connected", "attention", "update", "updating"} {
		if got := Icon(i).String(); got != want {
			t.Errorf("%d: %q", i, got)
		}
	}
}
