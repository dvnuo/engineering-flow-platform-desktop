package desktop

import (
	"strings"
	"testing"
)

// What an assistant is told of an action Spark's check stopped is in the
// language the member reads Spark in, with the check's reason.
func TestTheCheckRefusesInTheMembersLanguage(t *testing.T) {
	for lang, w := range wordsOf {
		if strings.Count(w.refusal, "%s") != 1 {
			t.Errorf("%s: the refusal has no single place for the reason: %q", lang, w.refusal)
		}
	}
	a := scheduleApp(t)
	h, err := a.hub("demo")
	if err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string][2]string{
		"en":         {"Spark's permission check stopped this action: It would remove the project.", "English"},
		"zh-Hans":    {"Spark 的权限检查拦下了这个操作：It would remove the project.", "Simplified Chinese"},
		"zh-Hant-HK": {"Spark 的權限檢查攔下了這個操作：It would remove the project.", "Traditional Chinese as written in Hong Kong"},
	} {
		a.UseLanguage(lang)
		if got := h.Refusal("It would remove the project."); !strings.HasPrefix(got, want[0]) {
			t.Errorf("%s: %q", lang, got)
		}
		// The check's reason, shown on the card, is asked for in it too.
		if got := h.Language(); got != want[1] {
			t.Errorf("%s: the check writes in %q", lang, got)
		}
	}
}
