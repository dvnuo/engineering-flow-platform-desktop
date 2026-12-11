package hosttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
)

// A connector's settings are tried on this computer the way the assistant
// reaches it: the connector's own tool, with the settings Spark last heard
// from the Portal, asked to sign in. A connector with several instances (or
// AWS accounts) lays each one out as a card in its settings and is tried card
// by card; one that is a single sign-in is tried as a whole. The Portal's
// Connectors page tests from the Portal's network instead; this one says
// whether the member's own computer gets through.

// connectorTest is how one connector is tried.
type connectorTest struct {
	tool string // the tool that is asked
	// rows names the cards of the connector's form that are tried one at a
	// time, each by its name; "" for a connector that is one sign-in.
	rows string
	// args are the tool's arguments for the card of that name ("" for a
	// connector tried as a whole).
	args func(name string) []string
	// limit is how long the tool may take; 0 is cardTestTime.
	limit time.Duration
	// signsIn: the test leaves a sign-in behind, in files the tool's other
	// runs of the test would write too, so its tests run one at a time.
	signsIn bool
}

// signInTurn is held by the one sign-in that runs at a time: a test that
// signs in, or an assistant's aws-auth login (signin.go).
var signInTurn = make(chan struct{}, 1)

// TestWhole is what ConnectorStatus.Test says of a connector that is tried
// as a whole.
const TestWhole = "whole"

// instanceTest is the test of the tools that name instances: `auth test`
// signs in to the one --instance names.
func instanceTest(tool string) connectorTest {
	return connectorTest{tool: tool, rows: tool, args: func(name string) []string {
		// The name goes with its flag in one argument, so a name that starts
		// with a dash is still a name.
		return []string{"--instance=" + name, "--json", "auth", "test"}
	}}
}

// signInTest is the test of the tools with one sign-in: `auth test`.
func signInTest(tool string) connectorTest {
	return connectorTest{tool: tool, args: func(string) []string { return []string{"--json", "auth", "test"} }}
}

// connectorTests are the connectors Spark can try, by the Portal's name.
var connectorTests = map[string]connectorTest{
	"jira":           instanceTest("jira"),
	"confluence":     instanceTest("confluence"),
	"jenkins":        instanceTest("jenkins"),
	"nexus":          instanceTest("nexus"),
	"splunk":         instanceTest("splunk"),
	"pgsql":          instanceTest("pgsql"),
	"image_analysis": signInTest(inspectImageTool),
	"heet":           signInTest("heet"),
	"browserstack":   signInTest(mobileAutoTool),
	// gh is GitHub's own program and has no `auth test`: it is asked whose
	// the token is.
	"github": {tool: ghTool, args: func(string) []string { return []string{"api", "user", "--jq", ".login"} }},
	// An AWS account is tried by signing in to it, which is what the
	// assistant does before anything else there. aws-auth then asks AWS who
	// it is. The sign-in page of a company takes its time.
	"aws": {tool: "aws-auth", rows: "aws_accounts", limit: 3 * time.Minute, signsIn: true, args: func(name string) []string {
		return []string{"login", "--account=" + name, "--json"}
	}},
}

// test says how a connector is tried on this computer: "" not at all,
// TestWhole as one sign-in, else the name of its form's cards, which are
// tried one by one.
func (c Connector) test() string {
	test, ok := connectorTests[c.ID]
	switch {
	case !ok:
		return ""
	case c.ID == "browserstack" && !c.hasBrowserStackAccount():
		// Only the phones of this computer: there is no account to sign in to.
		return ""
	case test.rows != "":
		return test.rows
	}
	return TestWhole
}

// hasBrowserStackAccount says whether the connector's settings name an
// account at BrowserStack; without one mobile-auto drives only the phones of
// this computer.
func (c Connector) hasBrowserStackAccount() bool {
	return browserStackAccount(c.mobileAutoSettings())
}

// tested says whether the member's connector of that id has a test now.
func (m *Manager) tested(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.profile == nil {
		return false
	}
	for _, c := range m.profile.Connectors {
		if c.ID == id {
			return c.test() != ""
		}
	}
	return false
}

// TestAgent is who ran a test, in the log: Spark itself, for the member's
// Test or the main assistant's efp connector test, not an assistant's own
// call of the tool.
const TestAgent = "spark:test"

// cardTestTime is how long a test may take: one request, or one query, and
// the proxy's answer.
const cardTestTime = time.Minute

// CardTest is how a test of one card ended.
type CardTest struct {
	OK bool `json:"ok"`
	// Who the instance took the member for, when it says.
	Who string `json:"who,omitempty"`
	// Anonymous: it answered, but as to a visitor who did not sign in.
	Anonymous bool `json:"anonymous,omitempty"`
	// Message and Hint say why it failed, as the tool puts it.
	Message string `json:"message,omitempty"`
	Hint    string `json:"hint,omitempty"`
	// LogID names the log of the run of a test that failed, which RunLog
	// reads (runlog.go); "" when there is none.
	LogID string `json:"logId,omitempty"`
	// Rejected: the tool said the sign-in itself was rejected (aws-auth's
	// auth_failed), or Spark did not run the test for an assistant because
	// one was rejected before (signin.go). The password is the same for every
	// card, so whoever tries several stops at this one.
	Rejected bool `json:"-"`
}

// envelope is what the tools print with --json.
type envelope struct {
	OK    bool           `json:"ok"`
	Data  map[string]any `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	} `json:"error"`
}

// TestCard tries a connector for the member, who pressed its Test: the card
// of that name, or the connector as a whole when it is one sign-in and name
// is "". An error says why the test could not run at all; a test that ran and
// failed is a CardTest that is not OK.
func (m *Manager) TestCard(ctx context.Context, connector, name string) (CardTest, error) {
	return m.testCard(ctx, connector, name, false)
}

// TestCardForAssistant tries a connector as TestCard does, for an assistant
// that asked (efp connector test). A test that signs in is then a sign-in an
// assistant asked for, like its own aws-auth login (signin.go): it is not run
// while Spark has stopped signing in to the account, which the CardTest then
// says, and one that is rejected stops the next ones.
func (m *Manager) TestCardForAssistant(ctx context.Context, connector, name string) (CardTest, error) {
	return m.testCard(ctx, connector, name, true)
}

func (m *Manager) testCard(ctx context.Context, connector, name string, forAssistant bool) (CardTest, error) {
	name = strings.TrimSpace(name)
	test, known := connectorTests[connector]
	if !known || !m.connectorOffers(connector, test.tool) || !m.tested(connector) {
		return CardTest{}, fmt.Errorf("Spark has no test for %s", connector)
	}
	switch {
	case test.rows == "" && name != "":
		return CardTest{}, fmt.Errorf("%s is tested as a whole: it has no cards", connector)
	case test.rows != "" && (name == "" || len(name) > 200 || strings.IndexFunc(name, unicode.IsControl) >= 0):
		return CardTest{}, errors.New("the card needs a name to be tested")
	}
	if test.signsIn {
		// Two sign-ins at once would write the same files: the second waits.
		select {
		case signInTurn <- struct{}{}:
			defer func() { <-signInTurn }()
		case <-ctx.Done():
			return CardTest{Message: "Another test, or an assistant, was still signing in. Try this one again."}, nil
		}
	}
	launch, err := m.Lookup(test.tool)
	if err != nil {
		return CardTest{}, err
	}
	if launch.Cleanup != nil {
		defer launch.Cleanup()
	}
	dir := m.dir("test")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return CardTest{}, err
	}
	args := test.args(name)
	limit := test.limit
	if limit <= 0 {
		limit = cardTestTime
	}
	rec := Record{Time: time.Now(), Agent: TestAgent, Tool: test.tool, Args: clip(args), Dir: dir, hide: launch.Hide}
	started := time.Now()
	defer func() {
		rec.Millis = time.Since(started).Milliseconds()
		m.Log(rec)
	}()
	asked := signIn{account: strings.ToLower(name), test: true}
	if forAssistant && test.signsIn && launch.SignIns != nil {
		// It is its turn: a sign-in that was rejected while it waited is known by now.
		if why := launch.SignIns.refusal(asked, time.Now()); why != "" {
			rec.Exit, rec.Note = ExitRefused, why
			return CardTest{Message: why, Rejected: true}, nil
		}
	}
	ran, err := captured(ctx, launch, test.tool, args, dir, "", limit, 64<<10, &rec)
	if err != nil {
		return CardTest{}, err
	}
	answer := testAnswer(test.tool, limit, ran)
	if !answer.OK {
		// A Test that fails always has its log, also one whose tool answered well.
		answer.LogID = ran.logID
		if answer.LogID == "" && ran.keepFailed != nil {
			answer.LogID = ran.keepFailed("The Test said: " + answer.Message)
		}
	}
	if test.signsIn && launch.SignIns != nil {
		end := readSignIn(asked, ran.Out)
		answer.Rejected = len(end.rejected) > 0
		if !forAssistant {
			// The Test the member presses is run whatever the assistants were
			// refused, and one that is rejected is not held against them. Only
			// the account it signed in to is taken note of: the assistants
			// sign in to that one again.
			end = signInEnd{took: end.took}
		}
		launch.SignIns.learn(end, time.Now())
	}
	return answer, nil
}

// TestTime is the longest a test of any connector takes.
func TestTime() time.Duration {
	longest := cardTestTime
	for _, test := range connectorTests {
		longest = max(longest, test.limit)
	}
	return longest
}

// testAnswer reads what a tool printed when it was asked to sign in.
func testAnswer(tool string, limit time.Duration, ran ConnectorResult) CardTest {
	switch ran.Exit {
	case ExitTimedOut:
		return CardTest{Message: fmt.Sprintf("%s had no answer within %s.", tool, limit)}
	case ExitCancelled:
		return CardTest{Message: "The test was stopped."}
	}
	if tool == ghTool {
		return ghAnswer(ran)
	}
	env, ok := readEnvelope(ran.Out)
	if !ok {
		env, ok = readEnvelope(ran.Err)
	}
	switch {
	case ok && env.OK && ran.Exit == 0 && env.Data["verified"] == false:
		// aws-auth signed in and AWS then did not take the credentials, or
		// took them for another account.
		why, _ := env.Data["verify_error"].(string)
		if strings.TrimSpace(why) == "" {
			why = "AWS did not confirm the sign-in."
		}
		return CardTest{Message: clipText(strings.TrimSpace(why), 500)}
	case ok && env.OK && ran.Exit == 0:
		test := CardTest{OK: true, Who: who(env.Data)}
		if env.Data["authenticated"] == false || env.Data["anonymous"] == true {
			test.Who, test.Anonymous = "", true
		}
		return test
	case ok && env.Error != nil && env.Error.Message != "":
		return CardTest{Message: env.Error.Message, Hint: env.Error.Hint}
	}
	if line := lastLine(ran.Err); line != "" {
		return CardTest{Message: line}
	}
	if line := lastLine(ran.Out); line != "" && !ok {
		return CardTest{Message: line}
	}
	return CardTest{Message: fmt.Sprintf("%s ended with exit code %d.", tool, ran.Exit)}
}

// readEnvelope finds the JSON envelope in what a tool printed.
func readEnvelope(text string) (envelope, bool) {
	start := strings.Index(text, "{")
	if start < 0 {
		return envelope{}, false
	}
	var env envelope
	if err := json.NewDecoder(strings.NewReader(text[start:])).Decode(&env); err != nil {
		return envelope{}, false
	}
	return env, env.OK || env.Error != nil
}

// ghAnswer reads what gh printed: GitHub's answer as it is, the account's
// login, or why not as gh's last line.
func ghAnswer(ran ConnectorResult) CardTest {
	if ran.Exit == 0 {
		login, _, _ := strings.Cut(strings.TrimSpace(ran.Out), "\n")
		return CardTest{OK: true, Who: clipText(strings.TrimSpace(login), 120)}
	}
	if line := lastLine(ran.Err); line != "" {
		return CardTest{Message: line}
	}
	return CardTest{Message: fmt.Sprintf("%s ended with exit code %d.", ghTool, ran.Exit)}
}

// who is the name an instance gave for the member: the services name it in
// different fields. AWS names the role that was taken.
func who(data map[string]any) string {
	for _, key := range []string{"displayName", "display_name", "username", "name", "user"} {
		if name, _ := data[key].(string); strings.TrimSpace(name) != "" {
			return clipText(strings.TrimSpace(name), 120)
		}
	}
	if identity, _ := data["identity"].(map[string]any); identity != nil {
		if arn, _ := identity["arn"].(string); strings.TrimSpace(arn) != "" {
			return clipText(strings.TrimSpace(arn), 160)
		}
	}
	return ""
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return clipText(strings.TrimSpace(lines[len(lines)-1]), 500)
}

func clipText(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return text
}
