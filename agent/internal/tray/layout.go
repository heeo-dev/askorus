package tray

import "strconv"

// The setup window's layout, apart from Win32 so it can be tried at any
// text size on every OS: the window measures its text with the fonts it
// really uses (the system's message font at the window's DPI, so Windows'
// text size and display scale both count), and every place comes from
// those measures. Text is never cut: a note that does not fit wraps and its
// line grows.

// Font is one of the setup window's fonts.
type Font int

const (
	FontBody Font = iota
	FontBold
)

// Measure gives the size of text in font f, broken into lines no wider
// than width (0: one line).
type Measure func(text string, f Font, width int) (w, h int)

// The kinds of control.
const (
	KindText   = "text"
	KindMark   = "mark"
	KindButton = "button"
	KindCheck  = "check" // a check box of a form
)

// ActionClose is the Close button's action, and a form's Cancel.
const ActionClose = -1

// ActionOK is a form's OK button.
const ActionOK = -2

// Control is one control of the setup window, in pixels.
type Control struct {
	Kind string `json:"kind"`
	// Name says what it is, such as "step:phone:note": for tests.
	Name       string `json:"name"`
	Text       string `json:"text"`
	Font       Font   `json:"font"`
	Mark       string `json:"mark,omitempty"`
	X, Y, W, H int
	// Action is what a button does: an index into Layout.Actions, or
	// ActionClose.
	Action int `json:"action"`
}

// Layout is the setup window's client area and controls.
type Layout struct {
	W, H     int
	Controls []Control
	Actions  []Item
}

// HelperWidth is the setup window's least client width, in pixels at 96
// DPI; larger text makes it wider.
const HelperWidth = 560

// LayoutHelper places v at dpi, measuring with m. When the window would be
// taller than maxH (the screen's work area less the frame; 0: no limit),
// it lists fewer devices and says how many more there are; it does not
// scroll.
func LayoutHelper(v HelperView, m Measure, dpi, maxH int) Layout {
	l := layoutHelper(v, m, dpi, len(v.Devices))
	for n := len(v.Devices) - 1; maxH > 0 && l.H > maxH && n >= 0; n-- {
		l = layoutHelper(v, m, dpi, n)
	}
	return l
}

// FocusIndex is the control to give the focus to: the button named name,
// else the first button; -1 when there is no button.
func (l Layout) FocusIndex(name string) int {
	first := -1
	for i, c := range l.Controls {
		if c.Kind != KindButton {
			continue
		}
		if c.Name == name && name != "" {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}

// layoutHelper places v with only its first n devices.
func layoutHelper(v HelperView, m Measure, dpi, n int) Layout {
	more := v.More + len(v.Devices) - n
	v.Devices = v.Devices[:n]
	if dpi <= 0 {
		dpi = 96
	}
	px := func(n int) int { return n * dpi / 96 }
	margin, gap, rowGap := px(16), px(8), px(14)
	padX, padY := px(16), px(6)

	button := func(label string) (int, int) {
		w, h := m(label, FontBody, 0)
		return w + 2*padX, h + 2*padY
	}
	// One width for the buttons on the right, so they make a column.
	colW, btnH := 0, 0
	labels := []string{v.Close}
	for _, s := range v.Steps {
		if s.Button != nil {
			labels = append(labels, s.Button.Label)
		}
	}
	for _, d := range v.Devices {
		labels = append(labels, d.Button.Label)
	}
	for _, a := range v.AIs {
		for _, b := range a.Buttons {
			labels = append(labels, b.Label)
		}
	}
	for _, l := range labels {
		w, h := button(l)
		colW, btnH = max(colW, w), max(btnH, h)
	}
	markW := 0
	for _, mk := range []string{MarkOK, MarkTodo, MarkWait} {
		w, _ := m(MarkText(mk), FontBold, 0)
		markW = max(markW, w)
	}
	markW += gap
	titleW := 0
	for _, s := range v.Steps {
		w, _ := m(s.Title, FontBold, 0)
		titleW = max(titleW, w)
	}
	for _, a := range v.AIs { // drawn one mark further in
		w, _ := m(a.Name, FontBold, 0)
		titleW = max(titleW, markW+w)
	}
	charW, _ := m("0", FontBody, 0)
	textMin := max(px(240), titleW, 24*charW)
	width := max(px(HelperWidth), 2*margin+markW+textMin+gap+colW)
	// An AI's line has its buttons side by side and its name and note
	// left of them, one mark in.
	for _, a := range v.AIs {
		if n := len(a.Buttons); n > 1 {
			nameW, _ := m(a.Name, FontBold, 0)
			noteW, _ := m(a.Note, FontBody, 0)
			width = max(width, 2*margin+2*markW+max(nameW, min(noteW, textMin))+gap+n*colW+(n-1)*gap)
		}
	}

	l := Layout{W: width}
	add := func(c Control) { l.Controls = append(l.Controls, c) }
	action := func(it Item) int {
		l.Actions = append(l.Actions, it)
		return len(l.Actions) - 1
	}
	content := width - 2*margin
	textX := margin + markW
	right := width - margin - colW // the buttons' column
	textW := right - gap - textX

	y := margin
	_, h := m(v.Intro, FontBody, content)
	add(Control{Kind: KindText, Name: "intro", Text: v.Intro, Font: FontBody, X: margin, Y: y, W: content, H: h})
	y += h + rowGap

	for _, s := range v.Steps {
		_, th := m(s.Title, FontBold, textW)
		_, nh := m(s.Note, FontBody, textW)
		add(Control{Kind: KindMark, Name: "step:" + s.ID + ":mark", Text: MarkText(s.Mark), Font: FontBold, Mark: s.Mark, X: margin, Y: y, W: markW - gap, H: th})
		add(Control{Kind: KindText, Name: "step:" + s.ID + ":title", Text: s.Title, Font: FontBold, X: textX, Y: y, W: textW, H: th})
		add(Control{Kind: KindText, Name: "step:" + s.ID + ":note", Text: s.Note, Font: FontBody, X: textX, Y: y + th + px(2), W: textW, H: nh})
		row := th + px(2) + nh
		if s.Button != nil {
			add(Control{Kind: KindButton, Name: "step:" + s.ID + ":button", Text: s.Button.Label, Font: FontBody, X: right, Y: y, W: colW, H: btnH, Action: action(*s.Button)})
			row = max(row, btnH)
		}
		y += row + rowGap
		if s.ID == StepAI {
			y = layoutAIs(v.AIs, m, px, y, textX, markW, gap, right, colW, btnH, add, action)
		}
	}

	_, h = m(v.DevicesTitle, FontBold, content)
	add(Control{Kind: KindText, Name: "devices", Text: v.DevicesTitle, Font: FontBold, X: margin, Y: y, W: content, H: h})
	y += h + gap
	if len(v.Devices) == 0 && v.NoDevices != "" {
		_, h = m(v.NoDevices, FontBody, content)
		add(Control{Kind: KindText, Name: "devices:none", Text: v.NoDevices, Font: FontBody, X: margin, Y: y, W: content, H: h})
		y += h + gap
	}
	nameX := margin
	nameW := right - gap - nameX
	for i, d := range v.Devices {
		_, nh := m(d.Name, FontBody, nameW)
		row := max(nh, btnH)
		add(Control{Kind: KindText, Name: deviceName(i, "name"), Text: d.Name, Font: FontBody, X: nameX, Y: y + (row-nh)/2, W: nameW, H: nh})
		add(Control{Kind: KindButton, Name: deviceName(i, "button"), Text: d.Button.Label, Font: FontBody, X: right, Y: y + (row-btnH)/2, W: colW, H: btnH, Action: action(d.Button)})
		y += row + gap
	}
	if more > 0 {
		t := v.MoreText(more)
		_, h = m(t, FontBody, content)
		add(Control{Kind: KindText, Name: "devices:more", Text: t, Font: FontBody, X: margin, Y: y, W: content, H: h})
		y += h + gap
	}

	y += rowGap - gap
	closeW, _ := button(v.Close)
	closeW = max(closeW, px(88))
	add(Control{Kind: KindButton, Name: "close", Text: v.Close, Font: FontBody, X: width - margin - closeW, Y: y, W: closeW, H: btnH, Action: ActionClose})
	l.H = y + btnH + margin
	return l
}

// layoutAIs places the AI step's lines from y, one mark in from the
// steps: each AI's mark, its name and note, and its buttons side by side,
// the last in the buttons' column (the notes are short, so the window
// stays low with all four AIs to install). It returns where the next row
// starts.
func layoutAIs(ais []HelperAI, m Measure, px func(int) int, y, x, markW, gap, right, colW, btnH int,
	add func(Control), action func(Item) int) int {
	textX := x + markW
	for _, a := range ais {
		n := len(a.Buttons)
		left := right - (n-1)*(colW+gap) // the first button's place
		textW := right - gap - textX
		if n > 0 {
			textW = left - gap - textX
		}
		_, th := m(a.Name, FontBold, textW)
		_, nh := m(a.Note, FontBody, textW)
		add(Control{Kind: KindMark, Name: "ai:" + a.ID + ":mark", Text: MarkText(a.Mark), Font: FontBold, Mark: a.Mark, X: x, Y: y, W: markW - gap, H: th})
		add(Control{Kind: KindText, Name: "ai:" + a.ID + ":name", Text: a.Name, Font: FontBold, X: textX, Y: y, W: textW, H: th})
		add(Control{Kind: KindText, Name: "ai:" + a.ID + ":note", Text: a.Note, Font: FontBody, X: textX, Y: y + th + px(2), W: textW, H: nh})
		row := th + px(2) + nh
		for i, b := range a.Buttons {
			add(Control{Kind: KindButton, Name: "ai:" + a.ID + ":button:" + strconv.Itoa(i), Text: b.Label, Font: FontBody, X: left + i*(colW+gap), Y: y, W: colW, H: btnH, Action: action(b)})
		}
		if n > 0 {
			row = max(row, btnH)
		}
		y += row + gap
	}
	if len(ais) > 0 {
		y += px(14) - gap
	}
	return y
}

func deviceName(i int, part string) string {
	return "device:" + strconv.Itoa(i) + ":" + part
}

// FormWidth is a form's least client width, in pixels at 96 DPI.
const FormWidth = 480

// LayoutForm places the form v at dpi, measuring with m: its lines of
// text, then its check boxes (the box is drawn left of the label), then OK
// and Cancel at the bottom right. Check box i is the control named
// "check:<i>"; Action is its index.
func LayoutForm(v FormView, m Measure, dpi int) Layout {
	if dpi <= 0 {
		dpi = 96
	}
	px := func(n int) int { return n * dpi / 96 }
	margin, gap, rowGap := px(16), px(8), px(14)
	padX, padY := px(16), px(6)
	box := px(20) // the check box and its gap to the label

	btnW, btnH := 0, 0
	for _, l := range []string{v.OK, v.Cancel} {
		w, h := m(l, FontBody, 0)
		btnW, btnH = max(btnW, w+2*padX, px(88)), max(btnH, h+2*padY)
	}
	charW, _ := m("0", FontBody, 0)
	width := max(px(FormWidth), 2*margin+2*btnW+gap, 2*margin+40*charW)
	content := width - 2*margin
	l := Layout{W: width}
	add := func(c Control) { l.Controls = append(l.Controls, c) }

	y := margin
	for i, t := range v.Texts {
		f := FontBody
		if i == 0 {
			f = FontBold
		}
		_, h := m(t, f, content)
		add(Control{Kind: KindText, Name: "text:" + strconv.Itoa(i), Text: t, Font: f, X: margin, Y: y, W: content, H: h})
		y += h + gap
	}
	if len(v.Checks) > 0 {
		y += rowGap - gap
	}
	for i, c := range v.Checks {
		_, h := m(c.Label, FontBody, content-box)
		h = max(h, px(18))
		add(Control{Kind: KindCheck, Name: "check:" + strconv.Itoa(i), Text: c.Label, Font: FontBody, X: margin, Y: y, W: content, H: h, Action: i})
		y += h + gap
	}
	y += rowGap - gap
	add(Control{Kind: KindButton, Name: "ok", Text: v.OK, Font: FontBody, X: width - margin - 2*btnW - gap, Y: y, W: btnW, H: btnH, Action: ActionOK})
	add(Control{Kind: KindButton, Name: "cancel", Text: v.Cancel, Font: FontBody, X: width - margin - btnW, Y: y, W: btnW, H: btnH, Action: ActionClose})
	l.H = y + btnH + margin
	return l
}
