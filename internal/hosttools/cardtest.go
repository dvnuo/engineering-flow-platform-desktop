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

// A connector with several instances lays each one out as a card in its
// settings. TestCard tries one card on this computer the way the assistant
// reaches it: the connector's own tool, with the settings Spark last heard
// from the Portal, asked to sign in to the instance the card names. The
// Portal's Connectors page tests from the Portal's network instead; this one
// says whether the member's own computer gets through.

// cardTests are the connectors whose cards name instances and whose tools
// test one with `auth test`.
var cardTests = map[string]bool{"jira": true, "confluence": true, "jenkins": true, "nexus": true, "splunk": true, "pgsql": true}

// TestAgent is who ran a card's test, in the log: the member, from the
// connector's settings, not an assistant.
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

// TestCard runs `<tool> --instance=<name> --json auth test` for one card. An
// error says why the test could not run at all; a test that ran and failed is
// a CardTest that is not OK.
func (m *Manager) TestCard(ctx context.Context, connector, instance string) (CardTest, error) {
	instance = strings.TrimSpace(instance)
	if !cardTests[connector] || !m.connectorTool(connector) {
		return CardTest{}, fmt.Errorf("%s has no instances Spark can test", connector)
	}
	if instance == "" || len(instance) > 200 || strings.IndexFunc(instance, unicode.IsControl) >= 0 {
		return CardTest{}, errors.New("the card needs a name to be tested")
	}
	launch, err := m.Lookup(connector)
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
	// The name goes with its flag in one argument, so a name that starts with
	// a dash is still a name.
	args := []string{"--instance=" + instance, "--json", "auth", "test"}
	rec := Record{Time: time.Now(), Agent: TestAgent, Tool: connector, Args: clip(args), Dir: dir}
	started := time.Now()
	defer func() {
		rec.Millis = time.Since(started).Milliseconds()
		m.Log(rec)
	}()
	ran, err := captured(ctx, launch, connector, args, dir, "", cardTestTime, 64<<10, &rec)
	if err != nil {
		return CardTest{}, err
	}
	return testAnswer(connector, ran), nil
}

// testAnswer reads what a tool printed for `auth test`.
func testAnswer(tool string, ran ConnectorResult) CardTest {
	switch ran.Exit {
	case ExitTimedOut:
		return CardTest{Message: fmt.Sprintf("%s had no answer within %s.", tool, cardTestTime)}
	case ExitCancelled:
		return CardTest{Message: "The test was stopped."}
	}
	env, ok := readEnvelope(ran.Out)
	if !ok {
		env, ok = readEnvelope(ran.Err)
	}
	switch {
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

// who is the name an instance gave for the member: the services name it in
// different fields.
func who(data map[string]any) string {
	for _, key := range []string{"displayName", "display_name", "username", "name", "user"} {
		if name, _ := data[key].(string); strings.TrimSpace(name) != "" {
			return clipText(strings.TrimSpace(name), 120)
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
