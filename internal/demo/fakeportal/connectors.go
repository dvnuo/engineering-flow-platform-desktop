package fakeportal

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The member changes their connectors from the app (the Portal's
// docs/DESKTOP_CONTRACT.md, section 13). The stand-in has forms for Image
// analysis and Jira, the member's own; Confluence, which follows the group's
// Default connectors until the member makes it theirs; GitHub; HEET;
// BrowserStack; AWS, with the three accounts the demo's aws-auth knows;
// Nexus, not set up yet; and PostgreSQL, whose card has a host for its
// address. The other
// connectors answer 404, as a connector the Portal does not let the app
// change, so the app's way back to the Portal page is shown too. As on the
// Portal, a credential is never sent: `set` says whether one is stored, a blank
// one sent back keeps it, and `clear` empties it.

type formState struct {
	values obj
	rows   map[string][]obj
}

type connectorForm struct {
	managed bool
	mode    string // system: the group's values; custom: the member's own
	items   []obj  // the layout, without values
	ids     map[string][]string
	own     formState
	group   formState
}

func field(kind, name, label string, more ...any) obj {
	f := obj{"kind": kind, "name": name, "label": label}
	for i := 0; i+1 < len(more); i += 2 {
		f[more[i].(string)] = more[i+1]
	}
	return f
}

func instanceRows(name, product, placeholder string) obj {
	return obj{"kind": "rows", "name": name, "title": "Instance", "add": "+ Add " + product + " Instance", "fields": []obj{
		field("toggle", "enabled", "Enabled"),
		field("text", "name", "Name"),
		field("text", "url", "URL", "placeholder", placeholder),
		field("text", "username", "Email"),
		field("secret", "token", "API token"),
	}}
}

func copyState(st formState) formState {
	out := formState{values: obj{}, rows: map[string][]obj{}}
	for k, v := range st.values {
		out.values[k] = v
	}
	for k, rows := range st.rows {
		for _, row := range rows {
			c := obj{}
			for f, v := range row {
				c[f] = v
			}
			out.rows[k] = append(out.rows[k], c)
		}
	}
	return out
}

func newForms() map[string]*connectorForm {
	return map[string]*connectorForm{
		"image_analysis": {
			managed: true, mode: "custom",
			items: []obj{
				field("toggle", "image_analysis_enabled", "Enabled"),
				field("text", "image_analysis_ai_platform_username", "Username"),
				field("secret", "image_analysis_ai_platform_password", "Password"),
				field("text", "image_analysis_ai_platform_usercase", "Usercase"),
				field("select", "image_analysis_model", "Model", "options", []obj{{"value": "gpt-5.4", "label": "gpt-5.4"}, {"value": "gpt-6-luna", "label": "gpt-6-luna"}}),
				field("note", "", "This AI Platform account signs in for image analysis only; the Model provider connector keeps its own."),
			},
			own: formState{values: obj{"image_analysis_enabled": true, "image_analysis_ai_platform_username": "demo",
				"image_analysis_ai_platform_password": "made-up-ai-platform-password", "image_analysis_ai_platform_usercase": "efp-demo",
				"image_analysis_model": "gpt-5.4"}},
		},
		"jira": {
			managed: true, mode: "custom",
			items: []obj{field("toggle", "jira_enabled", "Enabled"), instanceRows("jira", "Jira", "https://yourcompany.atlassian.net")},
			ids:   map[string][]string{"jira": {"name", "url"}},
			own: formState{values: obj{"jira_enabled": true}, rows: map[string][]obj{"jira": {
				{"enabled": true, "name": "main", "url": "https://jira.demo.example", "username": "demo@demo.example", "token": "made-up-jira-token"},
			}}},
		},
		"confluence": {
			managed: true, mode: "system",
			items: []obj{field("toggle", "confluence_enabled", "Enabled"), instanceRows("confluence", "Confluence", "https://yourcompany.atlassian.net/wiki")},
			ids:   map[string][]string{"confluence": {"name", "url"}},
			group: formState{values: obj{"confluence_enabled": true}, rows: map[string][]obj{"confluence": {
				{"enabled": true, "name": "wiki", "url": "https://wiki.demo.example", "username": "", "token": "made-up-confluence-token"},
			}}},
		},
		"heet": {
			managed: true, mode: "custom",
			items: []obj{field("toggle", "heet_enabled", "Enabled"), field("secret", "heet_token", "HEET token")},
			own:   formState{values: obj{"heet_enabled": true, "heet_token": "made-up-heet-token"}},
		},
		"browserstack": {
			managed: true, mode: "custom",
			items: []obj{
				field("toggle", "mobile_enabled", "Enabled"),
				field("text", "mobile_browserstack_username", "Username"),
				field("secret", "mobile_browserstack_access_key", "Access Key"),
				field("heading", "", "Advanced"),
				field("select", "mobile_default_platform", "Default platform", "options", []obj{{"value": "", "label": "Ask each time"}, {"value": "android", "label": "Android"}, {"value": "ios", "label": "iOS"}}),
				field("select", "mobile_network_mode", "Network", "options", []obj{{"value": "", "label": "Public (default)"}, {"value": "private-managed", "label": "Private: start BrowserStack Local with each session"}, {"value": "private-external", "label": "Private: a tunnel your team runs"}}),
				field("number", "mobile_idle_timeout_seconds", "Idle timeout (seconds)", "min", 30, "max", 300, "placeholder", "300"),
				field("text", "mobile_appium_version", "Appium version", "placeholder", "2.19.0"),
				field("text", "mobile_browserstack_appium_base_url", "Appium hub URL", "placeholder", "https://hub-cloud.browserstack.com/wd/hub"),
				field("text", "mobile_browserstack_api_base_url", "API URL", "placeholder", "https://api-cloud.browserstack.com"),
				field("toggle", "mobile_video", "Record a video of each session"),
				field("toggle", "mobile_interactive_debugging", "Allow interactive debugging on the BrowserStack dashboard"),
				field("heading", "", "Devices on this computer"),
				field("toggle", "mobile_local_devices", "Use phones, emulators and simulators on this computer"),
				field("text", "mobile_local_ios_team_id", "iOS signing team ID (real iPhones)", "placeholder", "ABCDE12345"),
				field("text", "mobile_local_ios_wda_bundle_id", "WebDriverAgent bundle ID (optional)"),
			},
			own: formState{values: obj{"mobile_enabled": true, "mobile_browserstack_username": "demo", "mobile_browserstack_access_key": "made-up-browserstack-key",
				"mobile_default_platform": "android", "mobile_network_mode": "", "mobile_idle_timeout_seconds": "", "mobile_appium_version": "",
				"mobile_browserstack_appium_base_url": "", "mobile_browserstack_api_base_url": "", "mobile_video": true, "mobile_interactive_debugging": true,
				"mobile_local_devices": true, "mobile_local_ios_team_id": "", "mobile_local_ios_wda_bundle_id": ""}},
		},
		"github": {
			mode: "custom",
			items: []obj{
				field("toggle", "github_enabled", "Enabled"),
				field("text", "github_base_url", "GitHub API Base URL", "placeholder", "https://api.github.com", "hint", "Leave blank to use the public GitHub API default."),
				field("secret", "github_api_token", "API Token"),
			},
			own: formState{values: obj{"github_enabled": true, "github_base_url": "", "github_api_token": "made-up-github-token"}},
		},
		"aws": {
			mode: "custom",
			items: []obj{
				field("toggle", "aws_enabled", "Enabled"),
				field("text", "aws_domain", "Domain"),
				field("text", "aws_username", "Username"),
				field("secret", "aws_password", "Password"),
				{"kind": "rows", "name": "aws_accounts", "title": "Account", "add": "+ Add AWS Account", "fields": []obj{
					field("toggle", "enabled", "Enabled"),
					field("text", "name", "Account name, e.g. cps-dev"),
					field("text", "account_id", "12-digit AWS account id"),
					field("text", "role", "IAM role, e.g. ADFS-ReadOnly"),
					field("multiselect", "regions", "Regions", "options", []obj{
						{"value": "ap-east-1", "label": "ap-east-1"}, {"value": "ap-southeast-1", "label": "ap-southeast-1"},
						{"value": "eu-west-1", "label": "eu-west-1"}, {"value": "us-east-1", "label": "us-east-1"}}),
				}},
			},
			ids: map[string][]string{"aws_accounts": {"name"}},
			// The accounts of the demo's aws-auth (mocktool).
			own: formState{values: obj{"aws_enabled": true, "aws_domain": "DEMO", "aws_username": "demo.member", "aws_password": "made-up-aws-password"},
				rows: map[string][]obj{"aws_accounts": {
					{"enabled": true, "name": "dev", "account_id": "111111111111", "role": "ADFS-ReadOnly", "regions": []string{"ap-east-1"}},
					{"enabled": true, "name": "stage", "account_id": "222222222222", "role": "ADFS-ReadOnly", "regions": []string{"ap-east-1"}},
					{"enabled": true, "name": "prod", "account_id": "333333333333", "role": "ADFS-ReadOnly", "regions": []string{"ap-east-1"}},
				}}},
		},
		"nexus": {
			mode: "custom",
			items: []obj{
				field("toggle", "nexus_enabled", "Enabled"),
				field("text", "nexus_default_instance", "Default instance", "placeholder", "Name of the instance used when a command names none"),
				field("note", "", "Applies to every instance below."),
				{"kind": "rows", "name": "nexus", "title": "Instance", "add": "+ Add Nexus Instance", "fields": []obj{
					field("toggle", "enabled", "Enabled"),
					field("text", "name", "Name"),
					field("text", "url", "URL", "placeholder", "https://nexus.example.com"),
					field("text", "username", "Username"),
					field("secret", "password", "Password"),
					field("number", "timeout", "Timeout (seconds)", "min", 1, "max", 600),
					field("select", "verify", "Verify TLS", "options", []obj{{"value": "yes", "label": "Yes"}, {"value": "no", "label": "No"}}),
				}},
			},
			ids: map[string][]string{"nexus": {"name", "url"}},
			own: formState{values: obj{"nexus_enabled": false, "nexus_default_instance": ""}, rows: map[string][]obj{}},
		},
		// As the Portal lays PostgreSQL out: a card's address is its host, and
		// the Portal tells its cards by their name alone.
		"pgsql": {
			mode: "custom",
			items: []obj{
				field("toggle", "pgsql_enabled", "Enabled"),
				field("text", "pgsql_default_instance", "Default instance", "placeholder", "Name of the instance used when a command names none"),
				{"kind": "rows", "name": "pgsql", "title": "Instance", "add": "+ Add PostgreSQL Instance", "fields": []obj{
					field("toggle", "enabled", "Enabled"),
					field("text", "name", "Name"),
					field("text", "host", "Host, e.g. orders-uat.example.com"),
					field("number", "port", "Port", "placeholder", "5432", "min", 1, "max", 65535),
					field("text", "database", "Database"),
					field("text", "username", "Username (read-only role)"),
					field("secret", "password", "Password"),
				}},
			},
			ids: map[string][]string{"pgsql": {"name"}},
			own: formState{values: obj{"pgsql_enabled": true, "pgsql_default_instance": ""}, rows: map[string][]obj{"pgsql": {
				{"enabled": true, "name": "orders", "host": "orders.demo.example", "port": "5432", "database": "orders", "username": "reader"},
			}}},
		},
	}
}

func (f *connectorForm) current() formState {
	if f.managed && f.mode == "system" {
		return f.group
	}
	return f.own
}

func (f *connectorForm) editable() bool { return !f.managed || f.mode == "custom" }

func secretField(fields []obj, name string) bool {
	for _, fl := range fields {
		if fl["name"] == name {
			return fl["kind"] == "secret"
		}
	}
	return false
}

// isSet says whether a credential is stored.
func isSet(v any) bool {
	text, _ := v.(string)
	return strings.TrimSpace(text) != ""
}

// blankSecret says whether a sent value is a credential left alone: shown
// empty, and sent back so.
func blankSecret(fl obj, v any) bool {
	text, isText := v.(string)
	return fl["kind"] == "secret" && isText && strings.TrimSpace(text) == ""
}

func (s *Server) describeForm(id string, f *connectorForm) obj {
	st, own := f.current(), f.editable()
	items := []obj{}
	for _, item := range f.items {
		out := obj{}
		for k, v := range item {
			out[k] = v
		}
		switch item["kind"] {
		case "rows":
			fields := item["fields"].([]obj)
			rows := []obj{}
			for _, row := range st.rows[item["name"].(string)] {
				key, values, set := obj{}, obj{}, obj{}
				for _, id := range f.ids[item["name"].(string)] {
					key[id] = row[id]
				}
				for _, fl := range fields {
					name := fl["name"].(string)
					v, ok := row[name]
					if fl["kind"] == "secret" {
						set[name] = isSet(v)
					}
					if !ok || fl["kind"] == "secret" {
						v = ""
						if fl["kind"] == "toggle" {
							v = false
						}
					}
					values[name] = v
				}
				rows = append(rows, obj{"key": key, "values": values, "set": set})
			}
			out["rows"] = rows
		case "note", "heading":
			delete(out, "name")
		default:
			v := st.values[item["name"].(string)]
			if item["kind"] == "secret" {
				out["set"] = isSet(v)
				v = ""
			}
			if v == nil {
				v = ""
				if item["kind"] == "toggle" {
					v = false
				}
			}
			out["value"] = v
		}
		items = append(items, out)
	}
	title := id
	for _, c := range s.connectors {
		if c["id"] == id {
			title, _ = c["title"].(string)
		}
	}
	mode := f.mode
	if !f.managed {
		mode = "custom"
	}
	return obj{"id": id, "title": title, "about": "", "mode": mode, "managed": f.managed, "editable": own,
		"group": "Demo team", "defaults": f.managed && len(f.group.values) > 0, "items": items}
}

// form finds a connector's form for a member's request, or answers for it.
func (s *Server) form(w http.ResponseWriter, r *http.Request) (string, *connectorForm, bool) {
	if !s.member(w, r) {
		return "", nil, false
	}
	id := r.PathValue("id")
	s.mu.Lock()
	if s.forms == nil {
		s.forms = newForms()
	}
	f := s.forms[id]
	s.mu.Unlock()
	if f == nil {
		refuse(w, http.StatusNotFound, "Unknown connector type")
		return "", nil, false
	}
	return id, f, true
}

func (s *Server) connectorForm(w http.ResponseWriter, r *http.Request) {
	id, f, ok := s.form(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, s.describeForm(id, f))
}

func (s *Server) saveConnector(w http.ResponseWriter, r *http.Request) {
	id, f, ok := s.form(w, r)
	if !ok {
		return
	}
	var body struct {
		Values obj      `json:"values"`
		Clear  []string `json:"clear"`
		Rows   map[string][]struct {
			Key    obj      `json:"key"`
			Values obj      `json:"values"`
			Clear  []string `json:"clear"`
		} `json:"rows"`
	}
	data, _ := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	if json.Unmarshal(data, &body) != nil {
		refuse(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !f.editable() {
		refuse(w, http.StatusConflict, "This connector follows your group's Default connectors. Choose Customize to edit it.")
		return
	}
	kinds := map[string][]obj{}
	fields := map[string]obj{}
	for _, item := range f.items {
		switch item["kind"] {
		case "rows":
			kinds[item["name"].(string)] = item["fields"].([]obj)
		case "note", "heading":
		default:
			fields[item["name"].(string)] = item
		}
	}
	// cleared checks what clear names: credentials of the form or card, not also given.
	cleared := func(names []string, layout []obj, values obj, what string) (map[string]bool, bool) {
		out := map[string]bool{}
		for _, name := range names {
			var fl obj
			for _, one := range layout {
				if one["name"] == name {
					fl = one
				}
			}
			if fl == nil || fl["kind"] != "secret" {
				refuse(w, http.StatusBadRequest, name+" is not a credential of "+what)
				return nil, false
			}
			if v, given := values[name]; given && !blankSecret(fl, v) {
				refuse(w, http.StatusBadRequest, name+" is both given and cleared")
				return nil, false
			}
			out[name] = true
		}
		return out, true
	}
	layout := []obj{}
	for _, fl := range fields {
		layout = append(layout, fl)
	}
	wiped, ok := cleared(body.Clear, layout, body.Values, id)
	if !ok {
		return
	}
	next := copyState(f.own)
	for name, v := range body.Values {
		if fields[name] == nil {
			refuse(w, http.StatusBadRequest, name+" is not a field of "+id)
			return
		}
		if !blankSecret(fields[name], v) {
			next.values[name] = v
		}
	}
	for name := range wiped {
		next.values[name] = ""
	}
	for name, cards := range body.Rows {
		layout, known := kinds[name]
		if !known {
			refuse(w, http.StatusBadRequest, name+" is not a list of "+id)
			return
		}
		rows := []obj{}
		for i, card := range cards {
			gone, ok := cleared(card.Clear, layout, card.Values, name)
			if !ok {
				return
			}
			row := obj{}
			for k, v := range card.Values {
				row[k] = v
			}
			for _, fl := range layout {
				if n := fl["name"].(string); blankSecret(fl, row[n]) {
					delete(row, n) // left alone: kept below
				}
			}
			// A credential the app did not send is kept from the stored card its key names.
			for _, old := range f.own.rows[name] {
				same := len(card.Key) > 0
				for k, v := range card.Key {
					same = same && old[k] == v
				}
				if !same {
					continue
				}
				for _, fl := range layout {
					if _, sent := row[fl["name"].(string)]; !sent && fl["kind"] == "secret" {
						row[fl["name"].(string)] = old[fl["name"].(string)]
					}
				}
			}
			for n := range gone {
				row[n] = ""
			}
			if n, _ := row["name"].(string); strings.TrimSpace(n) == "" {
				refuse(w, http.StatusUnprocessableEntity, fmt.Sprintf("%s instance %d needs a name.", strings.ToUpper(id[:1])+id[1:], i+1))
				return
			}
			rows = append(rows, row)
		}
		next.rows[name] = rows
	}
	f.own = next
	s.connectorChanged(id, f)
	writeJSON(w, obj{"level": "success", "message": "Saved.", "connector": s.describeForm(id, f)})
}

func (s *Server) connectorMode(w http.ResponseWriter, r *http.Request) {
	id, f, ok := s.form(w, r)
	if !ok {
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body) != nil || (body.Mode != "system" && body.Mode != "custom") {
		refuse(w, http.StatusBadRequest, "mode must be system or custom")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !f.managed {
		refuse(w, http.StatusConflict, "This connector has no system default")
		return
	}
	message := "Nothing changed."
	if body.Mode != f.mode {
		if body.Mode == "custom" && len(f.own.values) == 0 {
			f.own = copyState(f.group) // starting from the group's default
		}
		f.mode = body.Mode
		message = "Done."
	}
	s.connectorChanged(id, f)
	writeJSON(w, obj{"level": "success", "message": message, "connector": s.describeForm(id, f)})
}

// connectorChanged puts a change in the profile, as the Portal's next profile has it.
func (s *Server) connectorChanged(id string, f *connectorForm) {
	st := f.current()
	// The form's own switch is its first, whatever the Portal calls it
	// (BrowserStack's is mobile_enabled); a credential of the form, an
	// instance with an address or an AWS account is what sets it up.
	on, switched, credential := false, false, false
	for _, item := range f.items {
		name, _ := item["name"].(string)
		switch {
		case item["kind"] == "toggle" && strings.HasSuffix(name, "_enabled") && !switched:
			on, _ = st.values[name].(bool)
			switched = true
		case item["kind"] == "secret":
			credential = credential || isSet(st.values[name])
		}
	}
	hosts := []string{}
	for _, row := range st.rows[id] {
		if u, _ := row["url"].(string); u != "" {
			hosts = append(hosts, strings.TrimRight(u, "/"))
		}
	}
	configured := on && (len(hosts) > 0 || credential || len(st.rows["aws_accounts"]) > 0)
	source := "member"
	if f.managed && f.mode == "system" {
		source = "group"
	}
	for _, c := range s.connectors {
		if c["id"] != id {
			continue
		}
		c["configured"], c["source"] = configured, source
		if len(hosts) > 0 {
			c["hosts"] = hosts
		}
		if _, cards := st.rows[id]; cards && configured {
			c["config"], c["secrets"] = toolInstances(id, st.rows[id])
		}
	}
}

// toolInstances is the tools' section for a connector's cards, as the Portal
// hands it over: switched-off cards and cards without an address left out,
// each credential named in the file and given in a variable of its own.
func toolInstances(id string, rows []obj) (obj, obj) {
	instances, secrets := []obj{}, obj{}
	for _, row := range rows {
		address, _ := row["url"].(string)
		if row["enabled"] == false || strings.TrimSpace(address) == "" {
			continue
		}
		name, _ := row["name"].(string)
		inst := obj{"name": strings.TrimSpace(name), "base_url": strings.TrimRight(strings.TrimSpace(address), "/"), "rest_path": "/rest/api/2"}
		for _, field := range []string{"token", "password"} {
			if value, _ := row[field].(string); value != "" {
				ref := fmt.Sprintf("EFPD_S%d", len(secrets)+1)
				secrets[ref] = value
				user, _ := row["username"].(string)
				inst["auth"] = obj{"type": field, "username": user, field: "${" + ref + "}"}
				break
			}
		}
		instances = append(instances, inst)
	}
	section := obj{"instances": instances}
	if len(instances) > 0 {
		section["default_instance"] = instances[0]["name"]
	}
	return obj{"version": 1, id: section}, secrets
}
