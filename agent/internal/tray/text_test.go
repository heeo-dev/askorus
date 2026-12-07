package tray

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/adapter/agy"
	"github.com/heeo-dev/askorus/agent/internal/adapter/claude"
	"github.com/heeo-dev/askorus/agent/internal/adapter/codex"
	"github.com/heeo-dev/askorus/agent/internal/adapter/opencode"
)

// Every string is there in both languages, with the same number of
// placeholders, and follows the wording rules (CLAUDE.md, docs/brand):
// no long dash, 버전 and 업데이트 rather than 판 and 올리기, 다르다
// rather than 갈리다.
func TestTextsComplete(t *testing.T) {
	ko, en := reflect.ValueOf(texts[LangKo]), reflect.ValueOf(texts[LangEn])
	if len(texts) != 2 {
		t.Fatalf("%d languages", len(texts))
	}
	for i := range ko.NumField() {
		name := ko.Type().Field(i).Name
		k, e := ko.Field(i).String(), en.Field(i).String()
		if k == "" || e == "" {
			t.Errorf("%s: ko %q, en %q", name, k, e)
		}
		if strings.Count(k, "%") != strings.Count(e, "%") {
			t.Errorf("%s: placeholders differ: %q, %q", name, k, e)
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

func TestPickLang(t *testing.T) {
	for tag, want := range map[string]string{"ko-KR": LangKo, "ko": LangKo, "KO_kr": LangKo, "en-US": LangEn, "ja-JP": LangEn, "": LangEn, "kok-IN": LangEn} {
		if got := PickLang(tag); got != want {
			t.Errorf("%q: %q", tag, got)
		}
	}
}

// The icon's AI ids are the names the adapters use.
func TestAIIDsAreTheAdapters(t *testing.T) {
	want := []string{claude.Name, codex.Name, opencode.Name, agy.Name}
	if !slices.Equal(AIIDs, want) {
		t.Fatalf("%q, adapters %q", AIIDs, want)
	}
}
