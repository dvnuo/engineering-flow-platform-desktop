package apps

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"engineering-flow-platform-spark/docs"
	exampleapps "engineering-flow-platform-spark/examples/apps"
)

var (
	classRule = regexp.MustCompile(`\.([a-z][a-z0-9-]*)`)
	classAttr = regexp.MustCompile(`class="([^"]*)"`)
	styleTag  = regexp.MustCompile(`(?s)<style>(.*?)</style>`)
)

func classesOf(css string) map[string]bool {
	found := map[string]bool{}
	for _, m := range classRule.FindAllStringSubmatch(css, -1) {
		found[m[1]] = true
	}
	return found
}

// An assistant lays a page out with what the guide shows it and what the
// example does. A part named there and missing from the kit is a page that
// falls apart with nothing to say why.
func TestThePartsTheGuideAndTheExampleUseAreInTheKit(t *testing.T) {
	css, err := sdkFiles.ReadFile("sdk/spark-app.css")
	if err != nil {
		t.Fatal(err)
	}
	kit := classesOf(string(css))
	for _, part := range []string{"page", "app", "stack", "row", "card", "field", "form", "fields", "check", "fit", "notice", "pill", "empty", "dialog", "tabs", "seg", "scroll"} {
		if !kit[part] {
			t.Errorf("the kit has no .%s", part)
		}
	}

	guide := string(docs.AppsGuide)
	start, end := strings.Index(guide, "## Laying out a page"), strings.Index(guide, "## Making and publishing it in Spark")
	if start < 0 || end < start {
		t.Fatal("the guide has no part on laying out a page")
	}
	used := 0
	for _, m := range classAttr.FindAllStringSubmatch(guide[start:end], -1) {
		for _, class := range strings.Fields(m[1]) {
			used++
			if !kit[class] {
				t.Errorf("the guide lays a page out with class %q, which the kit does not have", class)
			}
		}
	}
	if used < 40 {
		t.Fatalf("the guide's part on laying out a page shows %d classes in use: its examples are gone", used)
	}

	// The example is what an assistant copies: what it uses is the kit's, or its own and written down in its page.
	page, err := fs.ReadFile(exampleapps.Hello(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]bool{}
	if m := styleTag.FindSubmatch(page); m != nil {
		own = classesOf(string(m[1]))
	}
	for _, m := range classAttr.FindAllStringSubmatch(string(page), -1) {
		for _, class := range strings.Fields(m[1]) {
			if !kit[class] && !own[class] {
				t.Errorf("the example uses class %q, which neither the kit nor its own page has", class)
			}
		}
	}
	for _, part := range []string{`class="form"`, `class="field"`, `class="check"`, `class="row"`, "<table>", "<thead>"} {
		if !strings.Contains(string(page), part) {
			t.Errorf("the example no longer shows %s", part)
		}
	}
	// It sets no size on a control: the kit's are one height.
	if m := styleTag.FindSubmatch(page); m != nil && regexp.MustCompile(`(?m)^\s*(input|select|button|textarea)[^{]*\{`).Match(m[1]) {
		t.Error("the example styles a control itself; the kit's controls are used as they come")
	}
}

// The controls are one height wherever they stand: what the layout check
// calls out of line first is a field a few pixels taller than its button.
func TestTheKitsControlsAreOneHeight(t *testing.T) {
	css, err := sdkFiles.ReadFile("sdk/spark-app.css")
	if err != nil {
		t.Fatal(err)
	}
	text := string(css)
	if !strings.Contains(text, "--control-height: 32px") {
		t.Fatal("the kit does not say how high a control is")
	}
	for _, rule := range []string{"button, .button {", ":where(input:not([type=checkbox], [type=radio]"} {
		at := strings.Index(text, rule)
		if at < 0 {
			t.Fatalf("the kit has no rule %q", rule)
		}
		body := text[at:]
		body = body[:strings.Index(body, "}")]
		if !strings.Contains(body, "height: var(--control-height)") || strings.Contains(body, "min-height") {
			t.Errorf("the rule %q does not give its controls the one height: %s", rule, body)
		}
	}
	// A tick box is not a field: the rule for fields must leave it alone.
	if regexp.MustCompile(`(?m)^input, select, textarea \{`).MatchString(text) {
		t.Error("a rule for every input reaches tick boxes too")
	}
}
