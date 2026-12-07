package browser

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// keyDef is a key as the DevTools protocol presses it.
type keyDef struct {
	key  string // the key's name in a KeyboardEvent
	code string // the physical key
	vk   int    // the Windows virtual-key code
	text string // what it types, "" for none
}

var namedKeys = map[string]keyDef{
	"enter":      {"Enter", "Enter", 13, "\r"},
	"return":     {"Enter", "Enter", 13, "\r"},
	"escape":     {"Escape", "Escape", 27, ""},
	"esc":        {"Escape", "Escape", 27, ""},
	"tab":        {"Tab", "Tab", 9, ""},
	"backspace":  {"Backspace", "Backspace", 8, ""},
	"delete":     {"Delete", "Delete", 46, ""},
	"space":      {" ", "Space", 32, " "},
	"arrowup":    {"ArrowUp", "ArrowUp", 38, ""},
	"arrowdown":  {"ArrowDown", "ArrowDown", 40, ""},
	"arrowleft":  {"ArrowLeft", "ArrowLeft", 37, ""},
	"arrowright": {"ArrowRight", "ArrowRight", 39, ""},
	"up":         {"ArrowUp", "ArrowUp", 38, ""},
	"down":       {"ArrowDown", "ArrowDown", 40, ""},
	"left":       {"ArrowLeft", "ArrowLeft", 37, ""},
	"right":      {"ArrowRight", "ArrowRight", 39, ""},
	"home":       {"Home", "Home", 36, ""},
	"end":        {"End", "End", 35, ""},
	"pageup":     {"PageUp", "PageUp", 33, ""},
	"pagedown":   {"PageDown", "PageDown", 34, ""},
	"f5":         {"F5", "F5", 116, ""},
}

// Modifier bits of the DevTools protocol.
const (
	modAlt   = 1
	modCtrl  = 2
	modMeta  = 4
	modShift = 8
)

// press is a key and the modifiers held with it.
type press struct {
	def       keyDef
	modifiers int
	printable bool // it types a character
}

// parseKey reads a key the assistant named: Enter, Escape, Tab, ArrowDown,
// a character, or one with modifiers: Control+A, Shift+Tab.
func parseKey(spec string) (press, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return press{}, errors.New("name a key: Enter, Escape, Tab, ArrowDown, a letter, Control+A")
	}
	var p press
	parts := strings.Split(spec, "+")
	name := parts[len(parts)-1]
	if name == "" && len(parts) > 1 { // "Control++" is the plus key
		name, parts = "+", parts[:len(parts)-1]
	}
	for _, mod := range parts[:len(parts)-1] {
		switch strings.ToLower(mod) {
		case "control", "ctrl":
			p.modifiers |= modCtrl
		case "shift":
			p.modifiers |= modShift
		case "alt", "option":
			p.modifiers |= modAlt
		case "meta", "cmd", "command", "win":
			p.modifiers |= modMeta
		default:
			return press{}, errors.New(quote(mod) + " is not a modifier: Control, Shift, Alt or Meta")
		}
	}
	if def, ok := namedKeys[strings.ToLower(name)]; ok {
		p.def = def
		p.printable = def.text != "" && def.key != "Enter"
		return p, nil
	}
	if utf8.RuneCountInString(name) != 1 {
		return press{}, errors.New(quote(name) + " is not a key: name one, such as Enter, Escape, Tab, ArrowDown, a letter")
	}
	r, _ := utf8.DecodeRuneInString(name)
	def := keyDef{key: name, text: name}
	switch {
	case r >= 'a' && r <= 'z':
		def.code, def.vk = "Key"+strings.ToUpper(name), int(r-'a'+'A')
	case r >= 'A' && r <= 'Z':
		def.code, def.vk = "Key"+name, int(r)
		if p.modifiers&(modCtrl|modAlt|modMeta) == 0 {
			p.modifiers |= modShift // a capital letter; Control+A is not Control+Shift+A
		}
	case r >= '0' && r <= '9':
		def.code, def.vk = "Digit"+name, int(r)
	}
	if p.modifiers&(modCtrl|modAlt|modMeta) != 0 {
		// A shortcut types nothing: Control+A selects all.
		def.text = ""
		def.key = strings.ToLower(def.key)
	}
	p.def, p.printable = def, def.text != ""
	return p, nil
}

// events are the key's DevTools events, down and up.
func (p press) events() []map[string]any {
	down := map[string]any{"type": "rawKeyDown", "key": p.def.key, "code": p.def.code, "windowsVirtualKeyCode": p.def.vk,
		"nativeVirtualKeyCode": p.def.vk, "modifiers": p.modifiers}
	if p.def.text != "" {
		down["type"] = "keyDown"
		down["text"], down["unmodifiedText"] = p.def.text, p.def.text
	}
	up := map[string]any{"type": "keyUp", "key": p.def.key, "code": p.def.code, "windowsVirtualKeyCode": p.def.vk,
		"nativeVirtualKeyCode": p.def.vk, "modifiers": p.modifiers}
	return []map[string]any{down, up}
}

func (p press) isEnter() bool { return p.def.key == "Enter" && p.modifiers == 0 }
