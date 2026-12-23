package tray

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func helperSnap(lang string) Snapshot {
	return Snapshot{Lang: lang, Now: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)}
}

func step(v HelperView, id string) HelperStep {
	for _, s := range v.Steps {
		if s.ID == id {
			return s
		}
	}
	return HelperStep{}
}

func TestHelperNewPC(t *testing.T) {
	v := Helper(helperSnap(LangKo))
	if len(v.Steps) != 4 || v.Steps[0].ID != StepAgent || v.Steps[1].ID != StepTailscale || v.Steps[2].ID != StepAI || v.Steps[3].ID != StepPhone {
		t.Fatalf("steps %+v", v.Steps)
	}
	a := step(v, StepAgent)
	if a.Mark != MarkTodo || a.Button == nil || a.Button.Request == nil || *a.Button.Request != (Request{Do: DoAutostart, Arg: "on"}) {
		t.Errorf("agent %+v", a)
	}
	ts := step(v, StepTailscale)
	if ts.Mark != MarkTodo || ts.Button == nil || ts.Button.Request.Do != DoTailscaleLogin {
		t.Errorf("tailscale %+v", ts)
	}
	if ai := step(v, StepAI); ai.Mark != MarkTodo || ai.Button != nil {
		t.Errorf("ai %+v", ai)
	}
	p := step(v, StepPhone)
	if p.Mark != MarkWait || !strings.Contains(p.Note, "Google Play") || !strings.Contains(p.Note, "짝 맺기") {
		t.Errorf("phone %+v", p)
	}
	if v.NoDevices == "" || len(v.Devices) != 0 {
		t.Errorf("devices %+v %q", v.Devices, v.NoDevices)
	}
}

func TestHelperDone(t *testing.T) {
	s := helperSnap(LangEn)
	s.Autostart = true
	s.Tailnet = Tailnet{SignedIn: true, Account: "someone@example.com"}
	s.AIs = []AI{{ID: "claude", Name: "Claude Code", State: AIReady}, {ID: "codex", Name: "Codex", State: AISignedOut}}
	s.Devices = []Device{{ID: "a1", Name: "Galaxy"}, {ID: "b2", Name: "Pixel"}}
	v := Helper(s)
	for _, st := range v.Steps {
		if st.Mark != MarkOK || (st.Button != nil && st.ID != StepPhone) {
			t.Errorf("%s: %+v", st.ID, st)
		}
	}
	if n := step(v, StepTailscale).Note; !strings.Contains(n, "someone@example.com") {
		t.Errorf("tailscale note %q", n)
	}
	if n := step(v, StepAI).Note; n != "1 ready. One is enough to ask from your phone." {
		t.Errorf("ai note %q", n)
	}
	if v.NoDevices != "" || len(v.Devices) != 2 {
		t.Fatalf("devices %+v", v.Devices)
	}
	for i, d := range v.Devices {
		r := d.Button.Request
		if d.Name != s.Devices[i].Name || r == nil || *r != (Request{Do: DoRevoke, Arg: s.Devices[i].ID}) || !d.Button.Confirm {
			t.Errorf("device %d: %+v", i, d)
		}
	}
}

func TestHelperNeedsAttention(t *testing.T) {
	s := helperSnap(LangEn)
	s.Autostart = true
	s.Tailnet = Tailnet{SignedIn: true, KeyExpiry: s.Now.Add(48 * time.Hour)}
	s.AIs = []AI{{ID: "claude", Name: "Claude Code", State: AIExpiring}}
	s.Devices = []Device{{ID: "a1", Name: "Galaxy"}}
	s.PairAsks = true
	v := Helper(s)
	if ts := step(v, StepTailscale); ts.Mark != MarkTodo || ts.Button != nil || !strings.Contains(ts.Note, "ends on") {
		t.Errorf("tailscale %+v", ts)
	}
	if ai := step(v, StepAI); ai.Mark != MarkTodo || !strings.Contains(ai.Note, "1 ready") {
		t.Errorf("ai %+v", ai)
	}
	if c := v.AIs[0]; c.ID != "claude" || c.Mark != MarkTodo || !strings.Contains(c.Note, "ends soon") || len(c.Buttons) != 1 {
		t.Errorf("claude %+v", c)
	}
	if p := step(v, StepPhone); p.Mark != MarkTodo || !strings.Contains(p.Note, "waits to pair") {
		t.Errorf("phone %+v", p)
	}
}

// The setup window has no way to pair (decision I): its buttons ask only
// for Start at sign-in, the Tailscale sign-in and Disconnect, and each is a
// request the agent takes. The phone step's button only opens Google Play.
func TestHelperNeverPairs(t *testing.T) {
	var snaps []Snapshot
	for _, lang := range []string{LangKo, LangEn} {
		for _, signed := range []bool{false, true} {
			for _, devs := range [][]Device{nil, {{ID: "ab12", Name: "P"}}} {
				for _, asks := range []bool{false, true} {
					s := helperSnap(lang)
					s.Tailnet.SignedIn, s.Devices, s.PairAsks = signed, devs, asks
					for _, st := range []string{AIMissing, AISignedOut, AIExpiring, AIReady} {
						for _, id := range AIIDs {
							s.AIs = append(s.AIs[:0:0], AI{ID: id, State: st})
							snaps = append(snaps, s)
						}
					}
				}
			}
		}
	}
	allowed := map[string]bool{DoAutostart: true, DoTailscaleLogin: true, DoRevoke: true, DoAILogin: true}
	for _, s := range snaps {
		v := Helper(s)
		var items []Item
		for _, st := range v.Steps {
			if st.Button != nil && st.ID != StepPhone {
				items = append(items, *st.Button)
			}
		}
		for _, d := range v.Devices {
			items = append(items, d.Button)
		}
		for _, a := range v.AIs {
			for _, b := range a.Buttons {
				if b.Local != "" {
					// The AI step's own: an official page or command, by the AI's id.
					if b.Request != nil || (b.Local != LocalInstallPage && b.Local != LocalCopyInstall) || b.Arg != a.ID {
						t.Fatalf("button %+v", b)
					}
					continue
				}
				items = append(items, b)
			}
		}
		for _, it := range items {
			if it.Request == nil || !allowed[it.Request.Do] || it.Local != "" {
				t.Fatalf("button %+v", it)
			}
			b, err := EncodeRequest(*it.Request)
			if err != nil {
				t.Fatalf("%+v: %v", it.Request, err)
			}
			if _, err := DecodeRequest(b); err != nil {
				t.Fatalf("%+v: %v", it.Request, err)
			}
		}
		if b := step(v, StepPhone).Button; b == nil || b.Local != LocalPlayStore || b.Request != nil {
			t.Fatalf("the phone button: %+v", b)
		}
	}
}

// The phone step has the app's Google Play link in every state and both
// languages, and the window draws it as that step's button (R-263: the
// design had the link, the window did not).
func TestR263PhoneStepOpensGooglePlay(t *testing.T) {
	if PlayStorePage != "https://play.google.com/store/apps/details?id=app.askorus" {
		t.Errorf("page %q", PlayStorePage)
	}
	for lang, label := range map[string]string{LangKo: "Google Play 열기", LangEn: "Open Google Play"} {
		none, paired, asks := helperSnap(lang), helperSnap(lang), helperSnap(lang)
		paired.Devices = []Device{{ID: "a1", Name: "Galaxy"}}
		asks.PairAsks = true
		for name, s := range map[string]Snapshot{"none": none, "paired": paired, "asks": asks} {
			v := Helper(s)
			b := step(v, StepPhone).Button
			if b == nil || !b.Enabled || b.Label != label || b.Local != LocalPlayStore || b.Request != nil || b.Confirm {
				t.Errorf("%s %s: button %+v", lang, name, b)
				continue
			}
			l := LayoutHelper(v, fakeMeasure(7, 17), 96, 0)
			i := l.FocusIndex("step:phone:button")
			if i < 0 || l.Controls[i].Name != "step:phone:button" {
				t.Errorf("%s %s: no button in the window", lang, name)
				continue
			}
			if got := l.Actions[l.Controls[i].Action]; got.Local != LocalPlayStore {
				t.Errorf("%s %s: the button does %+v", lang, name, got)
			}
		}
	}
}

func TestHelperTextsComplete(t *testing.T) {
	ko, en := reflect.ValueOf(helperTexts[LangKo]), reflect.ValueOf(helperTexts[LangEn])
	for i := range ko.NumField() {
		name := ko.Type().Field(i).Name
		k, e := ko.Field(i).String(), en.Field(i).String()
		if k == "" || e == "" {
			t.Errorf("%s: ko %q, en %q", name, k, e)
		}
		if strings.Count(k, "%") != strings.Count(e, "%") {
			t.Errorf("%s: placeholders differ", name)
		}
		for _, s := range []string{k, e} {
			if strings.Contains(s, "—") {
				t.Errorf("%s: long dash in %q", name, s)
			}
		}
		for _, w := range []string{"판", "올리기", "갈리"} {
			if strings.Contains(k, w) {
				t.Errorf("%s: %q in %q", name, w, k)
			}
		}
	}
}

// fakeMeasure is text at a given size: Latin letters charW wide, Korean
// and other wide letters twice that, lines lineH high, broken at spaces
// (or anywhere in a word longer than the line).
func fakeMeasure(charW, lineH int) Measure {
	return func(text string, f Font, width int) (int, int) {
		cw := charW
		if f == FontBold {
			cw = charW + charW/7
		}
		wide := func(r rune) int {
			if r > 0x1100 {
				return 2 * cw
			}
			return cw
		}
		size := func(s string) int {
			n := 0
			for _, r := range s {
				n += wide(r)
			}
			return n
		}
		if width <= 0 {
			return size(text), lineH
		}
		lines, cur, most := 1, 0, 0
		for _, word := range strings.Fields(text) {
			w := size(word)
			sp := 0
			if cur > 0 {
				sp = cw
			}
			if cur+sp+w <= width {
				cur += sp + w
			} else if cur == 0 || w > width {
				// A word longer than a line breaks inside itself.
				for _, r := range word {
					if cur+wide(r) > width && cur > 0 {
						lines++
						most = max(most, cur)
						cur = 0
					}
					cur += wide(r)
				}
			} else {
				lines++
				most = max(most, cur)
				cur = w
			}
		}
		return max(most, cur), lines * lineH
	}
}

func overlap(a, b Control) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func checkLayout(t *testing.T, name string, l Layout, m Measure) {
	t.Helper()
	for i, c := range l.Controls {
		if c.X < 0 || c.Y < 0 || c.W <= 0 || c.H <= 0 || c.X+c.W > l.W || c.Y+c.H > l.H {
			t.Errorf("%s: %s %+v outside %dx%d", name, c.Name, c, l.W, l.H)
		}
		switch c.Kind {
		case KindCheck:
			// The box takes 20 px at 96 DPI left of the label.
			if w, h := m(c.Text, c.Font, c.W-20*l.W/max(l.W, 1)); w > c.W || h > c.H {
				t.Errorf("%s: %s %q (%dx%d) does not fit %dx%d", name, c.Name, c.Text, w, h, c.W, c.H)
			}
		case KindButton, KindMark:
			if w, h := m(c.Text, c.Font, 0); w > c.W || h > c.H {
				t.Errorf("%s: %s %q (%dx%d) does not fit %dx%d", name, c.Name, c.Text, w, h, c.W, c.H)
			}
		default:
			if w, h := m(c.Text, c.Font, c.W); w > c.W || h > c.H {
				t.Errorf("%s: %s %q (%dx%d) does not fit %dx%d", name, c.Name, c.Text, w, h, c.W, c.H)
			}
		}
		for _, d := range l.Controls[i+1:] {
			if overlap(c, d) {
				t.Errorf("%s: %s and %s overlap", name, c.Name, d.Name)
			}
		}
		if c.Kind == KindButton && c.Action != ActionClose && c.Action != ActionOK && (c.Action < 0 || c.Action >= len(l.Actions)) {
			t.Errorf("%s: %s has action %d of %d", name, c.Name, c.Action, len(l.Actions))
		}
	}
}

// At every display scale and text size, in both languages, with no phone
// and with many phones of long names, nothing overlaps, leaves the window
// or is cut.
func TestLayoutHelper(t *testing.T) {
	long := strings.Repeat("Galaxy S23 Ultra of a person with a long name ", 2)
	for _, lang := range []string{LangKo, LangEn} {
		for _, dpi := range []int{96, 120, 144, 192} {
			for _, text := range []int{100, 150, 225} {
				for _, many := range []bool{false, true} {
					s := helperSnap(lang)
					if many {
						s.Autostart, s.Tailnet = true, Tailnet{SignedIn: true, Account: "a-very-long-account-name@example.com"}
						for i := range 6 {
							s.Devices = append(s.Devices, Device{ID: fmt.Sprintf("%x", i+10), Name: long[:20+i*12]})
						}
						s.Devices = append(s.Devices, Device{ID: "ff", Name: strings.Repeat("이름이아주긴폰", 8)})
					}
					v := Helper(s)
					sc := dpi * text / 100
					m := fakeMeasure(7*sc/96, 17*sc/96)
					l := LayoutHelper(v, m, dpi, 0)
					name := fmt.Sprintf("%s %d dpi %d%% many=%v", lang, dpi, text, many)
					checkLayout(t, name, l, m)
					if l.W < HelperWidth*dpi/96 {
						t.Errorf("%s: width %d", name, l.W)
					}
					// Every button of the view is there, in order.
					buttons := 0
					for _, c := range l.Controls {
						if c.Kind == KindButton && c.Action != ActionClose {
							buttons++
						}
					}
					if buttons != len(l.Actions) {
						t.Errorf("%s: %d buttons, %d actions", name, buttons, len(l.Actions))
					}
				}
			}
		}
	}
}

// Larger text makes a wider and taller window, never smaller text.
func TestLayoutGrowsWithText(t *testing.T) {
	s := helperSnap(LangKo)
	v := Helper(s)
	small := LayoutHelper(v, fakeMeasure(7, 17), 96, 0)
	big := LayoutHelper(v, fakeMeasure(16, 38), 96, 0)
	if big.H <= small.H || big.W < small.W {
		t.Fatalf("small %dx%d, big %dx%d", small.W, small.H, big.W, big.H)
	}
	for _, c := range big.Controls {
		if c.Kind == KindText && utf8.RuneCountInString(c.Text) > 0 && c.H < 38 {
			t.Fatalf("%s is %d high", c.Name, c.H)
		}
	}
}

// The window lists at most HelperMaxDevices phones and says how many more
// there are; on a short screen it lists fewer so that it fits (#86 review).
func TestLayoutManyDevicesFitsTheScreen(t *testing.T) {
	for _, lang := range []string{LangKo, LangEn} {
		s := helperSnap(lang)
		for i := range 12 {
			s.Devices = append(s.Devices, Device{ID: fmt.Sprintf("%x", i+10), Name: fmt.Sprintf("Phone %d", i)})
		}
		v := Helper(s)
		if len(v.Devices) != HelperMaxDevices || v.More != 12-HelperMaxDevices {
			t.Fatalf("%s: %d listed, %d more", lang, len(v.Devices), v.More)
		}
		// The listed buttons disconnect the listed phones, in order.
		for i, d := range v.Devices {
			if d.Button.Request.Arg != s.Devices[i].ID {
				t.Fatalf("%s: device %d disconnects %q", lang, i, d.Button.Request.Arg)
			}
		}
		m := fakeMeasure(7, 17)
		full := LayoutHelper(v, m, 96, 0)
		checkLayout(t, lang+" full", full, m)
		more := func(l Layout) string {
			for _, c := range l.Controls {
				if c.Name == "devices:more" {
					return c.Text
				}
			}
			return ""
		}
		if got := more(full); got != v.MoreText(4) || !strings.Contains(got, "4") || !strings.Contains(got, "askorus-agent devices") {
			t.Fatalf("%s: more line %q", lang, got)
		}
		// A screen too short for eight: fewer phones, the window fits, the
		// line counts the rest, and Close is still there.
		short := full.H - 60
		l := LayoutHelper(v, m, 96, short)
		checkLayout(t, lang+" short", l, m)
		if l.H > short {
			t.Fatalf("%s: %d high on a screen of %d", lang, l.H, short)
		}
		listed := 0
		for _, c := range l.Controls {
			if strings.HasPrefix(c.Name, "device:") && strings.HasSuffix(c.Name, ":button") {
				listed++
			}
		}
		if listed >= HelperMaxDevices || !strings.Contains(more(l), strconv.Itoa(12-listed)) {
			t.Fatalf("%s: %d listed, more line %q", lang, listed, more(l))
		}
		if l.FocusIndex("close") < 0 || l.Controls[l.FocusIndex("close")].Name != "close" {
			t.Fatalf("%s: no Close", lang)
		}
		// No limit is reached with a few phones: no more line.
		few := helperSnap(lang)
		few.Devices = s.Devices[:2]
		if got := more(LayoutHelper(Helper(few), m, 96, 0)); got != "" {
			t.Fatalf("%s: more line with two phones: %q", lang, got)
		}
	}
}

// The focus goes back to the button of the same name after a new state,
// else to the first button (#86 review).
func TestLayoutFocusIndex(t *testing.T) {
	s := helperSnap(LangEn)
	s.Devices = []Device{{ID: "a1", Name: "One"}, {ID: "b2", Name: "Two"}}
	l := LayoutHelper(Helper(s), fakeMeasure(7, 17), 96, 0)
	name := func(i int) string {
		if i < 0 {
			return ""
		}
		return l.Controls[i].Name
	}
	first := name(l.FocusIndex(""))
	if first != "step:agent:button" {
		t.Fatalf("first focus %q", first)
	}
	for _, n := range []string{"device:1:button", "close", "step:tailscale:button"} {
		if got := name(l.FocusIndex(n)); got != n {
			t.Fatalf("focus %q went to %q", n, got)
		}
	}
	// A button that is gone, or a control that is not a button.
	for _, n := range []string{"device:5:button", "step:phone:note"} {
		if got := name(l.FocusIndex(n)); got != first {
			t.Fatalf("focus %q went to %q", n, got)
		}
	}
	if (Layout{}).FocusIndex("close") != -1 {
		t.Fatal("focus in a layout with no button")
	}
}
