package tray

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Every message of installing and uninstalling is there in both languages,
// and follows the brand's words (no long dash, 버전 not 판).
func TestInstallTextsComplete(t *testing.T) {
	for _, lang := range []string{LangKo, LangEn} {
		v := reflect.ValueOf(installTexts[lang])
		var all []string
		var names []string
		for i := range v.NumField() {
			if v.Field(i).Kind() == reflect.String {
				all, names = append(all, v.Field(i).String()), append(names, v.Type().Field(i).Name)
			}
		}
		for _, step := range []string{StepPath, StepAutostart, StepShell, StepStop, StepSettings, StepShortcut, StepProgram, StepEntry, StepLock} {
			all, names = append(all, installTexts[lang].steps[step]), append(names, "step "+step)
		}
		for i, s := range all {
			name := names[i]
			if s == "" {
				t.Errorf("%s %s is empty", lang, name)
			}
			if strings.Contains(s, "—") {
				t.Errorf("%s %s has a long dash", lang, name)
			}
			if lang == LangKo && (strings.Contains(s, "판") || strings.Contains(s, "갈리")) {
				t.Errorf("%s %s: %q", lang, name, s)
			}
		}
	}
}

// The install form asks with both choices on (decision L); the uninstall
// form deletes the settings only when asked (decision M).
func TestInstallForms(t *testing.T) {
	place := `C:\Users\someone\AppData\Local\Programs\Askorus`
	for _, lang := range []string{LangKo, LangEn} {
		f := InstallForm(lang, place)
		if len(f.Checks) != 2 || !f.Checks[InstallCheckAutostart].On || !f.Checks[InstallCheckPath].On {
			t.Errorf("%s install checks %+v", lang, f.Checks)
		}
		if !strings.Contains(strings.Join(f.Texts, "\n"), place) || f.OK == "" || f.Cancel == "" {
			t.Errorf("%s install form %+v", lang, f)
		}
		u := UninstallForm(lang, place)
		if len(u.Checks) != 1 || u.Checks[UninstallCheckAll].On {
			t.Errorf("%s uninstall checks %+v", lang, u.Checks)
		}
		if !strings.Contains(strings.Join(u.Texts, "\n"), place) {
			t.Errorf("%s uninstall form %+v", lang, u)
		}
	}
}

func TestInstallSay(t *testing.T) {
	kinds := map[string][]any{
		SayElevated: nil, SayDevBuild: {"0.7.0-dev"}, SayInstalled: nil, SayInstallFailed: {"why"},
		SayInstallPartly: {"steps"}, SayStartFailed: {"why"}, SayNewerFile: {"0.7.1", "0.7.0"},
		SayOldInstall: {"0.4.0", "irm x | iex"}, SayBrokenInstall: {"askorus-agent.exe", "irm x | iex"},
		SayBusy: nil, SayRunning: nil, SayUninstalled: {`C:\x`}, SayUninstalledAll: nil, SayUninstallLeft: {"left"}, SayFailed: {"why"},
		SayUninstallRefused: {"why"}, SayUninstallStopped: {"step: why"},
	}
	for _, lang := range []string{LangKo, LangEn} {
		for kind, args := range kinds {
			title, text := InstallSay(lang, kind, args...)
			if title == "" || text == "" || strings.Contains(text, "%!") {
				t.Errorf("%s %s: %q %q", lang, kind, title, text)
			}
			for _, a := range args {
				if !strings.Contains(text, fmt.Sprint(a)) {
					t.Errorf("%s %s does not say %v: %q", lang, kind, a, text)
				}
			}
		}
	}
	if _, text := InstallSay(LangKo, SayNewerFile, "0.7.1", "0.7.0"); !strings.Contains(text, "업데이트 확인") {
		t.Errorf("newer file does not point at Check for updates: %q", text)
	}
}

// The forms fit at every display scale and text size, in both languages.
func TestLayoutForm(t *testing.T) {
	place := `C:\Users\someone-with-a-long-name\AppData\Local\Programs\Askorus`
	for _, lang := range []string{LangKo, LangEn} {
		for _, f := range []FormView{InstallForm(lang, place), UninstallForm(lang, place)} {
			for _, dpi := range []int{96, 120, 144, 192} {
				for _, text := range []int{100, 150, 225} {
					sc := dpi * text / 100
					m := fakeMeasure(7*sc/96, 17*sc/96)
					l := LayoutForm(f, m, dpi)
					name := fmt.Sprintf("%s %s %d dpi %d%%", lang, f.Title, dpi, text)
					checkLayout(t, name, l, m)
					checks, ok, cancel := 0, 0, 0
					for _, c := range l.Controls {
						switch {
						case c.Kind == KindCheck:
							if c.Action != checks {
								t.Errorf("%s: check %d has action %d", name, checks, c.Action)
							}
							checks++
						case c.Kind == KindButton && c.Action == ActionOK:
							ok++
						case c.Kind == KindButton && c.Action == ActionClose:
							cancel++
						}
					}
					if checks != len(f.Checks) || ok != 1 || cancel != 1 {
						t.Errorf("%s: %d checks, %d OK, %d Cancel", name, checks, ok, cancel)
					}
				}
			}
		}
	}
}

// A step has a name in each language; an unknown one is said as it is.
func TestInstallStep(t *testing.T) {
	if InstallStep(LangKo, StepPath) == InstallStep(LangEn, StepPath) {
		t.Error("the step has one name in both languages")
	}
	if got := InstallStep(LangKo, "nope"); got != "nope" {
		t.Errorf("unknown step %q", got)
	}
}
