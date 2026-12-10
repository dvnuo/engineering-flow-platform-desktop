package hosttools

import (
	"encoding/json"
	"regexp"
)

// Profile is what the Portal tells a signed-in desktop: the member's
// connectors as the tools want them configured, and where to fetch the tools.
type Profile struct {
	// User is the member: what they are called, their account name in the
	// company's systems, and their login on GitHub where the Portal says it
	// (a Portal that does not sends none). Assistants are told (MemberNote).
	User struct {
		Username    string `json:"username"`
		Name        string `json:"name"`
		GitHubLogin string `json:"github_login"`
	} `json:"user"`
	// SettingsURL is the Portal page where the member sets connectors up.
	SettingsURL string      `json:"settings_url"`
	Connectors  []Connector `json:"connectors"`
	Tools       []Tool      `json:"tools"`
	// Certificates is the list of certificate authorities the tools are to
	// trust (certs.go); a Portal that has none, or is from before it had one,
	// sends none.
	Certificates *Download `json:"certificates"`
	// AssistantTypes are the presets an agent can be started from; a Portal
	// from before the app knew of them sends none.
	AssistantTypes []AssistantType `json:"assistant_types"`
}

// Connector is one system the member's tools can reach.
type Connector struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	About string `json:"about"`
	// Configured says the Portal holds everything the tools need. Source says
	// whose settings they are: the member's own, their group's or the platform's.
	Configured bool     `json:"configured"`
	Source     string   `json:"source"`
	Tools      []string `json:"tools"`
	Hosts      []string `json:"hosts"` // the addresses it talks to, for the proxy choice
	// Config is the tools' configuration file for this connector. Where a
	// credential belongs it says ${NAME}, and Secrets holds the value: the
	// file on disk never contains one.
	Config  json.RawMessage   `json:"config"`
	Secrets map[string]string `json:"secrets"`
}

// secretName is what a credential's variable may be called. The prefix keeps
// the Portal from setting any variable that means something to Windows or to
// a tool, such as PATH.
var secretName = regexp.MustCompile(`^EFPD_[A-Z0-9_]{1,56}$`)
