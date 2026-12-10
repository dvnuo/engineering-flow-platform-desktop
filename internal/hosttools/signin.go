package hosttools

// Sign-ins to AWS, one at a time, and none that would lock the member out.
// `aws-auth login` signs in to the company's directory with the username and
// password of the AWS connector, and writes what AWS gives it to one
// credentials file and one config file (tools\aws). Two at once would write
// the same files. And a sign-in the directory rejects is one more failed
// logon each time it is tried, of which enough lock the member's account
// there: several conversations that each try it, or one model that tries
// again and again, get that far. So a sign-in an assistant asks for holds the
// turn that Spark's own test of an account holds (signInTurn, cardtest.go),
// and after one that aws-auth says was rejected the next ones are not run
// (signIns) until the member has changed the connector's settings, a test of
// the account has passed, or half an hour has gone by. An assistant asks for
// a sign-in with aws-auth login, and the main assistant also with a test of
// an account's card (efp connector test), which is the same to all of this;
// the Test the member presses is always run.
//
// aws-auth cannot say why a sign-in was rejected: whatever makes the program
// it signs in with end badly is auth_failed, a wrong password as much as a
// role the account does not have or a directory that could not be reached.
// Spark takes every auth_failed for the password, which errs on the side of
// fewer sign-ins; what aws-auth does tell apart (it could not run that
// program, it has no settings, it was stopped) is held against nobody.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// signInRejectedFor is how long a rejected sign-in keeps the next ones from
// being run, counted from the last rejection. It is three times what an app
// waits between two sign-ins (loginEvery, apps/aws.go): an app's last sign-in
// may well have passed, this one did not, and nothing but this wait stands
// between a model that keeps asking and the directory's count of failed
// logons. Half an hour is also what Windows proposes for a directory to
// forget failed logons after, so the next try meets a count that has started
// again. How the member's directory is set is not Spark's to know.
const signInRejectedFor = 30 * time.Minute

// signInsRejectedAtMost is how many accounts may be rejected one after the
// other, with none signed in to in between, before no account is signed in
// to. One rejected account leaves the others free, since the trouble may be
// that account's own; a second in a row is taken for the password, which is
// the same for every account, so the failed logons do not grow with the
// number of accounts the member has.
const signInsRejectedAtMost = 2

// everyAccount stands where an account is named for the one a login --all
// was rejected at, when its answer names none.
const everyAccount = "*"

// rejectedCode is the one answer of aws-auth that Spark takes for a sign-in
// the directory rejected: the program it signs in with ended badly.
const rejectedCode = "auth_failed"

// signIn is what a call of aws-auth login asks for.
type signIn struct {
	account string // the account --account names, in lower case; "" is the settings' default account
	all     bool   // --all: every account of the settings
	// format is the --format the call names when aws-auth does not know it:
	// aws-auth signs in first and fails on the format afterwards, with an
	// answer that says nothing of the sign-in, so such a call is not run.
	format string
	// test: Spark itself asks, for an assistant's test of the account's card
	// (efp connector test), which is aws-auth login too.
	test bool
}

// awsAuthSwitches are the options of aws-auth itself that take no value, and
// awsAuthValued the options of aws-auth and of its login that take the next
// argument as their value.
var (
	awsAuthSwitches = map[string]bool{"--json": true, "--verbose": true, "--dry-run": true}
	awsAuthValued   = map[string]bool{"--config": true, "--format": true, "--account": true, "--role": true, "--profile": true, "--region": true}
)

// signInAsked says whether a call of a tool signs in to AWS, and to what.
// Only aws-auth login does: auth login stores a password and signs in to
// nothing, and neither does a dry run or a question about login. The
// arguments are read the way aws-auth reads them, so that no way of writing
// a login goes round the turn. Where the two could differ, a call is taken
// for a sign-in: it then waits for a turn it did not need.
func signInAsked(tool string, args []string) (signIn, bool) {
	if tool != awsAuthTool {
		return signIn{}, false
	}
	// The command is the first argument that is neither an option nor an
	// option's value. Before it aws-auth knows only its own options, and takes
	// the argument after any other that is written without "=" for that
	// option's value: `--verify status login` is a login. "--" ends the search.
	at := -1
	for i := 0; i < len(args) && at < 0; i++ {
		switch arg := args[i]; {
		case arg == "--":
			return signIn{}, false
		case arg == "":
		case !strings.HasPrefix(arg, "-"):
			at = i
		case !strings.Contains(arg, "=") && !awsAuthSwitches[arg] && (strings.HasPrefix(arg, "--") || len(arg) == 2):
			i++
		}
	}
	if at < 0 || !strings.EqualFold(args[at], "login") {
		return signIn{}, false
	}
	// The options of a login are read wherever they stand, up to "--", and
	// the last of each is the one that counts.
	var asked signIn
	dry, help, inJSON, format := false, false, false, ""
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		arg := args[i]
		if i == at || !strings.HasPrefix(arg, "-") {
			continue
		}
		name, value, inline := strings.Cut(arg, "=")
		set := !inline
		if inline {
			set, _ = strconv.ParseBool(value)
		}
		switch {
		case awsAuthValued[name]:
			if !inline && i+1 < len(args) {
				i++
				value = args[i]
			}
			switch name {
			case "--account":
				asked.account = strings.ToLower(strings.Join(strings.Fields(value), " "))
			case "--format":
				format = value
			}
		case name == "--all":
			asked.all = set
		case name == "--json":
			inJSON = set
		case name == "--dry-run":
			dry = set
		case name == "--help" || name == "-h":
			help = set
		}
	}
	if dry || help {
		return signIn{}, false
	}
	// aws-auth prints its answer as a table, as JSON or as YAML, and --json
	// comes before --format.
	if known := map[string]bool{"": true, "table": true, "json": true, "yaml": true}; !inJSON && !known[strings.ToLower(format)] {
		asked.format = format
	}
	return asked, true
}

// unknownFormat says why a login that names a form aws-auth does not know
// is not run, in words for the assistant's model.
func (asked signIn) unknownFormat() string {
	return "aws-auth login was not run: aws-auth does not know --format " + strconv.Quote(clipText(asked.format, 40)) +
		" (it knows table, json and yaml), and it would have signed in first and failed on the format afterwards, " +
		"so that Spark could not have read how the sign-in went. Nothing was changed. Run it again with --json"
}

// awaitSignIn waits for the turn of the sign-ins to AWS: for as long as the
// call itself may take, and no longer than the command that asked is there
// to hear of it. It says why the turn did not come, with the exit code that
// goes with that, or "" when the caller now holds the turn and gives it back.
func (r *Runner) awaitSignIn(ctx context.Context, req string) (int, string) {
	deadline := time.NewTimer(r.timeout())
	defer deadline.Stop()
	look := time.NewTicker(r.poll())
	defer look.Stop()
	waiting := pulse{path: filepath.Join(req, "alive")}
	for {
		select {
		case signInTurn <- struct{}{}:
			return 0, ""
		case <-ctx.Done():
			return ExitCancelled, "stopped: the agent was disconnected from Spark"
		case <-deadline.C:
			return ExitRefused, fmt.Sprintf("aws-auth login was not run: another sign-in to AWS was still running after %s, and two at once would write the same files. "+
				"Nothing was changed. Try again when it has ended; `efp aws-auth status` says which accounts are signed in", r.timeout())
		case <-look.C:
			if _, err := os.Stat(filepath.Join(req, "cancel")); err == nil {
				return ExitCancelled, "stopped: the command was interrupted"
			}
			if waiting.quietFor() > r.silence() {
				return ExitCancelled, "stopped: the command that asked for it is gone"
			}
		}
	}
}

// signIns is what Spark knows of the sign-ins made with the AWS connector's
// settings as they are: the accounts aws-auth said were rejected, and when
// one was last signed in to.
type signIns struct {
	// config and secrets are the settings all of it was learnt under: the
	// Manager starts afresh when either has changed (signInsLocked).
	config  string
	secrets map[string]string
	// accounts are the settings' accounts that are switched on, in their
	// order, and fallback the default account as the settings name it: what
	// aws-auth goes by to find the account a call means (named).
	accounts []awsAccount
	fallback string

	mu       sync.Mutex
	rejected map[string]rejection // by account, as named gives it
	last     time.Time            // the latest rejection: every one lapses signInRejectedFor after it
	took     time.Time            // when an account was last signed in to: the password was right then
}

// awsAccount is one account of the AWS connector's settings, by the three
// names aws-auth takes for it.
type awsAccount struct{ name, number, profile string }

// kept is the one name an account is kept under here: its own in lower case,
// or its number when it has none.
func (a awsAccount) kept() string {
	if a.name != "" {
		return strings.ToLower(a.name)
	}
	return a.number
}

// rejection is a sign-in that aws-auth said was rejected.
type rejection struct {
	at   time.Time
	said string // aws-auth's own reason
}

// signInsLocked is what is known of the sign-ins made with the AWS
// connector's settings as they are now. What was learnt under other settings
// went with them: a password the member has changed since is tried again.
func (m *Manager) signInsLocked(c Connector) *signIns {
	if s := m.signIns; s == nil || s.config != string(c.Config) || !maps.Equal(s.secrets, c.Secrets) {
		m.signIns = signInsUnder(c)
	}
	return m.signIns
}

// signInsUnder is what is known of the sign-ins made with these settings of
// the AWS connector before any was made: the accounts they name.
func signInsUnder(c Connector) *signIns {
	s := &signIns{config: string(c.Config), secrets: c.Secrets}
	var settings struct {
		AWS struct {
			DefaultAccount string `json:"default_account"`
			Accounts       []struct {
				Name      string `json:"name"`
				AccountID string `json:"account_id"`
				Profile   string `json:"profile"`
				Enabled   *bool  `json:"enabled"`
			} `json:"accounts"`
		} `json:"aws"`
	}
	_ = json.Unmarshal(c.Config, &settings)
	s.fallback = strings.TrimSpace(settings.AWS.DefaultAccount)
	for _, a := range settings.AWS.Accounts {
		account := awsAccount{name: strings.TrimSpace(a.Name), number: strings.TrimSpace(a.AccountID), profile: strings.TrimSpace(a.Profile)}
		if (a.Enabled != nil && !*a.Enabled) || (account.name == "" && account.number == "") {
			continue
		}
		// An account with no profile of its own has one of its name, or else
		// of its number.
		if account.profile == "" {
			account.profile = account.kept()
		}
		s.accounts = append(s.accounts, account)
	}
	return s
}

// named is the account a sign-in goes to, by the one name it is kept under
// here, however the call names it. aws-auth takes an account by its name,
// its number or its profile, the name and the profile in any case, and when
// none is named the settings' default account or else their only one (tools:
// internal/awsauth/commands/accounts.go). So an account that is tried under
// two of its names is one account, and a test of its card ends what stands
// against it under any of them. An account the settings do not have keeps
// the name it was asked for by.
func (s *signIns) named(asked string) string {
	find := func(name string) (string, bool) {
		for _, a := range s.accounts {
			if strings.EqualFold(a.name, name) || a.number == name || strings.EqualFold(a.profile, name) {
				return a.kept(), true
			}
		}
		return name, false
	}
	switch {
	case asked != "":
		name, _ := find(asked)
		return name
	case s.fallback != "":
		if name, ok := find(s.fallback); ok {
			return name
		}
	case len(s.accounts) == 1:
		return s.accounts[0].kept()
	}
	return ""
}

// lapseLocked forgets the rejections once the wait after the last one is over.
func (s *signIns) lapseLocked(now time.Time) {
	if len(s.rejected) > 0 && now.Sub(s.last) >= signInRejectedFor {
		s.rejected = nil
	}
}

// refusal says why a sign-in an assistant asks for is not run, in words for
// its model, or "" when it is run. It is not run to an account that stands
// rejected; to every account while one of them does; and to any account once
// as many as signInsRejectedAtMost were rejected with none signed in to in
// between.
func (s *signIns) refusal(asked signIn, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lapseLocked(now)
	asked.account = s.named(asked.account)
	standing := slices.SortedFunc(maps.Keys(s.rejected), func(a, b string) int {
		if order := s.rejected[a].at.Compare(s.rejected[b].at); order != 0 {
			return order
		}
		return strings.Compare(a, b)
	})
	// Only the rejections that no sign-in has followed speak of the password.
	var inARow []string
	for _, account := range standing {
		if s.rejected[account].at.After(s.took) {
			inARow = append(inARow, account)
		}
	}
	_, stands := s.rejected[asked.account]
	var because []string // the rejected accounts that stand in the way, the latest last
	password := len(inARow) >= signInsRejectedAtMost
	switch {
	case password:
		because = inARow
	case asked.all:
		because = standing
	case stands:
		because = []string{asked.account}
	}
	if len(because) == 0 {
		return ""
	}

	latest := s.rejected[because[len(because)-1]]
	when := "at " + latest.at.Format("15:04") + ", " + ago(now.Sub(latest.at))
	if latest.said != "" {
		when += " (aws-auth said: " + latest.said + ")"
	}
	what, stopped, again := "the sign-in to "+accountNamed(because[0])+" was rejected "+when, "signing in to that account", "the account's Test has passed"
	if len(because) > 1 {
		names := make([]string, len(because))
		for i, account := range because {
			names[i] = accountNamed(account)
		}
		what = "the sign-ins to " + strings.Join(names, " and ") + " were rejected, the last " + when
		stopped, again = "signing in to those accounts", "their Tests have passed"
	}
	why, others := "aws-auth login was not run: "+what, ""
	if asked.test {
		why = "Spark did not run the test, which signs in to the account: " + what
	}
	switch {
	case password:
		why += ". Rejected one after the other is how a wrong, expired or locked password shows, and the password is the same for every account"
		stopped, again = "signing in to any AWS account", "a Test there has passed"
	case asked.all:
		why = "aws-auth login --all was not run: it signs in to every account, and " + what
		others = "An account that was not rejected is still signed in to by its name (--account), one at a time. "
		// A login --all that was rejected at an account aws-auth did not name
		// stands alone here: a sign-in since has ended it (learn), and a
		// rejection since is the case above.
		if because[0] == everyAccount {
			stopped, again = "running login --all", "a Test of any account has passed"
			others = "An account is still signed in to by its name (--account), one at a time. "
		}
	}
	return why + ". Spark has stopped " + stopped + ", so that more failed sign-ins do not lock the member's directory account. Nothing was changed. " +
		"Do not try again: tell the member to check the AWS connector in Spark, under Connectors (its username and password; each account's card has a Test, which is the member's to press). " +
		"Spark signs in again once the member has changed the connector's settings or " + again +
		", and otherwise not before " + s.last.Add(signInRejectedFor).Format("15:04") + ". " + others +
		"`efp aws-auth status` says which accounts are still signed in"
}

// accountNamed is an account as a refusal names it.
func accountNamed(account string) string {
	switch account {
	case "":
		return "the default AWS account"
	case everyAccount:
		return "the first account that login --all tried"
	}
	return "AWS account " + strconv.Quote(clipText(account, 80))
}

// ago is how long ago something was, to the minute.
func ago(d time.Duration) string {
	switch minutes := int(d.Round(time.Minute) / time.Minute); {
	case minutes < 1:
		return "a moment ago"
	case minutes == 1:
		return "a minute ago"
	default:
		return fmt.Sprintf("%d minutes ago", minutes)
	}
}

// signInEnd is how a login ended, as aws-auth said it.
type signInEnd struct {
	took     []string          // the accounts that were signed in to
	rejected map[string]string // the accounts whose sign-in was rejected, each with aws-auth's reason
}

// learn takes note of how a login ended.
func (s *signIns) learn(end signInEnd, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lapseLocked(now)
	for account, said := range end.rejected {
		if s.rejected == nil {
			s.rejected = map[string]rejection{}
		}
		s.rejected[s.named(account)], s.last = rejection{at: now, said: said}, now
	}
	for _, account := range end.took {
		// The password was right for this account, so it is right: a login
		// --all that was rejected at an account aws-auth did not name is run
		// again too.
		delete(s.rejected, s.named(account))
		delete(s.rejected, everyAccount)
		s.took = now
	}
}

// loginAnswer is what aws-auth prints at the end of a login: how one
// account's sign-in went or, with --all, every account's under results.
type loginAnswer struct {
	OK   bool `json:"ok"`
	Data struct {
		Account       string `json:"account"`
		Authenticated bool   `json:"authenticated"`
		Results       []struct {
			Account       string      `json:"account"`
			Authenticated bool        `json:"authenticated"`
			Error         *loginError `json:"error"`
		} `json:"results"`
	} `json:"data"`
	Error *loginError `json:"error"`
}

type loginError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// readLogin reads aws-auth's answer in the three forms it prints one: a line
// (ok=false code=... message=...), which is what it prints when no form is
// asked for; YAML; and JSON, which alone says how each account of --all went.
func readLogin(printed string) (loginAnswer, bool) {
	var answer loginAnswer
	text := strings.TrimSpace(printed)
	switch {
	case strings.HasPrefix(text, "ok=true"), strings.HasPrefix(text, "ok: true"):
		// These two forms do not say more of a sign-in that was made; a dry
		// run, which they would say the same of, is not read (signInAsked).
		answer.OK, answer.Data.Authenticated = true, true
	case strings.HasPrefix(text, "ok=false code="):
		code, message, _ := strings.Cut(strings.TrimPrefix(text, "ok=false code="), " message=")
		answer.Error = &loginError{Code: code, Message: message}
	case strings.HasPrefix(text, "ok: false"):
		// The error of the whole call stands at the left edge; with --all
		// each account's own stands further in.
		answer.Error = &loginError{}
		_, own, _ := strings.Cut(text, "\nerror:\n")
		for _, line := range strings.Split(own, "\n") {
			if !strings.HasPrefix(line, " ") {
				break
			}
			switch key, value, _ := strings.Cut(strings.TrimSpace(line), ": "); key {
			case "code":
				answer.Error.Code = value
			case "message":
				answer.Error.Message = strings.Trim(value, `'"`)
			}
		}
	default:
		start := strings.Index(text, "{")
		if start < 0 || json.NewDecoder(strings.NewReader(text[start:])).Decode(&answer) != nil {
			return loginAnswer{}, false
		}
	}
	return answer, answer.OK || answer.Error != nil
}

// readSignIn reads how a login ended from what aws-auth printed. A sign-in
// counts as rejected when aws-auth says auth_failed of it, and for nothing
// else. With --all, aws-auth stops at the first account that is rejected
// while none has been signed in to; once one has, the password is known to
// be right and a rejection is that account's own, which is held against no
// one. An answer that cannot be read says nothing.
func readSignIn(asked signIn, printed string) signInEnd {
	var end signInEnd
	answer, ok := readLogin(printed)
	if !ok {
		return end
	}
	reject := func(account string, e *loginError) {
		if end.rejected == nil {
			end.rejected = map[string]string{}
		}
		end.rejected[account] = clipText(lastLine(e.Message), 200)
	}
	if !asked.all {
		switch {
		case answer.OK && answer.Data.Authenticated:
			end.took = []string{asked.account}
			// An account asked for by its number, or as the default, has a name too.
			if named := strings.ToLower(strings.TrimSpace(answer.Data.Account)); named != "" && named != asked.account {
				end.took = append(end.took, named)
			}
		case answer.Error != nil && answer.Error.Code == rejectedCode:
			reject(asked.account, answer.Error)
		}
		return end
	}
	for _, r := range answer.Data.Results {
		if r.Authenticated {
			end.took = append(end.took, strings.ToLower(strings.TrimSpace(r.Account)))
		}
	}
	if answer.OK || len(end.took) > 0 {
		return end
	}
	for _, r := range answer.Data.Results {
		if r.Error != nil && r.Error.Code == rejectedCode {
			reject(strings.ToLower(strings.TrimSpace(r.Account)), r.Error)
		}
	}
	// An answer that names no account says only that the whole call was rejected.
	if len(answer.Data.Results) == 0 && answer.Error != nil && answer.Error.Code == rejectedCode {
		reject(everyAccount, answer.Error)
	}
	return end
}

// printedTo is the start of what a tool wrote to a file: more than an answer
// of aws-auth takes.
func printedTo(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	return string(data)
}
