package fakeportal

import (
	"net/http"
	"strings"
	"time"
)

// The lists a starter card's field picks from (the Portal's
// DESKTOP_CONTRACT.md, section 15): the member's recent work in made-up
// systems, in the Portal's own shape. Confluence is a connector the member
// has not set up here, so its list says so.

// suggestionSources is what the Portal offers the app, in its order.
var suggestionSources = []obj{
	{"id": "jira.issues", "connector": "jira", "searchable": true},
	{"id": "github.pull_requests", "connector": "github", "searchable": true},
	{"id": "github.branches", "connector": "github", "searchable": true},
	{"id": "github.repos", "connector": "github", "searchable": true},
	{"id": "github.paths", "connector": "github", "searchable": true},
	{"id": "confluence.pages", "connector": "confluence", "searchable": true},
	{"id": "ci.failed_builds", "connector": "jenkins", "searchable": true},
	{"id": "aws.accounts", "connector": "aws", "searchable": false},
}

func (s *Server) suggestionSources(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, obj{"sources": suggestionSources})
}

// row is one item of a list; fields come in pairs of name and value.
func row(value, title, subtitle string, extra obj, fields ...string) obj {
	item := obj{"value": value, "title": title}
	if subtitle != "" {
		item["subtitle"] = subtitle
	}
	for k, v := range extra {
		item[k] = v
	}
	if len(fields) > 1 {
		named := obj{}
		for i := 0; i+1 < len(fields); i += 2 {
			named[fields[i]] = fields[i+1]
		}
		item["fields"] = named
	}
	return item
}

// matching keeps the rows whose words have all of q's.
func matching(rows []obj, q string) []obj {
	words := strings.Fields(strings.ToLower(q))
	out := []obj{}
	for _, item := range rows {
		text := strings.ToLower(item["value"].(string) + " " + item["title"].(string) + " " + func() string {
			s, _ := item["subtitle"].(string)
			return s
		}())
		all := true
		for _, w := range words {
			all = all && strings.Contains(text, w)
		}
		if all {
			out = append(out, item)
		}
	}
	return out
}

func (s *Server) suggestions(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	source := r.PathValue("source")
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	ago := func(d time.Duration) obj {
		return obj{"meta": time.Now().UTC().Add(-d).Format("2006-01-02T15:04:05Z")}
	}
	with := func(extra obj, more obj) obj {
		out := obj{}
		for k, v := range extra {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	// A searched list is one group of results; the first is a few groups of
	// what the member did lately.
	answer := func(groups ...obj) obj {
		return obj{"source": source, "state": "ok", "groups": groups, "connector": strings.SplitN(source, ".", 2)[0], "identity": "personal"}
	}
	group := func(id string, rows ...obj) obj { return obj{"id": id, "items": rows} }
	searched := func(all []obj) obj { return answer(group("results", matching(all, q)...)) }

	var body obj
	switch source {
	case "jira.issues":
		viewed := []obj{
			row("PAY-412", "PAY-412", "Payments API returns 502 after the 4.2 release", with(ago(2*time.Hour), obj{"badge": "In Progress"}), "key", "PAY-412"),
			row("PAY-398", "PAY-398", "Retry the card authorisation once on a timeout", with(ago(26*time.Hour), obj{"badge": "To Do"}), "key", "PAY-398"),
		}
		assigned := []obj{row("WEB-77", "WEB-77", "The login page forgets the language", with(ago(3*24*time.Hour), obj{"badge": "To Do"}), "key", "WEB-77")}
		if len(q) >= 2 {
			body = searched(append(viewed, assigned...))
		} else {
			body = answer(group("viewed", viewed...), group("assigned", assigned...))
		}
	case "github.pull_requests":
		review := []obj{
			row("https://github.example/example/payments/pull/7", "Retry the card authorisation once", "example/payments", with(ago(40*time.Minute), obj{"badge": "#7", "status": "open"})),
			row("https://github.example/example/web/pull/31", "Keep the language on the login page", "example/web", with(ago(5*time.Hour), obj{"badge": "#31", "status": "open"})),
		}
		mine := []obj{row("https://github.example/example/payments/pull/9", "Log the gateway's answer on a 502", "example/payments", with(ago(26*time.Hour), obj{"badge": "#9", "status": "draft"}))}
		if len(q) >= 2 {
			body = searched(append(review, mine...))
		} else {
			body = answer(group("review_requested", review...), group("mine", mine...))
		}
	case "github.branches":
		noPR := []obj{row("branch feat/retry-timeout of example/payments (default branch main)", "feat/retry-timeout", "example/payments", ago(3*time.Hour),
			"repo", "example/payments", "branch", "feat/retry-timeout", "base", "main")}
		hasPR := []obj{row("branch fix/login-language of example/web (default branch develop)", "fix/login-language", "example/web", with(ago(5*time.Hour), obj{"badge": "#31", "status": "open"}),
			"repo", "example/web", "branch", "fix/login-language", "base", "develop")}
		if len(q) >= 2 {
			body = searched(append(noPR, hasPR...))
		} else {
			body = answer(group("no_pr", noPR...), group("has_pr", hasPR...))
		}
	case "github.repos":
		repos := []obj{
			row("example/payments", "example/payments", "The payments service", ago(3*time.Hour), "repo", "example/payments", "base", "main"),
			row("example/web", "example/web", "The member-facing web app", ago(5*time.Hour), "repo", "example/web", "base", "develop"),
		}
		if len(q) >= 2 {
			body = searched(repos)
		} else {
			body = answer(group("recent", repos...))
		}
	case "github.paths":
		// The paths of the repository the card's other field names (params.repo).
		trees := map[string][]obj{
			"example/payments": {
				row("src/payments/client.py", "src/payments/client.py", "", nil),
				row("src/payments/retry.py", "src/payments/retry.py", "", nil),
				row("src/payments", "src/payments", "", obj{"status": "folder"}),
			},
			"example/web": {
				row("src/login/LoginPage.tsx", "src/login/LoginPage.tsx", "", nil),
				row("src/i18n", "src/i18n", "", obj{"status": "folder"}),
			},
		}
		paths, ok := trees[strings.TrimSpace(query.Get("p.repo"))]
		if !ok {
			body = answer()
		} else {
			body = answer(group("all", matching(paths, q)...))
		}
	case "confluence.pages":
		body = obj{"source": source, "state": "not_configured", "groups": []obj{}, "connector": "confluence"}
	case "ci.failed_builds":
		checks := []obj{row("https://github.example/example/payments/pull/7/checks", "unit-tests on #7", "example/payments", with(ago(35*time.Minute), obj{"status": "failed", "count": 3}))}
		groups := []obj{group("pr_checks", checks...)}
		// A job the member asked about before is looked at again.
		for _, used := range query["recent"] {
			if strings.HasPrefix(used, "https://jenkins.example/job/") {
				groups = append(groups, group("jenkins", row("https://jenkins.example/job/payments-deploy/42/", "payments-deploy #42", "Jenkins", with(ago(2*time.Hour), obj{"status": "failed"}))))
				break
			}
		}
		if len(q) >= 2 {
			body = answer(group("results", matching(checks, q)...))
		} else {
			body = answer(groups...)
		}
	case "aws.accounts":
		body = answer(group("accounts",
			row("cps-dev", "cps-dev", "111111111111 ap-east-1", nil, "account", "cps-dev", "account_id", "111111111111", "region", "ap-east-1"),
			row("cps-prod", "cps-prod", "222222222222 ap-east-1", nil, "account", "cps-prod", "account_id", "222222222222", "region", "ap-east-1"),
		))
	default:
		refuse(w, http.StatusNotFound, "Unknown source")
		return
	}
	s.mu.Lock()
	s.Asked = append(s.Asked, r.URL.RequestURI())
	s.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, body)
}
