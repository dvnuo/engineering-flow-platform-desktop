package hosttools

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Member is who the Portal says is signed in: the person every assistant on
// this computer works for.
type Member struct {
	Name     string // what they are called
	Username string // their account name in the company's systems
	// GitHubLogin is their login on GitHub, where the Portal says it: it is
	// not the username where the company's logins carry a suffix.
	GitHubLogin string
}

// maxMemberField is how much of one of the member's names an assistant is told.
const maxMemberField = 128

var (
	// A GitHub login ends up in commands such as gh search prs --author, so
	// what is not shaped like one is left out.
	githubLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	// A username that can stand inside a query's quotes as it is.
	plainUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]*$`)
)

// Member is the member signed in to the Portal, as the Portal last said;
// the zero Member while nobody is signed in.
func (m *Manager) Member() Member {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sess.Token == "" || m.profile == nil {
		return Member{}
	}
	u := m.profile.User
	who := Member{Name: oneLine(u.Name), Username: oneLine(u.Username), GitHubLogin: oneLine(u.GitHubLogin)}
	if !githubLogin.MatchString(who.GitHubLogin) {
		who.GitHubLogin = ""
	}
	return who
}

// oneLine is a name as an assistant is told it: on one line, without what
// would end the line it stands on or begin a command, and not without end.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), r == '`':
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxMemberField {
		s = strings.TrimSpace(string(r[:maxMemberField]))
	}
	return s
}

// MemberNote is what an assistant is told about the member it works for; ""
// when the Portal named nobody. It follows the tools in the note OpenCode
// reads again on every turn (WriteCommands), so it comes with the sign-in
// and goes with it.
//
// The tools sign in with what the member's connectors hold, and that is
// often an account a group shares. Without the member's own name before it,
// a model takes "my tickets" for that account's: it asks Jira for
// currentUser(). The EFP Portal tells its own assistants the same with
// every chat (portal_user, the runtime's "Session user" block), and the
// rules here are those.
func MemberNote(who Member) string {
	if who.Name == "" && who.Username == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("# The member\n\nYou work for the member who is signed in to Spark:\n\n")
	if who.Name != "" {
		fmt.Fprintf(&b, "- name: %s\n", who.Name)
	}
	if who.Username != "" {
		fmt.Fprintf(&b, "- username: %s\n", who.Username)
	}
	if who.GitHubLogin != "" {
		fmt.Fprintf(&b, "- GitHub login: %s\n", who.GitHubLogin)
	}
	if who.Username == "" {
		b.WriteString("\nSpark was not told their account name in the company's systems: when a search needs it, ask them.\n")
		return b.String()
	}
	// The member's own names in the examples where they can stand as they
	// are: a smaller model copies an example more surely than it fills one in.
	username, login := "<username>", "<GitHub login>"
	if plainUsername.MatchString(who.Username) {
		username = who.Username
	}
	switch {
	case who.GitHubLogin != "":
		login = who.GitHubLogin
	case githubLogin.MatchString(who.Username):
		login = who.Username
	}
	b.WriteString("\nThe username is the account name they sign in to the company's systems with, in many companies their staff number: Jira, Confluence and the like know them by it.\n\n")
	b.WriteString("- A tool of Spark's signs in with what the member's connector holds, which may be an account a group shares and not the member's own. ")
	b.WriteString("`jira myself`, `confluence myself`, `currentUser()` in JQL and CQL, GitHub's `@me` and `gh api user` then say whose that credential is, not who the member is.\n")
	b.WriteString("- When the member says \"my\", \"mine\", \"me\" or \"assigned to me\" (my tickets, my pages, my pull requests, my branches), ")
	fmt.Fprintf(&b, "search for the member above, by their username, and not for the current user: JQL `assignee = \"%s\"`, CQL `creator = \"%s\"`, `gh search prs --author %s`. ", username, username, login)
	if who.GitHubLogin == "" {
		b.WriteString("No GitHub login was given for them: on GitHub try the username, and when GitHub does not know it, ask them for their login. ")
	}
	b.WriteString("Where a system wants an account id, look the member up by username or name first.\n")
	b.WriteString("- Search by the username first, whoever the credential belongs to. Only when that search finds no such person, ask the member which account is meant, and do not fall back to the credential's own account without saying so.\n")
	return b.String()
}
