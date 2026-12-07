package portalapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// A starter card's field can name a list to pick its value from (input.source
// in a kit's portal/cards.yaml, such as jira.issues): the member's recent work
// in a connected system. The Portal lists it with the member's own connector
// settings, as for its own chat, and Spark only asks and shows (the Portal's
// DESKTOP_CONTRACT.md, section 15). A source the Portal does not offer Spark,
// and every source while Spark is not signed in, stays a plain text box.

// SuggestionSource is a list the Portal offers Spark.
type SuggestionSource struct {
	ID        string `json:"id"`
	Connector string `json:"connector"` // the connector a member sets up for it, such as jira
	// Searchable says whether typing asks the Portal again; the others are a
	// short list the page filters by itself.
	Searchable bool `json:"searchable"`
}

// SuggestionAsk is what one request for a list says: what the member typed,
// the source's params with the form's values already in them, and the values
// the member used with the field before, newest first.
type SuggestionAsk struct {
	Q      string              `json:"q"`
	Params map[string][]string `json:"params"`
	Recent []string            `json:"recent"`
}

// Suggestions is one list, in groups.
type Suggestions struct {
	Source string `json:"source"`
	// State is ok, not_configured (the member has not set up Connector) or
	// unavailable (the system did not answer usably; Reason says how).
	State     string            `json:"state"`
	Groups    []SuggestionGroup `json:"groups"`
	Connector string            `json:"connector"`
	Reason    string            `json:"reason"`
	// Identity is shared when the connector signs in with shared credentials,
	// unknown when the member was not found in the system.
	Identity string `json:"identity"`
}

// SuggestionGroup is a part of a list under a heading the page has words for
// (assigned, review_requested...).
type SuggestionGroup struct {
	ID    string           `json:"id"`
	Items []SuggestionItem `json:"items"`
}

// SuggestionItem is one row. Value is what a pick puts into the prompt; the
// rest is shown only, being words other people wrote into the system.
type SuggestionItem struct {
	Value    string `json:"value"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Meta     string `json:"meta,omitempty"`   // an instant, shown as "2 hours ago"
	Badge    string `json:"badge,omitempty"`  // the system's own word, such as a Jira status
	Status   string `json:"status,omitempty"` // open, draft, failed, ahead...
	Count    *int   `json:"count,omitempty"`
	// Fields are values the row offers the form's other fields, by their names.
	Fields map[string]string `json:"fields,omitempty"`
}

// The Portal's limits on a request (its app/api/suggestions.py), kept here so
// what Spark asks for is never refused for its size.
const (
	maxSuggestQuery   = 200
	maxSuggestParams  = 8
	maxSuggestValues  = 10
	maxSuggestValue   = 200
	maxSuggestRecent  = 5
	maxSuggestRecentN = 500
	// What Spark shows of an answer.
	maxSuggestGroups = 20
	maxSuggestItems  = 30
	maxSuggestText   = 500
	// A picker is waited on with a hand on the mouse; the Portal gives a
	// source eight seconds.
	suggestTime = 15 * time.Second
)

var (
	suggestSourcePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
	suggestNamePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// SuggestionSources is the lists the Portal offers Spark. None while Spark is
// not signed in, nor from a Portal from before it offered any (404).
func (c Client) SuggestionSources(ctx context.Context) ([]SuggestionSource, error) {
	if c.Token == "" {
		return []SuggestionSource{}, nil
	}
	var answer struct {
		Sources []SuggestionSource `json:"sources"`
	}
	err := c.send(ctx, suggestTime, http.MethodGet, "/api/desktop/suggestions", nil, &answer)
	if errors.Is(err, ErrNoSupport) {
		return []SuggestionSource{}, nil
	}
	if err != nil {
		return nil, err
	}
	sources := []SuggestionSource{}
	for _, s := range answer.Sources {
		if suggestSourcePattern.MatchString(s.ID) && len(s.ID) <= 64 {
			sources = append(sources, s)
		}
	}
	return sources, nil
}

// SuggestionPath is the address of one request for a list.
func SuggestionPath(source string, ask SuggestionAsk) (string, error) {
	if len(source) > 64 || !suggestSourcePattern.MatchString(source) {
		return "", errors.New("that is not the name of a list")
	}
	query := url.Values{}
	if q := clip(strings.TrimSpace(ask.Q), maxSuggestQuery); q != "" {
		query.Set("q", q)
	}
	names := make([]string, 0, len(ask.Params))
	for name := range ask.Params {
		if suggestNamePattern.MatchString(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	kept := 0
	for _, name := range names {
		values := []string{}
		for _, v := range ask.Params[name] {
			if v = clip(strings.TrimSpace(v), maxSuggestValue); v != "" && len(values) < maxSuggestValues {
				values = append(values, v)
			}
		}
		if len(values) == 0 || kept == maxSuggestParams {
			continue
		}
		kept++
		query["p."+name] = values
	}
	for _, v := range ask.Recent {
		if v = clip(strings.TrimSpace(v), maxSuggestRecentN); v != "" && len(query["recent"]) < maxSuggestRecent {
			query.Add("recent", v)
		}
	}
	path := "/api/desktop/suggestions/" + url.PathEscape(source)
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return path, nil
}

// Suggestions is one list for a field. A list the Portal does not offer Spark
// is an error, which the page shows as a list that could not be loaded.
func (c Client) Suggestions(ctx context.Context, source string, ask SuggestionAsk) (Suggestions, error) {
	path, err := SuggestionPath(source, ask)
	if err != nil {
		return Suggestions{}, err
	}
	var answer Suggestions
	if err := c.send(ctx, suggestTime, http.MethodGet, path, nil, &answer); err != nil {
		return Suggestions{}, err
	}
	return answer.tidy(source), nil
}

// tidy keeps what the page shows of an answer, in the shape it expects.
func (s Suggestions) tidy(source string) Suggestions {
	out := Suggestions{Source: source, State: s.State, Groups: []SuggestionGroup{},
		Connector: clip(s.Connector, 64), Reason: clip(s.Reason, 64), Identity: clip(s.Identity, 64)}
	if out.State == "" {
		out.State = "ok"
	}
	for _, g := range s.Groups {
		if len(out.Groups) == maxSuggestGroups {
			break
		}
		group := SuggestionGroup{ID: clip(g.ID, 64), Items: []SuggestionItem{}}
		for _, item := range g.Items {
			// A value goes into the prompt as it is: one too long to keep whole is no row.
			if item.Value = strings.TrimSpace(item.Value); item.Value == "" || utf8.RuneCountInString(item.Value) > maxSuggestText {
				continue
			}
			if len(group.Items) == maxSuggestItems {
				break
			}
			item.Title, item.Subtitle = clip(item.Title, maxSuggestText), clip(item.Subtitle, maxSuggestText)
			item.Meta, item.Badge, item.Status = clip(item.Meta, 64), clip(item.Badge, 64), clip(item.Status, 64)
			fields := map[string]string{}
			for name, v := range item.Fields {
				if suggestNamePattern.MatchString(name) && len(fields) < 20 {
					fields[name] = clip(v, maxSuggestText)
				}
			}
			item.Fields = nil
			if len(fields) > 0 {
				item.Fields = fields
			}
			group.Items = append(group.Items, item)
		}
		if len(group.Items) > 0 {
			out.Groups = append(out.Groups, group)
		}
	}
	return out
}

// clip keeps the first limit characters of s.
func clip(s string, limit int) string {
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
