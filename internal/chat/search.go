package chat

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"engineering-flow-platform-spark/internal/opencode"
)

// Search finds an agent's conversations by their titles and by what was said
// in them, the member's words and the assistant's. It reads the copies of the
// conversations kept on this computer (the store's cache, which the hub writes
// whenever a conversation is fetched and when a turn ends), so it is quick and
// works while disconnected. Their text is kept in memory between searches and
// read again only when a copy changes.
//
// A conversation with no copy yet has only its title searched. While
// connected, the hub fetches those in the background, newest first, and
// EvIndexed says when more of them can be searched.

// SearchHit is a conversation that has every word looked for: in its title or
// in one of its messages.
type SearchHit struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
	Updated   int64  `json:"updated"`
	// The first message that has the words, who wrote it (user, assistant,
	// or spark for an errand's outcome), and a piece of its text around them. Empty when only the
	// title has them.
	MessageID string `json:"messageId,omitempty"`
	Role      string `json:"role,omitempty"`
	Snippet   string `json:"snippet,omitempty"`
	// Matches counts the messages that have the words.
	Matches int `json:"matches"`
}

// SearchResult is what a search found, newest conversation first.
type SearchResult struct {
	Agent string      `json:"agent"`
	Query string      `json:"query"`
	Hits  []SearchHit `json:"hits"`
	// Pending counts the conversations whose messages could not be searched:
	// there is no copy of them on this computer yet.
	Pending int `json:"pending"`
	// Fetching says those are being fetched; EvIndexed tells as they come.
	Fetching bool `json:"fetching"`
}

// SearchIndexed says more of an agent's conversations can be searched.
type SearchIndexed struct {
	Agent string `json:"agent"`
}

// maxHits caps a result; the newest conversations are kept.
const maxHits = 100

// How much of a message a snippet shows. Before the first word found, as
// much as fills about one line of the list: measured in the width of the
// characters, where a Chinese character counts two. In all, so many
// characters.
const (
	snippetBefore = 28
	snippetLength = 150
)

// searchDoc is the searchable text of one conversation's copy.
type searchDoc struct {
	stamp string // the copy it was read from, as the store names it
	lines []searchLine
}

// searchLine is one message.
type searchLine struct {
	id    string
	role  string
	text  string // what was said, on one line, without markdown's marks
	lower string // text in lower case, rune for rune
}

// Search looks for the words of query, in any order and any case.
func (h *Hub) Search(query string) SearchResult {
	result := SearchResult{Agent: h.name, Query: query, Hits: []SearchHit{}}
	words := strings.Fields(lower(query))
	if len(words) == 0 {
		return result
	}
	list := h.searchable()

	var missing []string
	h.searchMu.Lock()
	if h.docs == nil {
		h.docs = map[string]*searchDoc{}
	}
	listed := map[string]bool{}
	for _, s := range list {
		listed[s.ID] = true
		doc := h.searchDoc(s.ID)
		if doc == nil {
			missing = append(missing, s.ID)
		}
		hit, ok := match(s, doc, words)
		if ok && len(result.Hits) < maxHits {
			result.Hits = append(result.Hits, hit)
		}
	}
	for id := range h.docs {
		if !listed[id] {
			delete(h.docs, id) // a conversation that is gone
		}
	}
	h.searchMu.Unlock()

	result.Pending = len(missing)
	if len(missing) > 0 {
		result.Fetching = h.fetchForSearch(missing)
	}
	return result
}

// searchable is the agent's conversations, newest first: the server's list
// when it has been read on this connection, otherwise the copy of the list
// on this computer.
func (h *Hub) searchable() []opencode.Session {
	h.mu.Lock()
	var list []opencode.Session
	if h.listed {
		for _, s := range h.tops {
			list = append(list, s)
		}
	}
	h.mu.Unlock()
	if list == nil {
		h.store.LoadCache(h.name, "sessions", &list)
	}
	tops := list[:0]
	for _, s := range list {
		if s.ParentID == "" && s.ID != "" {
			tops = append(tops, s)
		}
	}
	sort.Slice(tops, func(i, j int) bool {
		if tops[i].Updated != tops[j].Updated {
			return tops[i].Updated > tops[j].Updated
		}
		return tops[i].ID > tops[j].ID
	})
	return tops
}

// searchDoc returns a conversation's text, reading its copy again when that
// has changed; nil when there is no copy. The caller holds searchMu.
func (h *Hub) searchDoc(id string) *searchDoc {
	stamp := h.store.CacheStamp(h.name, id)
	if stamp == "" {
		delete(h.docs, id)
		return nil
	}
	if doc := h.docs[id]; doc != nil && doc.stamp == stamp {
		return doc
	}
	var messages []opencode.Message
	h.store.LoadCache(h.name, id, &messages)
	doc := &searchDoc{stamp: stamp, lines: make([]searchLine, 0, len(messages))}
	for _, m := range messages {
		if text := searchText(m); text != "" {
			doc.lines = append(doc.lines, searchLine{id: m.ID, role: whoSaid(m), text: text, lower: lower(text)})
		}
	}
	h.docs[id] = doc
	return doc
}

// match says whether a conversation has every word, and where. doc is nil
// when only the title can be searched.
func match(s opencode.Session, doc *searchDoc, words []string) (SearchHit, bool) {
	hit := SearchHit{SessionID: s.ID, Title: s.Title, Updated: s.Updated}
	title := s.Title
	if strings.HasPrefix(title, "New session - ") {
		title = "" // OpenCode's name for a conversation not named yet, which the app shows as Untitled
	}
	found := hasAll(lower(title), words)
	if doc != nil {
		for _, line := range doc.lines {
			if s.Revert != "" && line.id >= s.Revert {
				break // rolled back: the app does not show it, nor what came after (ids sort as they were made)
			}
			if !hasAll(line.lower, words) {
				continue
			}
			if hit.Matches == 0 {
				hit.MessageID, hit.Role, hit.Snippet = line.id, line.role, snippet(line, words)
			}
			hit.Matches++
		}
	}
	return hit, found || hit.Matches > 0
}

func hasAll(text string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// lower is s in lower case with as many characters as s, so that a place
// found in it is the same place in s.
func lower(s string) string { return strings.Map(unicode.ToLower, s) }

// snippet is the piece of a message around the first of the words in it.
func snippet(line searchLine, words []string) string {
	at := -1
	for _, w := range words {
		if i := strings.Index(line.lower, w); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	text := []rune(line.text)
	pos := 0
	if at > 0 {
		pos = utf8.RuneCountInString(line.lower[:at])
	}
	start, width := pos, 0
	for start > 0 {
		w := 1
		if wide(text[start-1]) {
			w = 2
		}
		if width+w > snippetBefore {
			break
		}
		width += w
		start--
	}
	// Start at a word, not in the middle of one.
	if start > 0 && !unicode.IsSpace(text[start-1]) && !wide(text[start-1]) {
		for i := start; i < pos; i++ {
			if unicode.IsSpace(text[i]) {
				start = i + 1
				break
			}
		}
	}
	end := min(len(text), start+snippetLength)
	piece := strings.TrimSpace(string(text[start:end]))
	if start > 0 {
		piece = "…" + piece
	}
	if end < len(text) {
		piece += "…"
	}
	return piece
}

// wide says a character takes the room of two: Chinese, Japanese and Korean
// script, and full-width forms and punctuation.
func wide(r rune) bool {
	return r >= 0x1100 && (unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana) ||
		(r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef))
}

// searchText is what a message says that can be searched: its text and the
// names of the files it carries, on one line. Of the message Spark sends when
// an errand ends, it is what the conversation shows: the assistant, the
// errand's title and why it failed.
func searchText(m opencode.Message) string { return saidIn(m, false) }

// whoSaid is whose a message is, as a hit says: user or assistant, or spark
// for the message Spark sends when an errand ends, which the conversation
// does not show as the member's.
func whoSaid(m opencode.Message) string {
	for _, p := range m.Parts {
		if p.Errand != nil {
			return "spark"
		}
	}
	return m.Role
}

// Said is what a message says, on one line and without markdown's marks:
// its text, the names of the files it carries, and what Spark sent folded
// under a message of its own (an assistant's reply to work handed to it).
func Said(m opencode.Message) string { return saidIn(m, true) }

func saidIn(m opencode.Message, notes bool) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Errand != nil && !notes {
			b.WriteString(strings.Join([]string{p.Errand.Agent, p.Errand.Title, p.Errand.Error}, " "))
			b.WriteByte('\n')
			continue
		}
		if (p.Type == "text" || p.Type == "file" || notes && p.Type == "note") && p.Text != "" {
			b.WriteString(p.Text)
			b.WriteByte('\n')
		}
	}
	return plain(b.String())
}

// plain puts markdown on one line and drops the marks that are not words:
// fences, heading and quote marks, emphasis, backticks and table rules.
func plain(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") || rule(line) {
			continue
		}
		if t := strings.TrimLeft(line, "#"); t != line && (t == "" || t[0] == ' ') {
			line = t
		}
		for strings.HasPrefix(line, ">") {
			line = strings.TrimSpace(line[1:])
		}
		b.WriteString(line)
		b.WriteByte(' ')
	}
	text := strings.NewReplacer("**", "", "__", "", "`", "").Replace(b.String())
	return strings.Join(strings.Fields(text), " ")
}

// rule says a line is a table's rule (|---|:--:|) or a horizontal rule.
func rule(line string) bool {
	if len(line) < 3 {
		return false
	}
	dashes := 0
	for _, r := range line {
		switch r {
		case '-':
			dashes++
		case '|', ':', ' ', '*', '_':
		default:
			return false
		}
	}
	return dashes > 0 || strings.Trim(line, "*_ ") == ""
}

// fetchForSearch brings copies of conversations that have none to this
// computer, one at a time and newest first, without holding up the search
// that asked. It says whether that is going on, which it can only while
// connected. A conversation the server would not give is not asked for again
// on this connection.
func (h *Hub) fetchForSearch(ids []string) bool {
	h.mu.Lock()
	if h.state != StateReady {
		h.mu.Unlock()
		return false
	}
	if h.fetching {
		h.mu.Unlock()
		return true
	}
	var todo []string
	for _, id := range ids {
		if !h.unfetched[id] {
			todo = append(todo, id)
		}
	}
	if len(todo) == 0 {
		h.mu.Unlock()
		return false
	}
	h.fetching = true
	ctx := h.ctx
	h.mu.Unlock()

	ended := h.own(ctx)
	go func() {
		defer ended()
		told := time.Now()
		for _, id := range todo {
			if ctx.Err() != nil {
				break
			}
			if h.store.CacheStamp(h.name, id) != "" {
				continue // the conversation was opened meanwhile
			}
			get, cancel := context.WithTimeout(ctx, 60*time.Second)
			list, err := h.oc.Messages(get, id)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					h.mu.Lock()
					h.unfetched[id] = true
					h.mu.Unlock()
				}
				continue
			}
			// Not for a conversation deleted while it was on its way, nor over a copy written meanwhile.
			h.mu.Lock()
			_, kept := h.tops[id]
			h.mu.Unlock()
			if kept && h.store.CacheStamp(h.name, id) == "" {
				h.store.SaveCache(h.name, id, list)
			}
			if time.Since(told) > 2*time.Second {
				told = time.Now()
				h.emit(EvIndexed, SearchIndexed{Agent: h.name})
			}
		}
		h.mu.Lock()
		h.fetching = false
		h.mu.Unlock()
		h.emit(EvIndexed, SearchIndexed{Agent: h.name})
	}()
	return true
}
