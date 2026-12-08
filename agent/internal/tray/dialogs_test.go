package tray

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

// Every confirm the menu asks has words, in both languages, that name what
// it changes.
func TestConfirmWords(t *testing.T) {
	for _, lang := range []string{LangKo, LangEn} {
		s := ready(lang)
		s.Update.Latest, s.Update.Newer = "0.7.1", true
		walk(Menu(s), func(it Item) {
			if !it.Confirm {
				return
			}
			if c := Confirm(s, *it.Request); c == "" {
				t.Errorf("%s: %q asks with no words", lang, it.Label)
			}
		})
		if c := Confirm(s, Request{Do: DoRevoke, Arg: "a1b2c3d4e5f6"}); !strings.Contains(c, "Galaxy S23") {
			t.Errorf("%s: revoke names %q", lang, c)
		}
		if c := Confirm(s, Request{Do: DoUpdateStart, Arg: "0.7.1"}); !strings.Contains(c, "0.7.1") || strings.Contains(c, "%") {
			t.Errorf("%s: update %q", lang, c)
		}
		s.Update.BusyAsks, s.Update.BusyFolders = 2, 1
		if c := Confirm(s, Request{Do: DoUpdateStart, Arg: "0.7.1"}); !strings.Contains(c, "2") || !strings.Contains(c, "1") {
			t.Errorf("%s: update while busy %q", lang, c)
		}
		if a := About(s); !strings.Contains(a, "0.7.0") || !strings.Contains(a, "Apache-2.0") || !strings.Contains(a, "github.com/heeo-dev/askorus") {
			t.Errorf("%s: about %q", lang, a)
		}
	}
	if strings.Contains(Confirm(ready(LangKo), Request{Do: DoQuit}), "Quit") {
		t.Error("the Korean quit question is in English")
	}
}

// Both languages have every word, with the same placeholders, and none of
// the words the copy rules keep out.
func TestWordsComplete(t *testing.T) {
	ko, en := reflect.ValueOf(wordsBy[LangKo]), reflect.ValueOf(wordsBy[LangEn])
	for i := range ko.NumField() {
		name := ko.Type().Field(i).Name
		k, e := ko.Field(i).String(), en.Field(i).String()
		if k == "" || e == "" {
			t.Errorf("%s is missing in a language", name)
		}
		if strings.Count(k, "%") != strings.Count(e, "%") {
			t.Errorf("%s: %q and %q differ in placeholders", name, k, e)
		}
		for _, bad := range []string{"—", "판", "올리기", "갈리"} {
			if strings.Contains(k, bad) || strings.Contains(e, bad) {
				t.Errorf("%s has %q", name, bad)
			}
		}
	}
}

// A balloon fits what Windows shows, and an unknown kind still says
// something.
func TestNote(t *testing.T) {
	for _, lang := range []string{LangKo, LangEn} {
		for _, kind := range []string{NoteNewer, NoteUpToDate, NoteCheckFailed, NoteUpdateRefused, NoteUpdateChanged,
			NoteUpdateFailedRecently, NoteUpdateOff, NoteNoLoginLink, NoteAutostartFailed, NoteFailed, NoteStarted, "nope"} {
			n := Note(lang, kind, "0.7.1")
			if n.Title == "" || n.Text == "" || len(utf16.Encode([]rune(n.Text))) > NoticeTextMax {
				t.Errorf("%s %s: %+v", lang, kind, n)
			}
			if strings.Contains(n.Text, "%") {
				t.Errorf("%s %s: unfilled %q", lang, kind, n.Text)
			}
		}
	}
	if n := Note(LangKo, NoteNewer, "0.7.1"); !strings.Contains(n.Text, "0.7.1") {
		t.Errorf("newer: %q", n.Text)
	}
}

// The icon opens Tailscale's sign-in page and nothing else.
func TestLoginURLOK(t *testing.T) {
	for _, u := range []string{"https://login.tailscale.com/a/1a2b3c4d5e6f"} {
		if !LoginURLOK(u) {
			t.Errorf("refused %q", u)
		}
	}
	for _, u := range []string{
		"", "http://login.tailscale.com/a/1", "https://login.tailscale.com.example.com/a/1",
		"https://evil.example/a/1", "file:///C:/Windows/System32/calc.exe", "https://user@login.tailscale.com/a/1",
		"https://login.tailscale.com/a/1 --flag", "https://login.tailscale.com/a/\"x", "javascript:alert(1)",
		"https://login.tailscale.com/" + strings.Repeat("a", 2100),
	} {
		if LoginURLOK(u) {
			t.Errorf("took %q", u)
		}
	}
	if _, err := EncodeToIcon(ToIcon{Type: TypeOpenURL, URL: "https://login.tailscale.com/a/1"}); err != nil {
		t.Error(err)
	}
	for _, m := range []ToIcon{
		{Type: TypeOpenURL},
		{Type: TypeOpenURL, URL: "https://evil.example/"},
		{Type: TypeShowSetup, URL: "https://login.tailscale.com/a/1"},
		{Type: TypeNotify, Notice: &Notice{Title: "a", Text: "b"}, URL: "https://login.tailscale.com/a/1"},
	} {
		if _, err := EncodeToIcon(m); err == nil {
			t.Errorf("encoded %+v", m)
		}
	}
	if _, err := DecodeToIcon([]byte(`{"type":"open-url","url":"https://evil.example/x"}`)); err == nil {
		t.Error("decoded a link to another site")
	}
}
