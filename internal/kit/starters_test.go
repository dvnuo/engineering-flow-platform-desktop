package kit

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The cases below follow the hosted runtime's tests of the same rules
// (tests/test_personalization.py), at the version of the cards with a form.

func cardsOf(t *testing.T, text string) []Card {
	t.Helper()
	cards, err := ParseCards([]byte(text))
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return cards
}

// cardsFrom writes the cards as JSON, which is YAML, so each case is the one key it is about.
func cardsFrom(t *testing.T, cards ...any) []Card {
	t.Helper()
	data, _ := json.Marshal(map[string]any{"cards": cards})
	return cardsOf(t, string(data))
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// same compares what the page is sent with what the runtime sends, written as JSON.
func same(t *testing.T, what string, got any, want string) {
	t.Helper()
	var a, b any
	_ = json.Unmarshal([]byte(jsonOf(t, got)), &a)
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("%s: the expected JSON: %v", what, err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%s:\n got %s\nwant %s", what, jsonOf(t, got), want)
	}
}

func titles(cards []Card) []string {
	out := []string{}
	for _, c := range cards {
		out = append(out, c.Title)
	}
	return out
}

func formCard(fields any, template any) map[string]any {
	return map[string]any{"title": "Form", "fields": fields, "template": template}
}

// field is the one field of a form card, or false when it cost the card its form.
func field(t *testing.T, raw map[string]any) (Field, bool) {
	t.Helper()
	cards := cardsFrom(t, formCard([]any{raw}, "Go."))
	if len(cards) == 0 {
		return Field{}, false
	}
	return cards[0].Fields[0], true
}

func input(t *testing.T, raw map[string]any) *Input {
	t.Helper()
	cards := cardsFrom(t, map[string]any{"title": "T", "prompt": "Do {{input}}.", "input": raw})
	return cards[0].Input
}

func TestCardsAndTheirDefaults(t *testing.T) {
	cards := cardsOf(t, `
cards:
  - title: Draft test cases   # a comment
    description: From a ticket.
    icon: clipboard-check
    input:
      label: Ticket
      placeholder: ABC-1
    prompt: |
      Design test cases for {{input}}.
  - description: no title here
    prompt: do something
  - title: no prompt here
  - title: Plain
    prompt: go
`)
	same(t, "cards", cards, `[
		{"title": "Draft test cases", "description": "From a ticket.", "icon": "clipboard-check",
		 "prompt": "Design test cases for {{input}}.", "input": {"label": "Ticket", "placeholder": "ABC-1"}},
		{"title": "Plain", "description": "", "icon": "sparkles", "prompt": "go"}]`)
	// A bare list is a list of cards too.
	if got := titles(cardsOf(t, "- title: T\n  prompt: P\n")); !reflect.DeepEqual(got, []string{"T"}) {
		t.Errorf("a bare list: %v", got)
	}
	for _, text := range []string{"", "   \n", "cards:\n", "cards: 5\n", "just words\n"} {
		if got := cardsOf(t, text); len(got) != 0 {
			t.Errorf("%q: %v", text, got)
		}
	}
	if _, err := ParseCards([]byte("cards: [ unclosed")); err == nil {
		t.Error("YAML that does not parse was taken")
	}
}

func TestTwelveEntriesAreReadAndTextIsCut(t *testing.T) {
	var b strings.Builder
	b.WriteString("cards:\n  - title: none\n")
	for i := 0; i < 15; i++ {
		b.WriteString("  - title: T\n    prompt: P\n")
	}
	// The limit counts the file's entries, the dropped one among them.
	if got := cardsOf(t, b.String()); len(got) != maxCards-1 {
		t.Errorf("%d cards", len(got))
	}
	long := strings.Repeat("长", 600)
	cards := cardsFrom(t, map[string]any{"title": "  " + long, "description": long, "icon": long, "prompt": strings.Repeat("p", 4500)})
	c := cards[0]
	if []rune(c.Title)[0] != '长' || len([]rune(c.Title)) != 500 || len([]rune(c.Description)) != 500 ||
		len([]rune(c.Icon)) != 64 || len(c.Prompt) != 4000 {
		t.Errorf("cut to %d, %d, %d, %d characters", len([]rune(c.Title)), len([]rune(c.Description)), len([]rune(c.Icon)), len(c.Prompt))
	}
}

func TestAnInputsSourceParamsAndMultiline(t *testing.T) {
	cards := cardsOf(t, `
cards:
  - title: Open a pull request
    prompt: Open a pull request for {{input}}.
    input:
      label: Branch
      placeholder: org/repo and branch
      source: github.branches
      params: { types: [Epic] }
      multiline: true
`)
	same(t, "input", cards[0].Input, `{"label": "Branch", "placeholder": "org/repo and branch", "source": "github.branches",
		"params": {"types": ["Epic"]}, "multiline": true}`)
	same(t, "an input with nothing", input(t, map[string]any{}), `{"label": "Details", "placeholder": ""}`)

	for _, ok := range []string{"jira", "jira.issues", "a_b.c_1.9d", strings.Repeat("a", 64)} {
		if got := input(t, map[string]any{"source": ok}).Source; got != ok {
			t.Errorf("source %q: %q", ok, got)
		}
	}
	for _, bad := range []any{"GitHub.Branches", "github..branches", "github.", ".branches", "9lives", "github branches",
		"github-branches", " github.branches", "github.branches\n", strings.Repeat("a", 65), "", 12, []string{"github.branches"}, nil} {
		same(t, "source "+jsonOf(t, bad), input(t, map[string]any{"label": "L", "placeholder": "P", "source": bad}),
			`{"label": "L", "placeholder": "P"}`)
	}
	for _, m := range []any{"true", "yes", 1, false, nil} {
		if input(t, map[string]any{"multiline": m}).Multiline {
			t.Errorf("multiline %v", m)
		}
	}
	// An input needs the prompt it fills.
	if c := cardsFrom(t, map[string]any{"title": "T", "fields": []any{map[string]any{"name": "a"}}, "template": "Do {{a}}.",
		"input": map[string]any{"label": "No prompt to fill"}}); c[0].Input != nil {
		t.Errorf("an input without a prompt: %+v", c[0].Input)
	}
}

func TestParamsKeepWellFormedEntries(t *testing.T) {
	got := input(t, map[string]any{"params": map[string]any{
		"project": "  FX  ", "long": strings.Repeat("x", 250), "open": true, "limit": 25,
		"types": []any{" Epic ", "", "   ", "Story"}, "Bad-Key": "x", "9key": "x", strings.Repeat("k", 33): "x",
		"ratio": 1.5, "nothing": nil, "nested": map[string]any{"a": 1}, "mixed": []any{"a", 1},
	}}).Params
	same(t, "params", got, `{"project": "FX", "long": "`+strings.Repeat("x", 200)+`", "open": true, "limit": 25, "types": ["Epic", "Story"]}`)

	// Only YAML can say this: a JSON key is always text.
	cards := cardsOf(t, "cards:\n  - title: T\n    prompt: P\n    input:\n      params: {7: x, false: y, ok: z}\n")
	same(t, "keys that are not text", cards[0].Input.Params, `{"ok": "z"}`)

	many := map[string]any{}
	for i := 0; i < 10; i++ {
		many["k"+string(rune('0'+i))] = "v"
	}
	list := []any{}
	for i := 0; i < 12; i++ {
		list = append(list, "item"+string(rune('a'+i)))
	}
	many["k0"], many["k1"] = list, []any{strings.Repeat("y", 150)}
	capped := input(t, map[string]any{"params": many}).Params
	if len(capped) != 8 || capped["k8"] != nil || len(capped["k0"].([]string)) != 10 || capped["k1"].([]string)[0] != strings.Repeat("y", 100) {
		t.Errorf("capped: %v", capped)
	}
	for _, p := range []any{map[string]any{}, map[string]any{"Bad": "x", "f": 1.5}, []any{"types"}, "types", 5, nil} {
		if got := input(t, map[string]any{"source": "jira.issues", "params": p}).Params; got != nil {
			t.Errorf("params %v: %v", p, got)
		}
	}
}

// Of more than eight params the first eight usable ones the file writes are
// kept, as the runtime keeps them (input_sources.clean_params), not the first
// eight by name; one that is not usable takes no place.
func TestParamsKeepTheFilesOrder(t *testing.T) {
	cards := cardsOf(t, `
cards:
  - title: T
    prompt: Do {{input}}.
    input:
      source: jira.issues
      params:
        zulu: 1
        yankee: 2
        Bad-Key: 3
        xray: 4
        whiskey: 5
        ratio: 1.5
        victor: 6
        uniform: 7
        tango: 8
        sierra: 9
        alpha: 10
        bravo: 11
`)
	got := cards[0].Input.Params
	same(t, "params", got, `{"zulu": 1, "yankee": 2, "xray": 4, "whiskey": 5, "victor": 6, "uniform": 7, "tango": 8, "sierra": 9}`)

	f, _ := field(t, map[string]any{"name": "a", "source": "github.branches", "params": map[string]any{"repo": "{{repo}}"}})
	same(t, "a field's params", f.Params, `{"repo": "{{repo}}"}`)
}

// The file is read as the runtime's YAML reader reads it: a key written twice
// in one mapping makes it no YAML to use, and "<<" merges a mapping in under
// the keys a card does not write itself.
func TestTheYAMLIsReadAsTheRuntimeReadsIt(t *testing.T) {
	if _, err := ParseCards([]byte("cards:\n  - title: A\n    title: B\n    prompt: P\n")); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a key written twice: %v", err)
	}
	cards := cardsOf(t, `
base: &base
  description: Shared words.
  prompt: Do it.
  icon: bug
picker: &picker
  source: jira.issues
  params: {types: [Epic]}
cards:
  - <<: *base
    title: Own title
    icon: rocket
  - <<: [*base]
    title: Second
    prompt: Do {{input}}.
    input:
      <<: *picker
      label: Issue
`)
	same(t, "merged", cards, `[
	  {"title": "Own title", "description": "Shared words.", "icon": "rocket", "prompt": "Do it."},
	  {"title": "Second", "description": "Shared words.", "icon": "bug", "prompt": "Do {{input}}.",
	   "input": {"label": "Issue", "placeholder": "", "source": "jira.issues", "params": {"types": ["Epic"]}}}]`)
	if _, err := ParseCards([]byte("cards:\n  - <<: 5\n    title: T\n")); err == nil {
		t.Error("a merge of what is not a mapping")
	}

	// Aliases of aliases stand for far more than the file holds.
	bomb := "a: &a [x, x, x, x, x, x, x, x, x, x]\n"
	for i, name := range []string{"b", "c", "d", "e", "f", "g"} {
		prev := "*" + string(rune('a'+i))
		bomb += name + ": &" + name + " [" + strings.Repeat(prev+", ", 9) + prev + "]\n"
	}
	if _, err := ParseCards([]byte(bomb + "cards: *g\n")); err == nil {
		t.Error("an alias bomb")
	}

	for _, text := range []string{"", "# only a comment\n", "---\n"} {
		if cards, err := ParseCards([]byte(text)); err != nil || len(cards) != 0 {
			t.Errorf("%q: %v %v", text, cards, err)
		}
	}
}

func TestTheContractsExampleForm(t *testing.T) {
	cards := cardsOf(t, `
cards:
  - title: Run mobile scenarios
    description: Pick the story and where to run it.
    icon: smartphone
    fields:
      - name: story
        label: Jira story
        type: text
        placeholder: FX-12
        required: true
        source: mobile.stories
        params: { types: [Story] }
      - name: platforms
        label: Platforms
        type: choice
        multiple: true
        options: [android, ios]
        default: [android, ios]
      - name: csv
        label: CSV file
        type: file
        accept: [".csv"]
        required: false
    template: |
      Run the mobile scenarios of {{story}} on {{platforms}}.
`)
	// As the runtime sends it, but for a choice's "multiple": false, which is left out.
	same(t, "the form", cards, `[{
		"title": "Run mobile scenarios", "description": "Pick the story and where to run it.", "icon": "smartphone", "prompt": "",
		"fields": [
			{"name": "story", "label": "Jira story", "type": "text", "placeholder": "FX-12", "required": true,
			 "source": "mobile.stories", "params": {"types": ["Story"]}},
			{"name": "platforms", "label": "Platforms", "type": "choice", "placeholder": "", "required": true,
			 "options": [{"value": "android", "label": "android"}, {"value": "ios", "label": "ios"}],
			 "multiple": true, "default": ["android", "ios"]},
			{"name": "csv", "label": "CSV file", "type": "file", "placeholder": "", "required": false, "accept": [".csv"]}],
		"template": "Run the mobile scenarios of {{story}} on {{platforms}}."}]`)

	both := cardsFrom(t, map[string]any{"title": "Both", "prompt": "Do {{input}}.", "input": map[string]any{"label": "L", "source": "jira.issues"},
		"fields": []any{map[string]any{"name": "story"}}, "template": "Do {{story}}."})
	same(t, "a card with both", both, `[{"title": "Both", "description": "", "icon": "sparkles", "prompt": "Do {{input}}.",
		"input": {"label": "L", "placeholder": "", "source": "jira.issues"},
		"fields": [{"name": "story", "label": "story", "type": "text", "placeholder": "", "required": true}],
		"template": "Do {{story}}."}]`)
}

func TestAnInvalidFormIsDroppedAsAPair(t *testing.T) {
	seven := []any{}
	for i := 0; i < 7; i++ {
		seven = append(seven, map[string]any{"name": "f" + string(rune('0'+i))})
	}
	one := func(f map[string]any) []any { return []any{f} }
	cases := map[string][2]any{
		"undeclared placeholder":       {one(map[string]any{"name": "story"}), "Do {{story}} and {{other}}."},
		"the legacy placeholder":       {one(map[string]any{"name": "story"}), "Do {{ input }}."},
		"duplicate name":               {[]any{map[string]any{"name": "a"}, map[string]any{"name": "a"}}, "Do {{a}}."},
		"seven fields":                 {seven, "Go."},
		"no field":                     {[]any{}, "Go."},
		"template without fields":      {nil, "Go."},
		"fields is a mapping":          {map[string]any{"name": "a"}, "Go."},
		"fields is text":               {"story", "Go."},
		"an entry that is no mapping":  {[]any{map[string]any{"name": "a"}, "b"}, "Do {{a}}."},
		"no name":                      {one(map[string]any{"label": "No name"}), "Go."},
		"upper case name":              {one(map[string]any{"name": "Story"}), "Go."},
		"name starts with a digit":     {one(map[string]any{"name": "9a"}), "Go."},
		"name with a dash":             {one(map[string]any{"name": "a-b"}), "Go."},
		"name too long":                {one(map[string]any{"name": strings.Repeat("a", 33)}), "Go."},
		"name not text":                {one(map[string]any{"name": 5}), "Go."},
		"unknown type":                 {one(map[string]any{"name": "a", "type": "date"}), "Go."},
		"type in another case":         {one(map[string]any{"name": "a", "type": "Text"}), "Go."},
		"type not text":                {one(map[string]any{"name": "a", "type": 3}), "Go."},
		"choice without options":       {one(map[string]any{"name": "a", "type": "choice"}), "Go."},
		"choice with no options":       {one(map[string]any{"name": "a", "type": "choice", "options": []any{}}), "Go."},
		"choice with no usable option": {one(map[string]any{"name": "a", "type": "choice", "options": []any{"", "  ", 5, nil, map[string]any{"label": "No value"}, map[string]any{"value": ""}}}), "Go."},
		"options is text":              {one(map[string]any{"name": "a", "type": "choice", "options": "android"}), "Go."},
		"fields without template":      {one(map[string]any{"name": "a"}), nil},
		"empty template":               {one(map[string]any{"name": "a"}), ""},
		"blank template":               {one(map[string]any{"name": "a"}), "   \n"},
		"template not text":            {one(map[string]any{"name": "a"}), 5},
	}
	for what, c := range cases {
		formOnly := map[string]any{"title": "Form only", "fields": c[0], "template": c[1]}
		both := map[string]any{"title": "Both", "fields": c[0], "template": c[1], "prompt": "Do it."}
		same(t, what, cardsFrom(t, formOnly, both), `[{"title": "Both", "description": "", "icon": "sparkles", "prompt": "Do it."}]`)
	}
}

func TestFields(t *testing.T) {
	f, _ := field(t, map[string]any{"name": "story"})
	same(t, "a minimal field", f, `{"name": "story", "label": "story", "type": "text", "placeholder": "", "required": true}`)

	six := []any{}
	for i := 0; i < 5; i++ {
		six = append(six, map[string]any{"name": "f" + string(rune('0'+i))})
	}
	six = append(six, map[string]any{"name": strings.Repeat("n", 32)})
	if got := cardsFrom(t, formCard(six, "Go.")); len(got) != 1 || len(got[0].Fields) != 6 {
		t.Errorf("six fields and a 32-character name: %+v", got)
	}

	f, _ = field(t, map[string]any{"name": "a", "label": "  " + strings.Repeat("L", 600), "placeholder": strings.Repeat("P", 600) + "  "})
	if f.Label != strings.Repeat("L", 500) || f.Placeholder != strings.Repeat("P", 500) {
		t.Errorf("label and placeholder: %d, %d", len(f.Label), len(f.Placeholder))
	}
	if f, _ = field(t, map[string]any{"name": "a", "label": 5, "placeholder": []any{"x"}}); f.Label != "a" || f.Placeholder != "" {
		t.Errorf("a label that is no text: %+v", f)
	}
	for raw, want := range map[any]bool{false: false, true: true, "no": true, 0: true} {
		if f, _ := field(t, map[string]any{"name": "a", "required": raw}); f.Required != want {
			t.Errorf("required %v: %v", raw, f.Required)
		}
	}

	hint := map[string]any{"source": "jira.issues", "params": map[string]any{"types": []any{"Epic"}}}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{"name": "a"}
		for k, v := range hint {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	if f, _ := field(t, with(nil)); f.Source != "jira.issues" || f.Params == nil {
		t.Errorf("a text field's source: %+v", f)
	}
	for _, kind := range []string{"textarea", "choice", "file"} {
		f, ok := field(t, with(map[string]any{"type": kind, "options": []any{"x"}}))
		if !ok || f.Type != kind || f.Source != "" || f.Params != nil {
			t.Errorf("%s with a source: %+v", kind, f)
		}
		if kind != "choice" && (f.Options != nil || f.Multiple) {
			t.Errorf("%s with options: %+v", kind, f)
		}
	}
	f, _ = field(t, map[string]any{"name": "a", "source": "Jira Issues", "params": map[string]any{"Bad": 1, "f": 1.5}})
	same(t, "a bad source costs only itself", f, `{"name": "a", "label": "a", "type": "text", "placeholder": "", "required": true}`)
}

func TestChoices(t *testing.T) {
	f, _ := field(t, map[string]any{"name": "a", "type": "choice", "options": []any{
		" android ", map[string]any{"value": "ios", "label": "iOS"}, map[string]any{"value": "web"}, map[string]any{"value": "tv", "label": 5},
		"", 7, map[string]any{"label": "No value"}, strings.Repeat("v", 250), map[string]any{"value": "long", "label": strings.Repeat("l", 250)},
	}})
	same(t, "options", f.Options, `[{"value": "android", "label": "android"}, {"value": "ios", "label": "iOS"},
		{"value": "web", "label": "web"}, {"value": "tv", "label": "tv"},
		{"value": "`+strings.Repeat("v", 200)+`", "label": "`+strings.Repeat("v", 200)+`"},
		{"value": "long", "label": "`+strings.Repeat("l", 200)+`"}]`)
	if f.Multiple {
		t.Error("multiple without asking")
	}
	many := []any{}
	for i := 0; i < 25; i++ {
		many = append(many, "o"+string(rune('a'+i)))
	}
	if f, _ := field(t, map[string]any{"name": "a", "type": "choice", "options": many}); len(f.Options) != 20 {
		t.Errorf("%d options", len(f.Options))
	}
	for raw, want := range map[any]bool{true: true, false: false, "yes": false, 1: false} {
		if f, _ := field(t, map[string]any{"name": "a", "type": "choice", "options": []any{"x"}, "multiple": raw}); f.Multiple != want {
			t.Errorf("multiple %v: %v", raw, f.Multiple)
		}
	}
	type defaultCase struct {
		multiple bool
		raw      any
		want     any
	}
	for _, c := range []defaultCase{
		{true, []any{"android", "windows", "ios"}, []string{"android", "ios"}},
		{true, "ios", "ios"},
		{true, []any{"windows"}, nil},
		{true, "windows", nil},
		{false, []any{"windows", "ios", "android"}, []string{"ios"}},
		{false, "android", "android"},
		{false, " android ", "android"},
		{false, "windows", nil},
		{false, []any{}, nil},
		{false, 5, nil},
	} {
		f, _ := field(t, map[string]any{"name": "a", "type": "choice", "options": []any{"android", "ios"}, "multiple": c.multiple, "default": c.raw})
		if !reflect.DeepEqual(f.Default, c.want) {
			t.Errorf("default %v (multiple %v): %#v", c.raw, c.multiple, f.Default)
		}
	}
}

func TestTextDefaultsAndFileEndings(t *testing.T) {
	long := []any{}
	want := []string{}
	for i := 0; i < 25; i++ {
		long = append(long, "d"+string(rune('a'+i)))
		if i < 20 {
			want = append(want, "d"+string(rune('a'+i)))
		}
	}
	for _, c := range []struct {
		raw, want any
	}{
		{"  FX-12 ", "FX-12"},
		{[]any{"a", " b ", "", 5, nil}, []string{"a", "b"}},
		{long, want},
		{"   ", nil},
		{[]any{}, nil},
		{[]any{"", "  "}, nil},
		{5, nil},
		{map[string]any{"value": "x"}, nil},
	} {
		if f, _ := field(t, map[string]any{"name": "a", "default": c.raw}); !reflect.DeepEqual(f.Default, c.want) {
			t.Errorf("default %v: %#v", c.raw, f.Default)
		}
	}

	f, _ := field(t, map[string]any{"name": "a", "type": "file",
		"accept": []any{".CSV", ".xlsx", "csv", ".tar.gz", ".", "." + strings.Repeat("x", 11), "*.csv", 5, ".x1"}})
	if !reflect.DeepEqual(f.Accept, []string{".csv", ".xlsx", ".x1"}) {
		t.Errorf("accept: %v", f.Accept)
	}
	endings := []any{}
	for i := 0; i < 12; i++ {
		endings = append(endings, ".e"+string(rune('a'+i)))
	}
	if f, _ := field(t, map[string]any{"name": "a", "type": "file", "accept": endings}); len(f.Accept) != 8 {
		t.Errorf("%d endings", len(f.Accept))
	}
	for _, raw := range []map[string]any{
		{"name": "a", "type": "file", "accept": []any{"csv", 5}},
		{"name": "a", "type": "file", "accept": ".csv"},
		{"name": "a", "accept": []any{".csv"}},
	} {
		if f, _ := field(t, raw); f.Accept != nil {
			t.Errorf("%v: %v", raw, f.Accept)
		}
	}

	// A file is attached, not quoted, so no placeholder needs to name it; space inside the braces is allowed.
	cards := cardsFrom(t, formCard([]any{map[string]any{"name": "story"}, map[string]any{"name": "csv", "type": "file"}},
		"  Run {{ story }} now. "+strings.Repeat("x", 4500)))
	if len(cards) != 1 || !strings.HasPrefix(cards[0].Template, "Run {{ story }} now. x") || len(cards[0].Template) != 4000 {
		t.Errorf("template: %+v", cards)
	}
}

// What a kit says a chat starts with: read from its source's portal folder,
// whatever the case of its names, and not copied into the project.
func TestAKitCarriesItsWelcomeAndCards(t *testing.T) {
	src := tree(t, map[string]string{
		"AGENTS.md":         "# You\n",
		"Portal/Welcome.md": "\xef\xbb\xbf\r\n  Hello **there**.\r\nSecond line.\r\n\r\n",
		"Portal/cards.yaml": "cards:\r\n  - title: T\r\n    prompt: |\r\n      P\r\n      Q\r\n",
		"Portal/notes.md":   "not read\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Welcome != "Hello **there**.\nSecond line." || len(got.Cards) != 1 || got.Cards[0].Prompt != "P\nQ" {
		t.Fatalf("built: %q %+v", got.Welcome, got.Cards)
	}
	missing(t, dst, "portal", "Portal")
	kept, ok := Read(dst)
	if !ok || kept.Welcome != got.Welcome || !reflect.DeepEqual(kept.Cards, got.Cards) {
		t.Errorf("read back: %+v", kept)
	}

	// The cards alone changed: the same files, so the same stamp, and the summary says the new cards.
	src2 := tree(t, map[string]string{"AGENTS.md": "# You\n", "portal/cards.yaml": "- title: Other\n  prompt: P\n"})
	again, err := Build(src2, dst)
	if err != nil || again.Stamp != got.Stamp || again.Welcome != "" || titles(again.Cards)[0] != "Other" {
		t.Fatalf("again: %+v %v", again, err)
	}
	if kept, _ := Read(dst); titles(kept.Cards)[0] != "Other" {
		t.Errorf("the summary in the project: %+v", kept.Cards)
	}

	// A file that is no YAML is said; the kit is made all the same.
	bad := tree(t, map[string]string{"AGENTS.md": "# You\n", "portal/cards.yaml": "cards: [ unclosed", "portal/welcome.md": "Hi"})
	built, err := Build(bad, filepath.Join(t.TempDir(), "kit"))
	if err != nil || built.Welcome != "Hi" || len(built.Cards) != 0 || len(built.Skipped) != 1 ||
		!strings.HasPrefix(built.Skipped[0], "portal/cards.yaml: it is not valid YAML") {
		t.Errorf("a bad cards file: %+v %v", built, err)
	}

	// Nothing of a chat's start makes a kit by itself.
	if _, err := Build(tree(t, map[string]string{"portal/welcome.md": "Hi"}), filepath.Join(t.TempDir(), "kit")); err != ErrEmpty {
		t.Errorf("only a welcome: %v", err)
	}
	// Without a portal folder there are no cards, and the list is still a list.
	plain, _ := Build(tree(t, map[string]string{"AGENTS.md": "# You\n"}), filepath.Join(t.TempDir(), "kit"))
	if plain.Cards == nil || plain.Welcome != "" || jsonOf(t, plain.Cards) != "[]" {
		t.Errorf("no portal folder: %+v", plain)
	}
}

func TestAWelcomeIsCutToItsLimit(t *testing.T) {
	src := tree(t, map[string]string{"AGENTS.md": "# You\n", "portal/welcome.md": strings.Repeat("字", 4500)})
	got, err := Build(src, filepath.Join(t.TempDir(), "kit"))
	if err != nil || len([]rune(got.Welcome)) != 4000 {
		t.Errorf("%d characters, %v", len([]rune(got.Welcome)), err)
	}
}
