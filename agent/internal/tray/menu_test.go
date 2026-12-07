package tray

import (
	"strings"
	"testing"
)

// labels lists the menu's labels, children after their parent with "›".
func labels(items []Item) []string {
	var out []string
	for _, it := range items {
		if it.Separator {
			out = append(out, "-")
			continue
		}
		out = append(out, it.Label)
		for _, c := range labels(it.Children) {
			out = append(out, "› "+c)
		}
	}
	return out
}

func walk(items []Item, f func(Item)) {
	for _, it := range items {
		f(it)
		walk(it.Children, f)
	}
}

// With the setup window (PR-4) the status line opens it and the menu has
// an item for it.
func TestMenuKorean(t *testing.T) {
	s := ready(LangKo)
	s.Setup = true
	got := strings.Join(labels(Menu(s)), "\n")
	want := strings.Join([]string{
		"Askorus · 연결됨 · 폰 2대 · AI 2개",
		"-",
		"설정 도우미 열기",
		"짝 맺은 기기",
		"› Galaxy S23 연결 끊기…",
		"› Galaxy S10 연결 끊기…",
		"Tailscale 로그아웃…",
		"업데이트 확인",
		"-",
		"로그인할 때 켜기",
		"기록 폴더 열기",
		"정보",
		"-",
		"끝내기…",
	}, "\n")
	if got != want {
		t.Fatalf("menu:\n%s\nwant:\n%s", got, want)
	}
}

func TestMenuEnglish(t *testing.T) {
	s := ready(LangEn)
	s.Tailnet = Tailnet{}
	s.Devices = nil
	s.Autostart = false
	got := strings.Join(labels(Menu(s)), "\n")
	want := strings.Join([]string{
		"Askorus · Needs attention: Sign in to Tailscale",
		"-",
		"Paired devices",
		"› No paired phones",
		"Sign in to Tailscale",
		"Check for updates",
		"-",
		"Start at sign-in",
		"Open logs folder",
		"About",
		"-",
		"Quit…",
	}, "\n")
	if got != want {
		t.Fatalf("menu:\n%s\nwant:\n%s", got, want)
	}
}

// Until the agent has the setup window, the status line does nothing and
// no item opens it; without a logs folder that item is off.
func TestMenuWithoutSetup(t *testing.T) {
	s := ready(LangEn)
	items := Menu(s)
	if items[0].Enabled || items[0].Local != "" {
		t.Errorf("status line %+v", items[0])
	}
	walk(items, func(it Item) {
		if it.Local == LocalOpenSetup {
			t.Errorf("%q opens the setup window", it.Label)
		}
		if it.Local == LocalOpenLogs && !it.Enabled {
			t.Errorf("logs folder off with a folder")
		}
	})
	s.Setup = true
	if items := Menu(s); !items[0].Enabled || items[0].Local != LocalOpenSetup {
		t.Errorf("status line with setup %+v", items[0])
	}
	s.Logs = ""
	walk(Menu(s), func(it Item) {
		if it.Local == LocalOpenLogs && it.Enabled {
			t.Errorf("logs folder on without a folder")
		}
	})
}

// Every request in the menu is one the agent takes; the ones that change
// what the person may regret are asked about first; local items send nothing.
func TestMenuRequests(t *testing.T) {
	s := ready(LangEn)
	s.Update.Latest, s.Update.Newer = "0.7.1", true
	seen := map[string]Item{}
	walk(Menu(s), func(it Item) {
		if it.Request == nil {
			return
		}
		if it.Local != "" {
			t.Errorf("%q is both local and a request", it.Label)
		}
		if _, err := EncodeRequest(*it.Request); err != nil {
			t.Errorf("%q: %v", it.Label, err)
		}
		seen[it.Request.Do] = it
	})
	for _, do := range []string{DoRevoke, DoTailscaleLogout, DoUpdateStart, DoQuit} {
		if it, ok := seen[do]; !ok || !it.Confirm {
			t.Errorf("%s: in the menu %v, asked first %v", do, ok, it.Confirm)
		}
	}
	if it := seen[DoUpdateStart]; it.Request.Arg != "0.7.1" || it.Label != "Update to 0.7.1…" {
		t.Errorf("update: %+v", it)
	}
	if it := seen[DoAutostart]; it.Request.Arg != "off" || !it.Checked || it.Confirm {
		t.Errorf("autostart on: %+v", it)
	}
	s.Autostart = false
	walk(Menu(s), func(it Item) {
		if it.Request != nil && it.Request.Do == DoAutostart && (it.Request.Arg != "on" || it.Checked) {
			t.Errorf("autostart off: %+v", it)
		}
	})
}

// There is no way to open a pairing window from the icon (decision I).
func TestMenuHasNoAddAPhone(t *testing.T) {
	for _, lang := range []string{LangKo, LangEn} {
		for _, l := range labels(Menu(ready(lang))) {
			low := strings.ToLower(l)
			if strings.Contains(low, "add a phone") || strings.Contains(l, "폰 추가") || strings.Contains(low, "pair ") {
				t.Errorf("%s: %q", lang, l)
			}
		}
	}
}

func TestMenuUpdateItem(t *testing.T) {
	cases := []struct {
		name    string
		u       Update
		label   string
		enabled bool
		do      string
	}{
		{"nothing newer known", Update{On: true, Can: true, Current: "0.7.0"}, "Check for updates", true, DoUpdateCheck},
		{"newer known", Update{On: true, Can: true, Current: "0.7.0", Latest: "0.7.1", Newer: true}, "Update to 0.7.1…", true, DoUpdateStart},
		{"off", Update{Can: true, Latest: "0.7.1", Newer: true}, "Updates are off", false, ""},
		{"cannot update itself", Update{On: true, Latest: "0.7.1", Newer: true}, "Check for updates", false, ""},
		{"under way", Update{On: true, Can: true, Running: true}, "Updating…", false, ""},
	}
	for _, c := range cases {
		it := updateItem(textFor(LangEn), Snapshot{Update: c.u})
		do := ""
		if it.Request != nil {
			do = it.Request.Do
		}
		if it.Label != c.label || it.Enabled != c.enabled || do != c.do {
			t.Errorf("%s: %+v", c.name, it)
		}
	}
	if it := updateItem(textFor(LangKo), Snapshot{Update: Update{On: true, Can: true, Latest: "0.7.1", Newer: true}}); it.Label != "0.7.1 버전으로 업데이트…" {
		t.Errorf("Korean: %q", it.Label)
	}
}
