package tray

import (
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestRequestCheck(t *testing.T) {
	good := []Request{
		{Do: DoRevoke, Arg: "a1b2c3d4e5f6"},
		{Do: DoTailscaleLogin},
		{Do: DoTailscaleLogout},
		{Do: DoAutostart, Arg: "on"},
		{Do: DoAutostart, Arg: "off"},
		{Do: DoUpdateCheck},
		{Do: DoUpdateStart, Arg: "0.7.1"},
		{Do: DoAILogin, Arg: "claude"},
		{Do: DoAILogin, Arg: "agy"},
		{Do: DoQuit},
	}
	for _, r := range good {
		b, err := EncodeRequest(r)
		if err != nil {
			t.Errorf("%+v: %v", r, err)
			continue
		}
		back, err := DecodeRequest(b)
		if err != nil || back != r {
			t.Errorf("%+v came back as %+v, %v", r, back, err)
		}
	}
	bad := []Request{
		{Do: "pair-open"}, {Do: "pair-alive"}, {Do: "pair-close"}, // decision I: no pairing from the icon
		{Do: ""}, {Do: "QUIT"}, {Do: "exec", Arg: "cmd.exe"},
		{Do: DoQuit, Arg: "now"},
		{Do: DoRevoke}, {Do: DoRevoke, Arg: "Galaxy S23"}, {Do: DoRevoke, Arg: "../devices.json"}, {Do: DoRevoke, Arg: strings.Repeat("a", 65)},
		{Do: DoAutostart, Arg: "yes"},
		{Do: DoUpdateStart}, {Do: DoUpdateStart, Arg: "0.7.1-dev+abc"}, {Do: DoUpdateStart, Arg: "v0.7.1"}, {Do: DoUpdateStart, Arg: "0.7"},
		{Do: DoAILogin, Arg: "gemini"}, {Do: DoAILogin, Arg: "claude --dangerously-skip-permissions"}, {Do: DoAILogin},
	}
	for _, r := range bad {
		if _, err := EncodeRequest(r); !errors.Is(err, ErrBadRequest) {
			t.Errorf("encoded %+v: %v", r, err)
		}
		line := `{"do":` + quote(r.Do) + `,"arg":` + quote(r.Arg) + "}\n"
		if _, err := DecodeRequest([]byte(line)); !errors.Is(err, ErrBadRequest) {
			t.Errorf("decoded %+v: %v", r, err)
		}
	}
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

func TestDecodeRequestStrict(t *testing.T) {
	for _, line := range []string{
		``, `{}`, `[]`, `null`, `"quit"`,
		`{"do":"quit","extra":1}`,
		`{"do":"quit"}{"do":"quit"}`,
		`{"do":"quit"`,
		`{"do":"revoke","arg":"a1b2"} {"do":"quit"}`,
		// R-202: a stray end of an array or object after the object.
		`{"do":"quit"}]`, `{"do":"quit"}}`, `{"do":"quit"} ]`, `{"do":"quit"}x`, `{"do":"quit"}1`,
	} {
		if _, err := DecodeRequest([]byte(line)); err == nil {
			t.Errorf("took %q", line)
		}
	}
	if _, err := DecodeRequest([]byte(`{"do":"quit"}` + strings.Repeat(" ", MaxRequestLine))); !errors.Is(err, ErrLineTooLong) {
		t.Errorf("a long line: %v", err)
	}
	if r, err := DecodeRequest([]byte("{\"do\":\"quit\"}\r\n")); err != nil || r.Do != DoQuit {
		t.Errorf("a line ending in CRLF: %+v %v", r, err)
	}
	if r, err := DecodeRequest([]byte("{\"do\":\"quit\"} \t")); err != nil || r.Do != DoQuit {
		t.Errorf("spaces after the object: %+v %v", r, err)
	}
}

func TestToIconRoundTrip(t *testing.T) {
	s := ready(LangKo)
	msgs := []ToIcon{
		{Type: TypeState, State: &s},
		{Type: TypeNotify, Notice: &Notice{Title: "Askorus", Text: "새 버전 0.7.1"}},
		{Type: TypeShowSetup},
	}
	for _, m := range msgs {
		b, err := EncodeToIcon(m)
		if err != nil {
			t.Fatalf("%s: %v", m.Type, err)
		}
		back, err := DecodeToIcon(b)
		if err != nil {
			t.Fatalf("%s: %v", m.Type, err)
		}
		if m.Type == TypeState && (back.State == nil || StatusLine(*back.State) != StatusLine(s) || !back.State.Now.Equal(s.Now) || back.State.Tailnet.KeyExpiry.IsZero()) {
			t.Errorf("state came back as %+v", back.State)
		}
		if m.Type == TypeNotify && *back.Notice != *m.Notice {
			t.Errorf("notice came back as %+v", back.Notice)
		}
	}
	for _, m := range []ToIcon{
		{Type: TypeState},
		{Type: TypeState, State: &s, Notice: &Notice{}},
		{Type: TypeNotify},
		{Type: TypeShowSetup, State: &s},
		{Type: "pair-window"},
	} {
		if _, err := EncodeToIcon(m); err == nil {
			t.Errorf("encoded %+v", m)
		}
	}
	if _, err := DecodeToIcon([]byte(`{"type":"state","state":{"lang":"ko","tailnet":{},"update":{"current":"0.7.0"},"now":"2026-12-07T12:00:00Z","nope":1}}`)); err == nil {
		t.Error("took an unknown field in a snapshot")
	}
	// R-202: a stray end of an array or object after the object.
	for _, tail := range []string{`]`, `}`, ` ]`, `{"type":"show-setup"}`, `x`} {
		if _, err := DecodeToIcon([]byte(`{"type":"show-setup"}` + tail)); err == nil {
			t.Errorf("took a message followed by %q", tail)
		}
	}
	if m, err := DecodeToIcon([]byte("{\"type\":\"show-setup\"} \r\n")); err != nil || m.Type != TypeShowSetup {
		t.Errorf("a space and CRLF after the object: %+v %v", m, err)
	}
}

func TestNoticeFit(t *testing.T) {
	n := Notice{Title: strings.Repeat("가", 100), Text: strings.Repeat("😀", 200)}.Fit()
	if u := len(utf16.Encode([]rune(n.Title))); u > NoticeTitleMax {
		t.Errorf("title %d units", u)
	}
	if u := len(utf16.Encode([]rune(n.Text))); u > NoticeTextMax {
		t.Errorf("text %d units", u)
	}
	if short := (Notice{Title: "a", Text: "b"}); short.Fit() != short {
		t.Error("a short notice was changed")
	}
}

func TestLineReader(t *testing.T) {
	long := strings.Repeat("x", 5000) // past bufio's 4 KiB buffer, still under the limit
	r := NewLineReader(strings.NewReader("one\r\n"+long+"\nthree\n"), 6000)
	for _, want := range []string{"one", long, "three"} {
		got, err := r.Next()
		if err != nil || string(got) != want {
			t.Fatalf("got %d bytes, %v; want %d", len(got), err, len(want))
		}
	}
	if _, err := r.Next(); err != io.EOF {
		t.Fatalf("at the end: %v", err)
	}
	if _, err := NewLineReader(strings.NewReader(strings.Repeat("y", 7000)+"\n"), 6000).Next(); !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("a line past the limit: %v", err)
	}
	if _, err := NewLineReader(strings.NewReader("cut off"), 6000).Next(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("a line cut off: %v", err)
	}
}
