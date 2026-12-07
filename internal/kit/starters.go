package kit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// What a chat with no messages yet shows, from the portal folder of the kit's
// source: the hosted runtime reads the same two files of the agent settings
// repository for the Portal's chat (its gateway/personalization.py), and the
// rules below are its rules, for the version of the cards that carries a form.
// A file that breaks them degrades the start of a chat; it never stops a kit.
//
//	portal/welcome.md  words under the greeting, in Markdown
//	portal/cards.yaml  the prompts a chat offers to start with
//
// Neither file is copied into the project: the OpenCode server does not read
// them, the app does, from the kit's summary. A change to them alone leaves
// the kit's stamp as it is, so it starts no server again.
const (
	PortalDir    = "portal"
	WelcomeFile  = "welcome.md"
	CardsFile    = "cards.yaml"
	maxStarterIn = 1 << 20 // the most of either file that is read
)

// The runtime's limits.
const (
	maxWelcomeChars = 4000
	maxCards        = 12 // entries of the file, counted before any is dropped
	maxCardChars    = 500
	maxPromptChars  = 4000
	maxIconChars    = 64
	maxFields       = 6
	maxOptions      = 20
	maxOptionChars  = 200
	maxDefaults     = 20
	maxAccept       = 8
	maxSourceChars  = 64
	maxParams       = 8
	maxParamChars   = 200
	maxParamItems   = 10
	maxParamItem    = 100
)

var (
	acceptPattern      = regexp.MustCompile(`^\.[A-Za-z0-9]{1,10}$`)
	placeholderPattern = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]*)\s*\}\}`)
	namePattern        = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	sourcePattern      = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
	fieldTypes         = map[string]bool{"text": true, "textarea": true, "choice": true, "file": true}
)

// Card is one prompt a chat offers to start with. One with an Input asks for
// one value, put in place of {{input}} in its prompt; one with Fields asks
// for each and puts them in its Template. A card may have a prompt and a
// form: whoever can show the form uses it.
type Card struct {
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Icon        string  `json:"icon"` // a Lucide icon's name
	Prompt      string  `json:"prompt"`
	Input       *Input  `json:"input,omitempty"`
	Fields      []Field `json:"fields,omitempty"`
	Template    string  `json:"template,omitempty"`
}

// Input is the one value a card's prompt asks for.
type Input struct {
	Label       string         `json:"label"`
	Placeholder string         `json:"placeholder"`
	Source      string         `json:"source,omitempty"` // a list to pick from, such as jira.issues
	Params      map[string]any `json:"params,omitempty"` // what narrows that list
	Multiline   bool           `json:"multiline,omitempty"`
}

// Field is one value of a card's form.
type Field struct {
	Name        string         `json:"name"`
	Label       string         `json:"label"`
	Type        string         `json:"type"` // text, textarea, choice or file
	Placeholder string         `json:"placeholder"`
	Required    bool           `json:"required"`
	Source      string         `json:"source,omitempty"` // text only
	Params      map[string]any `json:"params,omitempty"` // text only
	Options     []Option       `json:"options,omitempty"`
	Multiple    bool           `json:"multiple,omitempty"`
	Accept      []string       `json:"accept,omitempty"` // a file's endings, such as .pdf
	// Default is a string or a list of strings, as it was written.
	Default any `json:"default,omitempty"`
}

// Option is one answer of a choice.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// starters reads the portal folder of src into the summary.
func (b *builder) starters(src string) {
	dirName, ok := entry(src, PortalDir)
	if !ok || !folder(filepath.Join(src, dirName)) {
		return
	}
	dir := filepath.Join(src, dirName)
	note := func(file, why string) {
		b.summary.Skipped = append(b.summary.Skipped, PortalDir+"/"+file+": "+why)
	}
	if text, ok := starterText(dir, WelcomeFile, note); ok {
		b.summary.Welcome = cut(text, maxWelcomeChars)
	}
	if text, ok := starterText(dir, CardsFile, note); ok && text != "" {
		cards, err := ParseCards([]byte(text))
		if err != nil {
			note(CardsFile, err.Error())
		}
		b.summary.Cards = cards
	}
}

// starterText is one file of the portal folder, without the space around it;
// ok is false when there is none to read.
func starterText(dir, name string, note func(file, why string)) (string, bool) {
	file, ok := entry(dir, name)
	if !ok || !regular(filepath.Join(dir, file)) {
		return "", false
	}
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		note(name, "it could not be read")
		return "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStarterIn+1))
	if err != nil {
		note(name, "it could not be read")
		return "", false
	}
	if len(data) > maxStarterIn {
		note(name, fmt.Sprintf("it is larger than %d MB", maxStarterIn>>20))
		return "", false
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // a byte order mark
	if !utf8.Valid(data) {
		note(name, "it is not UTF-8 text")
		return "", false
	}
	// Line ends as the runtime reads them: Python's text mode makes each \n.
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	return strings.TrimSpace(text), true
}

// ParseCards reads the cards of a cards.yaml: a list of cards, or a mapping
// that holds one under "cards". What is not a usable card is left out; the
// error says the file is no YAML at all.
func ParseCards(data []byte) ([]Card, error) {
	cards := []Card{}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return cards, fmt.Errorf("it is not valid YAML (%v)", err)
	}
	parsed, err := (&reader{budget: maxYAMLNodes}).value(&doc)
	if err != nil {
		return cards, fmt.Errorf("it is not valid YAML (%v)", err)
	}
	raw := parsed
	if m, ok := mapping(parsed); ok {
		raw = m["cards"]
	}
	list, ok := raw.([]any)
	if !ok {
		return cards, nil
	}
	if len(list) > maxCards {
		list = list[:maxCards]
	}
	for _, item := range list {
		if card, ok := parseCard(item); ok {
			cards = append(cards, card)
		}
	}
	return cards, nil
}

func parseCard(raw any) (Card, bool) {
	m, ok := mapping(raw)
	if !ok {
		return Card{}, false
	}
	card := Card{Title: clean(m["title"], maxCardChars), Prompt: clean(m["prompt"], maxPromptChars)}
	fields, template, form := parseForm(m)
	// A card with no title has nothing to click; one with neither a prompt nor
	// a form does nothing when it is clicked.
	if card.Title == "" || (card.Prompt == "" && !form) {
		return Card{}, false
	}
	card.Description = clean(m["description"], maxCardChars)
	if card.Icon = clean(m["icon"], maxIconChars); card.Icon == "" {
		card.Icon = "sparkles"
	}
	// The one value of a prompt: without the prompt there is nothing to put it in.
	if in, ok := mapping(m["input"]); ok && card.Prompt != "" {
		card.Input = parseInput(in)
	}
	if form {
		card.Fields, card.Template = fields, template
	}
	return card, true
}

func parseInput(m map[string]any) *Input {
	in := &Input{Label: clean(m["label"], maxCardChars), Placeholder: clean(m["placeholder"], maxCardChars),
		Source: source(m["source"]), Params: params(m["params"]), Multiline: m["multiline"] == true}
	if in.Label == "" {
		in.Label = "Details"
	}
	return in
}

// parseForm is a card's fields and the template their values go in. They are
// usable together or not at all: one bad field, two of one name, or a
// placeholder no field fills would send a prompt with a hole in it, so the
// card then stands on its prompt alone. Too many fields are not cut down to
// size for the same reason.
func parseForm(m map[string]any) ([]Field, string, bool) {
	template := clean(m["template"], maxPromptChars)
	list, ok := m["fields"].([]any)
	if template == "" || !ok || len(list) < 1 || len(list) > maxFields {
		return nil, "", false
	}
	fields := []Field{}
	names := map[string]bool{}
	for _, item := range list {
		f, ok := parseField(item)
		if !ok || names[f.Name] {
			return nil, "", false
		}
		names[f.Name] = true
		fields = append(fields, f)
	}
	// A field no placeholder names is fine (a file is attached, not quoted).
	for _, match := range placeholderPattern.FindAllStringSubmatch(template, -1) {
		if !names[match[1]] {
			return nil, "", false
		}
	}
	return fields, template, true
}

func parseField(raw any) (Field, bool) {
	m, ok := mapping(raw)
	if !ok {
		return Field{}, false
	}
	name, ok := m["name"].(string)
	if !ok || !namePattern.MatchString(name) {
		return Field{}, false
	}
	kind := "text"
	if t, present := m["type"]; present && t != nil {
		s, ok := t.(string)
		if !ok || !fieldTypes[s] {
			return Field{}, false
		}
		kind = s
	}
	f := Field{Name: name, Label: clean(m["label"], maxCardChars), Type: kind,
		Placeholder: clean(m["placeholder"], maxCardChars), Required: true}
	if f.Label == "" {
		f.Label = name
	}
	if required, ok := m["required"].(bool); ok {
		f.Required = required
	}
	switch kind {
	case "text":
		// A list to pick from fills one line of text; the other types have a
		// control of their own.
		f.Source, f.Params = source(m["source"]), params(m["params"])
	case "choice":
		if f.Options = options(m["options"]); len(f.Options) == 0 {
			return Field{}, false
		}
		f.Multiple = m["multiple"] == true
	case "file":
		f.Accept = accept(m["accept"])
	}
	f.Default = defaults(m["default"], f)
	return f, true
}

func options(raw any) []Option {
	list, _ := raw.([]any)
	out := []Option{}
	for _, item := range list {
		if len(out) >= maxOptions {
			break
		}
		var o Option
		if m, ok := mapping(item); ok {
			o.Value = clean(m["value"], maxOptionChars)
			if o.Label = clean(m["label"], maxOptionChars); o.Label == "" {
				o.Label = o.Value
			}
		} else {
			o.Value = clean(item, maxOptionChars)
			o.Label = o.Value
		}
		if o.Value != "" {
			out = append(out, o)
		}
	}
	return out
}

func accept(raw any) []string {
	list, _ := raw.([]any)
	out := []string{}
	for _, item := range list {
		if s, ok := item.(string); ok && acceptPattern.MatchString(s) {
			out = append(out, strings.ToLower(s))
		}
	}
	if len(out) > maxAccept {
		out = out[:maxAccept]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// defaults is a field's default in the shape it was written, nil for none. A
// choice keeps only the defaults among its options: one the member cannot see
// picked would be sent without their knowing.
func defaults(raw any, f Field) any {
	limit := maxCardChars
	if f.Type == "choice" {
		limit = maxOptionChars
	}
	var values []string
	_, single := raw.(string)
	switch v := raw.(type) {
	case string:
		values = []string{clean(v, limit)}
	case []any:
		for _, item := range v {
			values = append(values, clean(item, limit))
		}
	default:
		return nil
	}
	kept := []string{}
	for _, value := range values {
		if value != "" && len(kept) < maxDefaults {
			kept = append(kept, value)
		}
	}
	if f.Type == "choice" {
		allowed := map[string]bool{}
		for _, o := range f.Options {
			allowed[o.Value] = true
		}
		chosen := []string{}
		for _, value := range kept {
			if allowed[value] {
				chosen = append(chosen, value)
			}
		}
		if !f.Multiple && len(chosen) > 1 {
			chosen = chosen[:1]
		}
		kept = chosen
	}
	switch {
	case len(kept) == 0:
		return nil
	case single:
		return kept[0]
	}
	return kept
}

// source is the name of a list to pick from, matched as written: a name with
// stray spaces or capitals is a mistake to drop, not to repair.
func source(raw any) string {
	s, ok := raw.(string)
	if !ok || len(s) > maxSourceChars || !sourcePattern.MatchString(s) {
		return ""
	}
	return s
}

// params are the usable entries of a mapping that narrows a list: whole
// numbers, true or false, text, and lists of text. An entry that is none of
// them is left out on its own. Of more than eight usable ones the first eight
// as the file has them are kept, as the runtime keeps them.
func params(raw any) map[string]any {
	m, ok := mapping(raw)
	if !ok {
		return nil
	}
	keys := keysOf(raw)
	out := map[string]any{}
	for _, key := range keys {
		if len(out) >= maxParams {
			break
		}
		if !namePattern.MatchString(key) {
			continue
		}
		switch v := m[key].(type) {
		case bool, int, int64, uint64:
			out[key] = v
		case string:
			out[key] = cut(strings.TrimSpace(v), maxParamChars)
		case []any:
			items := []string{}
			text := true
			for _, item := range v {
				s, ok := item.(string)
				if !ok {
					text = false
					break
				}
				if s = cut(strings.TrimSpace(s), maxParamItem); s != "" && len(items) < maxParamItems {
					items = append(items, s)
				}
			}
			if text {
				out[key] = items
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mapping is a YAML mapping with its text keys; a key of another kind cannot
// be one a card reads.
func mapping(raw any) (map[string]any, bool) {
	if m, ok := raw.(yamlMap); ok {
		return m.values, true
	}
	return nil, false
}

// keysOf is a mapping's text keys in the order the file has them.
func keysOf(raw any) []string {
	m, _ := raw.(yamlMap)
	return m.keys
}

// The most nodes a cards.yaml stands for once its aliases are followed: a
// few aliases of aliases are enough to stand for billions.
const maxYAMLNodes = 100_000

// yamlMap is a YAML mapping with its text keys, in the order they are
// written: what is read in the order of the file (a list's params) needs it,
// which a Go map does not keep.
type yamlMap struct {
	keys   []string
	values map[string]any
}

func (m *yamlMap) set(key string, value any) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

// reader turns a YAML document into the values the cards are read from: a
// mapping is a yamlMap, a sequence a []any, and a scalar what the YAML
// package makes of it, as yaml.Unmarshal into an any would. Like the runtime's
// reader it refuses a key written twice in one mapping, and it takes in a
// mapping merged with "<<" under the keys the mapping does not write itself.
type reader struct {
	budget int
}

func (r *reader) value(n *yaml.Node) (any, error) {
	if r.budget--; r.budget < 0 {
		return nil, errors.New("it stands for too much once its aliases are followed")
	}
	switch n.Kind {
	case 0:
		return nil, nil // an empty file
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return r.value(n.Content[0])
	case yaml.AliasNode:
		return r.value(n.Alias)
	case yaml.SequenceNode:
		list := make([]any, 0, len(n.Content))
		for _, item := range n.Content {
			v, err := r.value(item)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		return list, nil
	case yaml.MappingNode:
		return r.mapping(n)
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func (r *reader) mapping(n *yaml.Node) (any, error) {
	m := yamlMap{values: map[string]any{}}
	written := map[string]bool{}
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, item := n.Content[i], n.Content[i+1]
		if key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge" {
			merges = append(merges, item)
			continue
		}
		k, err := r.value(key)
		if err != nil {
			return nil, err
		}
		v, err := r.value(item)
		if err != nil {
			return nil, err
		}
		name, ok := k.(string)
		if !ok {
			continue
		}
		if written[name] {
			return nil, fmt.Errorf("line %d: the key %q is written twice", key.Line, name)
		}
		written[name] = true
		m.set(name, v)
	}
	// What a mapping merges in comes after its own keys; of a list of
	// mappings to merge, the first one that has a key gives it.
	for _, merge := range merges {
		sources := []*yaml.Node{merge}
		if merge.Kind == yaml.SequenceNode {
			sources = merge.Content
		}
		for _, from := range sources {
			v, err := r.value(from)
			if err != nil {
				return nil, err
			}
			other, ok := v.(yamlMap)
			if !ok {
				return nil, fmt.Errorf("line %d: only a mapping can be merged", from.Line)
			}
			for _, key := range other.keys {
				if _, ok := m.values[key]; !ok {
					m.set(key, other.values[key])
				}
			}
		}
	}
	return m, nil
}

// clean is text without the space around it, cut to limit characters; any
// other value is no text.
func clean(raw any, limit int) string {
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	return cut(strings.TrimSpace(s), limit)
}

// cut keeps the first limit characters of s.
func cut(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}
