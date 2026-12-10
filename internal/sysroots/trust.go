package sysroots

import (
	"bytes"
	"encoding/xml"
	"strings"
)

// A Mac keeps whether a certificate is trusted apart from the keychain that
// holds it. `security trust-settings-export -d` writes the administrator's
// settings as a property list: a trustList keyed by each certificate's SHA-1,
// whose trustSettings say what it is trusted for. An empty list means "trust
// it as a root"; an entry's kSecTrustSettingsResult is 1 or 2 for trusted, 3
// for denied, 4 for no opinion, and 1 when it is left out.

type plistNode struct {
	XMLName  xml.Name
	Text     string      `xml:",chardata"`
	Children []plistNode `xml:",any"`
}

// pairs reads a <dict> as its keys and values, in order.
func (n plistNode) pairs() map[string]plistNode {
	out := map[string]plistNode{}
	for i := 0; i+1 < len(n.Children); i += 2 {
		if n.Children[i].XMLName.Local == "key" {
			out[strings.TrimSpace(n.Children[i].Text)] = n.Children[i+1]
		}
	}
	return out
}

// adminTrusted returns the SHA-1 (upper-case hex) of each certificate the
// settings trust and do not deny.
func adminTrusted(data []byte) map[string]bool {
	var root plistNode
	if xml.NewDecoder(bytes.NewReader(data)).Decode(&root) != nil || len(root.Children) == 0 {
		return nil
	}
	list, ok := root.Children[0].pairs()["trustList"]
	if !ok {
		return nil
	}
	out := map[string]bool{}
	for sum, entry := range list.pairs() {
		settings, ok := entry.pairs()["trustSettings"]
		if !ok || settings.XMLName.Local != "array" {
			continue
		}
		trusted, denied := len(settings.Children) == 0, false
		for _, s := range settings.Children {
			result := "1"
			if r, ok := s.pairs()["kSecTrustSettingsResult"]; ok {
				result = strings.TrimSpace(r.Text)
			}
			switch result {
			case "1", "2":
				trusted = true
			case "3":
				denied = true
			}
		}
		if trusted && !denied {
			out[strings.ToUpper(sum)] = true
		}
	}
	return out
}
