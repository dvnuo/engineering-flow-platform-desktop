package desktop

// efp connector: the member's main assistant sees their connectors, tries
// them on this computer, and proposes a change to one, the way the member
// asks for it ("my Jira moved to ...", "add the ops instance", "switch GitHub
// off"). What it proposes changes nothing: it shows as a card in the main
// conversation, and the member saves it there or turns it down. A credential
// is never given in a command and never shown: the member types it on the
// card, and it goes from the page to the Portal without being kept.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/store"
)

const evConnectorProposals = "connectors:proposals" // the proposed changes, all of them, when one changed

const connectorHelp = `efp connector: the member's connectors (Jira, Confluence, GitHub, AWS and the
rest), which every one of their assistants reaches through its tools. You see
them and try them, and you propose a change when the member asks for one.

  efp connector list
      the connectors: whether each is set up and switched on, and whose
      settings it uses
  efp connector show <connector>
      its settings as the EFP Portal lays them out: each field by its name,
      each card (an instance, an account) by its name. A credential shows as
      stored or not, never as what it is.
  efp connector test <connector> [<card>]
      tries it on this computer with the settings last saved, the way a tool
      reaches it, and says whether it signed in
  efp connector propose <connector> [--card <name> | --add <name> | --remove <name>]
                        [--ask <field>]... [<field>=<value>]...
                        [--switch on|off] [--mode custom|system]
      proposes one change. Nothing changes until the member saves it on the
      card Spark shows in this conversation: tell them so in one sentence, and
      do not propose it again.
      <field>=<value>   a field by its name in show; true or false for a switch
      --card <name>     the fields are those of this card
      --add <name>      a new card of that name, with the fields given
      --remove <name>   takes the card away
      --ask <field>     a credential the member is to type on the card
      --switch on|off   the connector's switch on this computer
      --mode custom     the member's own settings from now on; system: their
                        group's defaults again

A password, a token or a key is never part of a command, not even when the
member wrote it in the conversation: name its field with --ask and the member
types it on the card. Tell them that what they wrote here stays in the
conversation, so they may want to make a new one.
A change is proposed only in a turn the member's own message began.`

// connectorBuiltin is efp connector: the main assistant's alone.
func (a *App) connectorBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "connector", ViaEntry: true,
			About: "see and try the member's connectors (Jira, GitHub, AWS and the rest), and propose a change to one when they ask " +
				"(an address, an account, a switch): they save it on a card, and type any password or token there, never here " +
				"(`efp connector --help`)",
		},
		Off: func() bool { return !a.isMain(agent) },
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			if len(call.Args) == 0 || call.Args[0] == "help" || call.Args[0] == "--help" || call.Args[0] == "-h" {
				_, _ = io.WriteString(call.Stdout, connectorHelp+"\n")
				return 0
			}
			out, err := a.connectorCommand(ctx, agent, call.Args)
			if out != "" {
				_, _ = io.WriteString(call.Stdout, strings.TrimRight(out, "\n")+"\n")
			}
			if err != nil {
				fmt.Fprintf(call.Stderr, "efp connector %s: %v\n", call.Args[0], err)
				return 1
			}
			return 0
		},
	}
}

func (a *App) connectorCommand(ctx context.Context, agent string, args []string) (string, error) {
	sub, rest := args[0], args[1:]
	if err := a.mainOnly(agent, "only the member's main assistant sees and proposes changes to their connectors"); err != nil {
		return "", err
	}
	if st := a.toolbox().Status(); !st.SignedIn {
		return "", errors.New("Spark is not signed in to the EFP Portal, so there are no connectors to see. The member signs in under Connectors in Spark")
	}
	ctx, cancel := context.WithTimeout(ctx, hosttools.TestTime()+time.Minute)
	defer cancel()
	switch sub {
	case "list":
		if len(rest) > 0 {
			return "", errors.New("efp connector list takes nothing more; efp connector show <connector> has one")
		}
		return a.connectorsListed(agent), nil
	case "show":
		if len(rest) != 1 {
			return "", errors.New("name one connector: efp connector show <connector> (efp connector list shows them)")
		}
		return a.connectorShown(ctx, agent, rest[0])
	case "test":
		if len(rest) < 1 || len(rest) > 2 {
			return "", errors.New("name the connector, and a card of it if it has cards: efp connector test <connector> [<card>]")
		}
		return a.connectorTried(ctx, rest[0], strings.Join(rest[1:], ""))
	case "propose":
		p, err := parseScheduleArgs(rest, []string{"card", "add", "remove", "ask", "switch", "mode"}, nil)
		if err != nil {
			return "", fmt.Errorf("%w (a field is given as <field>=<value>, not as an option)", err)
		}
		return a.proposeConnector(ctx, agent, p)
	}
	return "", errors.New("there is no such command; efp connector --help lists them")
}

// formItem is one item of a connector's form as the Portal lays it out (its
// DESKTOP_CONTRACT.md, section 13): a field, a note, or the cards of one kind.
type formItem struct {
	Kind        string       `json:"kind"`
	Name        string       `json:"name"`
	Label       string       `json:"label"`
	Title       string       `json:"title"`
	Options     []formOption `json:"options"`
	ChoicesFrom string       `json:"choices_from"`
	Min         *float64     `json:"min"`
	Max         *float64     `json:"max"`
	Value       any          `json:"value"`
	Set         *bool        `json:"set"`
	Fields      []formItem   `json:"fields"`
	Rows        []formCard   `json:"rows"`
}

type formOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// formCard is one card: key matches it to what is stored, and set says which
// of its credentials are.
type formCard struct {
	Key    map[string]any  `json:"key"`
	Values map[string]any  `json:"values"`
	Set    map[string]bool `json:"set"`
}

type connectorForm struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Mode     string     `json:"mode"`
	Managed  bool       `json:"managed"`
	Editable bool       `json:"editable"`
	Group    string     `json:"group"`
	Items    []formItem `json:"items"`
}

func (it formItem) isField() bool {
	switch it.Kind {
	case "toggle", "text", "secret", "number", "select", "multiselect":
		return it.Name != ""
	}
	return false
}

// hasValue says whether an item of a form holds a value that a save sends
// back: every item with a name that is not text to show or cards, of a kind
// this build knows or not. The connector's page reads a form the same way.
func (it formItem) hasValue() bool {
	return it.Name != "" && it.Kind != "rows" && it.Kind != "note" && it.Kind != "heading"
}

func (c formCard) name() string { return strings.TrimSpace(valueText(c.Values["name"])) }

// lists are the kinds of card the form has.
func (f connectorForm) lists() []formItem {
	var out []formItem
	for _, it := range f.Items {
		if it.Kind == "rows" {
			out = append(out, it)
		}
	}
	return out
}

func fieldOf(fields []formItem, name string) (formItem, bool) {
	for _, f := range fields {
		if f.isField() && f.Name == name {
			return f, true
		}
	}
	return formItem{}, false
}

func fieldNames(fields []formItem) string {
	var names []string
	for _, f := range fields {
		if f.isField() {
			names = append(names, f.Name)
		}
	}
	return strings.Join(names, ", ")
}

// addressPassword is the password of an address that carries one, as in
// https://user:password@host, with what stands before it. A field that the
// form does not mark as a credential can hold such an address, so it is one
// of the shapes of a credential (secretShapes), and what the assistant, the
// proposals file and the page are given of a stored value is without it.
var addressPassword = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s/?#@:]*:)[^\s/?#]+@`)

// withoutPassword is a value with the password of an address in it left out,
// and whether there was one.
func withoutPassword(text string) (string, bool) {
	out := addressPassword.ReplaceAllString(text, "${1}***@")
	return out, out != text
}

// valueText is a field's value as the member reads it.
func valueText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "on"
		}
		return "off"
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(x))
		for _, one := range x {
			parts = append(parts, valueText(one))
		}
		return strings.Join(parts, ", ")
	case []string:
		return strings.Join(x, ", ")
	}
	return fmt.Sprint(v)
}

// shownValue is valueText with a choice said by its label.
func shownValue(f formItem, v any) string {
	text := valueText(v)
	if f.Kind == "select" {
		for _, o := range f.Options {
			if o.Value == text && strings.TrimSpace(o.Label) != "" {
				return o.Label
			}
		}
	}
	return text
}

// readForm reads a connector's form from the Portal.
func (a *App) readForm(ctx context.Context, id string) (connectorForm, error) {
	raw, err := a.toolbox().Portal().ConnectorForm(ctx, id)
	if errors.Is(err, portalapi.ErrNoConnectorForms) {
		where := ""
		if u := a.toolbox().Status().SettingsURL; u != "" {
			where = " (" + u + ")"
		}
		return connectorForm{}, fmt.Errorf("Spark cannot show or change the settings of %s: the member changes it on the EFP Portal's Connectors page%s", id, where)
	}
	if err != nil {
		return connectorForm{}, err
	}
	var form connectorForm
	if err := json.Unmarshal(raw, &form); err != nil {
		return connectorForm{}, fmt.Errorf("the EFP Portal's form for %s could not be read: %v", id, err)
	}
	if form.ID == "" {
		form.ID = id
	}
	if form.Title == "" {
		form.Title = id
	}
	return form, nil
}

// connectorNamed finds the member's connector by its id, or by its title.
func (a *App) connectorNamed(name string) (hosttools.ConnectorStatus, error) {
	name = strings.TrimSpace(name)
	list := a.toolbox().Status().Connectors
	for _, c := range list {
		if c.ID == name {
			return c, nil
		}
	}
	for _, c := range list {
		if strings.EqualFold(c.ID, name) || strings.EqualFold(c.Title, name) {
			return c, nil
		}
	}
	var ids []string
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return hosttools.ConnectorStatus{}, fmt.Errorf("the member has no connector %q; they are: %s", name, strings.Join(ids, ", "))
}

func whoseSettings(source string) string {
	switch source {
	case "member":
		return "the member's own settings"
	case "group":
		return "their group's default settings"
	case "platform":
		return "the platform's default settings"
	}
	return ""
}

func connectorState(c hosttools.ConnectorStatus) string {
	switch c.State {
	case "ready":
		return "ready"
	case "off":
		return "switched off on this computer"
	case "not_set_up":
		return "not set up"
	case "downloading":
		return "its tools are being downloaded"
	case "failed":
		return "its tools could not be fetched: " + c.Error
	case "unavailable":
		return "not available on this computer"
	}
	return c.State
}

// connectorsListed lists the member's connectors for the assistant.
func (a *App) connectorsListed(agent string) string {
	var b strings.Builder
	for _, c := range a.toolbox().Status().Connectors {
		fmt.Fprintf(&b, "%s  %s: %s", c.ID, c.Title, connectorState(c))
		if whose := whoseSettings(c.Source); whose != "" && c.State != "not_set_up" {
			fmt.Fprintf(&b, "; %s", whose)
		}
		b.WriteString("\n")
	}
	if b.Len() == 0 {
		return "The EFP Portal offers the member no connectors."
	}
	b.WriteString(a.waitingProposals(agent, ""))
	return b.String()
}

// waitingProposals says which changes still wait for the member.
func (a *App) waitingProposals(agent, connector string) string {
	var b strings.Builder
	for _, p := range a.data().ConnectorProposals() {
		if p.State != store.ProposalWaiting || p.Agent != agent || (connector != "" && p.Connector != connector) {
			continue
		}
		fmt.Fprintf(&b, "Waiting for the member to save it on its card (%s): %s\n", p.ID, proposalWords(p))
	}
	return b.String()
}

// connectorShown is a connector's settings for the assistant: every field
// with its value, every card, and no credential.
func (a *App) connectorShown(ctx context.Context, agent, name string) (string, error) {
	c, err := a.connectorNamed(name)
	if err != nil {
		return "", err
	}
	form, err := a.readForm(ctx, c.ID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s): %s", form.Title, c.ID, connectorState(c))
	switch {
	case form.Managed && form.Mode == "system":
		fmt.Fprintf(&b, "; it follows the default settings of the member's group%s, which only --mode custom makes theirs to change", inGroup(form.Group))
	case form.Managed:
		b.WriteString("; the member's own settings (--mode system follows their group's defaults again)")
	}
	b.WriteString("\n")
	line := func(indent string, f formItem, v any, set *bool) {
		if f.Kind == "secret" {
			state := "a credential, not said whether stored"
			if set != nil {
				state = map[bool]string{true: "a credential, stored", false: "a credential, not stored"}[*set]
			}
			fmt.Fprintf(&b, "%s%s: %s  (%s)\n", indent, f.Name, state, f.Label)
			return
		}
		// The member may have stored an address with its password in a
		// field that is no credential's: the password is not the assistant's
		// to read, and it could not give it back in a command either.
		text, hidden := withoutPassword(valueText(v))
		if f.Kind == "toggle" {
			text = map[bool]string{true: "true", false: "false"}[v == true]
		}
		note := ""
		if hidden {
			note = "; the password in it is not shown"
		}
		fmt.Fprintf(&b, "%s%s = %s  (%s%s%s)\n", indent, f.Name, text, f.Label, choicesOf(f), note)
	}
	for _, it := range form.Items {
		switch {
		case it.isField():
			line("  ", it, it.Value, it.Set)
		case it.Kind == "rows":
			fmt.Fprintf(&b, "  cards (%s), %d:\n", it.Title, len(it.Rows))
			for _, card := range it.Rows {
				// A card the member named by an address with its password:
				// named without it, the card is none the assistant can name.
				if name, hidden := withoutPassword(card.name()); hidden {
					fmt.Fprintf(&b, "    card %s  (the password in its name is not shown: the member changes this card in the connector's settings in Spark)\n", name)
				} else {
					fmt.Fprintf(&b, "    card %s\n", name)
				}
				for _, f := range it.Fields {
					if !f.isField() {
						continue
					}
					var set *bool
					if v, ok := card.Set[f.Name]; ok {
						set = &v
					}
					line("      ", f, card.Values[f.Name], set)
				}
			}
			if len(it.Rows) == 0 {
				fmt.Fprintf(&b, "    none; a card has the fields %s\n", fieldNames(it.Fields))
			}
		}
	}
	b.WriteString(a.waitingProposals(agent, c.ID))
	return b.String(), nil
}

func inGroup(group string) string {
	if group == "" {
		return ""
	}
	return " (" + group + ")"
}

// choicesOf says what a choice can be.
func choicesOf(f formItem) string {
	if len(f.Options) == 0 {
		return ""
	}
	var values []string
	for _, o := range f.Options {
		if o.Value == "" {
			values = append(values, `""`)
			continue
		}
		values = append(values, o.Value)
	}
	return "; one of " + strings.Join(values, ", ")
}

// connectorTried tries a connector on this computer for the assistant that
// asked: the card named, every card when none is, or the connector as a
// whole.
func (a *App) connectorTried(ctx context.Context, name, card string) (string, error) {
	c, err := a.connectorNamed(name)
	if err != nil {
		return "", err
	}
	if c.Test == "" {
		return "", fmt.Errorf("Spark has no test for %s: use it, and see whether it answers", c.ID)
	}
	words := func(what string, t hosttools.CardTest) string {
		switch {
		case t.OK && t.Anonymous:
			return what + ": it answered, but as to a visitor who did not sign in"
		case t.OK && t.Who != "":
			return what + ": signed in as " + t.Who
		case t.OK:
			return what + ": signed in"
		}
		out := what + ": failed"
		if t.Message != "" {
			out += ": " + t.Message
		}
		if t.Hint != "" {
			out += " (" + t.Hint + ")"
		}
		return out
	}
	// A card's name, or what its tool answered, can hold an address with its
	// password: what is said is without it.
	say := func(what string, t hosttools.CardTest) string {
		out, _ := withoutPassword(words(what, t))
		return out
	}
	if c.Test == hosttools.TestWhole {
		if card != "" {
			return "", fmt.Errorf("%s has no cards: efp connector test %s tries it", c.ID, c.ID)
		}
		t, err := a.toolbox().TestCardForAssistant(ctx, c.ID, "")
		if err != nil {
			return "", err
		}
		return say(c.Title, t), nil
	}
	cards := []string{card}
	if card == "" {
		form, err := a.readForm(ctx, c.ID)
		if err != nil {
			return "", err
		}
		cards = nil
		for _, it := range form.lists() {
			if it.Name != c.Test {
				continue
			}
			for _, row := range it.Rows {
				if row.Values["enabled"] != false && row.name() != "" {
					cards = append(cards, row.name())
				}
			}
		}
		if len(cards) == 0 {
			return "", fmt.Errorf("%s has no card that is switched on", c.ID)
		}
		if len(cards) > 8 {
			return "", fmt.Errorf("%s has %d cards: name the one to try (efp connector show %s lists them)", c.ID, len(cards), c.ID)
		}
	}
	var b strings.Builder
	signedIn := false
	for i, one := range cards {
		t, err := a.toolbox().TestCardForAssistant(ctx, c.ID, one)
		if err != nil {
			return b.String(), err
		}
		b.WriteString(say(c.Title+" "+one, t) + "\n")
		signedIn = signedIn || t.OK
		// A sign-in that was rejected is most often the password, which is the
		// same for every card, and each card tried with it is one more failed
		// sign-in at the member's directory account. So the cards after it are
		// not tried, as aws-auth login --all stops there, unless a card before
		// it signed in: the password is then right.
		if rest := cards[i+1:]; t.Rejected && !signedIn && len(rest) > 0 {
			names, _ := withoutPassword(strings.Join(rest, ", "))
			fmt.Fprintf(&b, "Not tried: %s. A sign-in that is rejected is most often the connector's username or password, which every card signs in with, "+
				"so Spark stopped here: each further try would be one more failed sign-in at the member's directory account. "+
				"Tell the member to check them in Spark, under Connectors\n", names)
			break
		}
	}
	return b.String(), nil
}

// errNotTheMembersChange refuses a proposal in a turn that is not known to be
// the member's alone, in errNotTheMember's words.
var errNotTheMembersChange = errors.New("a change to a connector is proposed only when the member asks for it, and this turn does not count as theirs: " +
	"a message Spark sent (another assistant's reply, a schedule) is part of it, or Spark cannot tell whose it is. Nothing was proposed. " +
	"Tell the member what was not proposed and why, and propose it when they ask again in a turn of their own, once this one is over")

// fieldValue reads what the assistant gave for a field: what is sent to the
// Portal, and how the member reads it.
func fieldValue(f formItem, text string, form connectorForm) (any, string, error) {
	text = strings.TrimSpace(text)
	switch f.Kind {
	case "secret":
		return nil, "", fmt.Errorf("%s is a credential, and a credential is never part of a command. Name it with --ask %s: the member types it on the card. "+
			"If they wrote it in the conversation, tell them it stays in the conversation's record, so they may want to make a new one", f.Name, f.Name)
	case "toggle":
		switch strings.ToLower(text) {
		case "true", "on", "yes", "1":
			return true, "on", nil
		case "false", "off", "no", "0":
			return false, "off", nil
		}
		return nil, "", fmt.Errorf("%s is a switch: true or false", f.Name)
	case "select":
		options := f.Options
		if f.ChoicesFrom != "" {
			for _, it := range form.lists() {
				if it.Name != f.ChoicesFrom {
					continue
				}
				for _, row := range it.Rows {
					if n := row.name(); n != "" {
						options = append(options, formOption{Value: n, Label: n})
					}
				}
			}
		}
		for _, o := range options {
			if o.Value == text || (text != "" && strings.EqualFold(o.Label, text)) {
				shown := o.Label
				if strings.TrimSpace(shown) == "" {
					shown = o.Value
				}
				return o.Value, shown, nil
			}
		}
		return nil, "", fmt.Errorf("%s is a choice%s", f.Name, choicesOf(formItem{Options: options}))
	case "multiselect":
		picked := []string{}
		for _, one := range strings.Split(text, ",") {
			if one = strings.TrimSpace(one); one == "" {
				continue
			}
			if !slices.ContainsFunc(f.Options, func(o formOption) bool { return o.Value == one }) {
				return nil, "", fmt.Errorf("%s takes some of its choices, with commas between%s", f.Name, choicesOf(f))
			}
			if !slices.Contains(picked, one) {
				picked = append(picked, one)
			}
		}
		return picked, strings.Join(picked, ", "), nil
	case "number":
		if text == "" {
			return "", "", nil
		}
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, "", fmt.Errorf("%s is a number", f.Name)
		}
		if (f.Min != nil && n < *f.Min) || (f.Max != nil && n > *f.Max) {
			return nil, "", fmt.Errorf("%s is a number%s", f.Name, between(f.Min, f.Max))
		}
		return text, text, nil
	}
	if len(text) > 2000 || strings.ContainsAny(text, "\r\n") {
		return nil, "", fmt.Errorf("%s is one line of at most 2000 characters", f.Name)
	}
	if what := secretIn(text); what != "" {
		return nil, "", fmt.Errorf("what was given for %s looks like %s, and a credential is never part of a command: the member types it in the "+
			"connector's settings in Spark. Nothing was proposed", f.Name, what)
	}
	return text, text, nil
}

func between(low, high *float64) string {
	switch {
	case low != nil && high != nil:
		return fmt.Sprintf(" from %s to %s", valueText(*low), valueText(*high))
	case low != nil:
		return fmt.Sprintf(" of at least %s", valueText(*low))
	case high != nil:
		return fmt.Sprintf(" of at most %s", valueText(*high))
	}
	return ""
}

// isAddress says whether a field holds where a connector's requests go.
func isAddress(f formItem, value string) bool {
	name := strings.ToLower(f.Name)
	if strings.HasSuffix(name, "url") || strings.HasSuffix(name, "host") || strings.HasSuffix(name, "domain") || strings.HasSuffix(name, "endpoint") {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(value))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// switchOf is the switch of a card, or of a connector's own fields: their
// first toggle. The Portal lays it out first: a card's "enabled", and the
// form's <connector>_enabled (BrowserStack's mobile_enabled).
func switchOf(fields []formItem) (formItem, bool) {
	for _, f := range fields {
		if f.isField() && f.Kind == "toggle" {
			return f, true
		}
	}
	return formItem{}, false
}

// addressOf is the field of a kind of card that holds the card's address,
// as the form declares it. The Portal tells a card by its name and its
// address (each card's key: Jira's url), so that is the field the key names
// besides the name. A card the Portal tells by its name alone (PostgreSQL's,
// whose address is host), or a kind with no card yet to read a key from, has
// the text field that is named as an address (isAddress). An AWS account has
// none.
func addressOf(list formItem) (formItem, bool) {
	var named []string
	for _, row := range list.Rows {
		for name := range row.Key {
			if name != "name" && !slices.Contains(named, name) {
				named = append(named, name)
			}
		}
	}
	slices.Sort(named)
	for _, name := range named {
		if f, ok := fieldOf(list.Fields, name); ok && f.Kind == "text" {
			return f, true
		}
	}
	for _, f := range list.Fields {
		if f.isField() && f.Kind == "text" && isAddress(f, "") {
			return f, true
		}
	}
	return formItem{}, false
}

// usableAfter says whether what a proposal is about is, once it is saved,
// something the connector's tool is given, which Spark can then test: its
// switch on (switchOf), and, for a card, its address not empty when its kind
// of card has one (addressOf). The Portal hands no card that is off or has no
// address to the tools. of is the kind of card, or for the connector's own
// fields an item with the form's fields; values are what it holds now.
func usableAfter(p store.ConnectorProposal, of formItem, values map[string]any) bool {
	after := func(name string) any {
		for _, f := range p.Fields {
			if f.Name == name {
				return f.Value
			}
		}
		return values[name]
	}
	if f, ok := switchOf(of.Fields); ok && after(f.Name) == false {
		return false
	}
	if p.Card == "" {
		return true
	}
	f, ok := addressOf(of)
	return !ok || strings.TrimSpace(valueText(after(f.Name))) != ""
}

// freshCard is what a new card holds before the change is laid over it, as
// a save sends it: its switch on, nothing else.
func freshCard(fields []formItem, name string) map[string]any {
	fresh := map[string]any{}
	for _, f := range fields {
		switch {
		case !f.hasValue() || f.Kind == "secret":
		case f.Kind == "toggle":
			fresh[f.Name] = f.Name == "enabled"
		case f.Kind == "multiselect":
			fresh[f.Name] = []string{}
		default:
			fresh[f.Name] = ""
		}
	}
	fresh["name"] = name
	return fresh
}

func newProposalID() string {
	raw := make([]byte, 3)
	_, _ = rand.Read(raw)
	return "c" + hex.EncodeToString(raw)
}

// proposeConnector reads what the assistant proposes against the connector's
// form as it is now, and keeps it for the member to answer.
func (a *App) proposeConnector(ctx context.Context, agent string, args scheduleArgs) (string, error) {
	if len(args.words) == 0 {
		return "", errors.New("name the connector: efp connector propose <connector> ... (efp connector list shows them)")
	}
	if err := a.memberAsked("efp connector"); err != nil {
		return "", errNotTheMembersChange
	}
	c, err := a.connectorNamed(args.words[0])
	if err != nil {
		return "", err
	}
	main, _ := a.data().Agent(agent)
	p := store.ConnectorProposal{
		ID: newProposalID(), Agent: agent, Session: main.MainSession, Connector: c.ID, Title: c.Title, Made: time.Now(), State: store.ProposalWaiting,
	}

	if args.has("switch") {
		switch want := strings.ToLower(args.one("switch")); {
		case want != "on" && want != "off":
			return "", errors.New("--switch takes on or off")
		case (want == "on") != c.On:
			p.Switch = want
		}
	}
	mode := strings.ToLower(args.one("mode"))
	if args.has("mode") && mode != "custom" && mode != "system" {
		return "", errors.New("--mode takes custom (the member's own settings) or system (their group's defaults)")
	}

	// A change to the switch on this computer needs nothing of the form.
	pairs := args.words[1:]
	scoped := 0
	for _, name := range []string{"card", "add", "remove"} {
		if args.has(name) {
			scoped++
		}
	}
	if scoped > 1 {
		return "", errors.New("one proposal is about one card: give one of --card, --add and --remove")
	}
	needsForm := len(pairs) > 0 || scoped > 0 || args.has("ask") || args.has("mode")
	unasked := false // a credential stored with an address that changes is not one of the asks
	if needsForm {
		form, err := a.readForm(ctx, c.ID)
		if err != nil {
			return "", err
		}
		p.Title = form.Title
		if args.has("mode") {
			switch {
			case !form.Managed:
				return "", fmt.Errorf("%s has no group defaults to follow: its settings are the member's own", c.ID)
			case form.Mode != mode:
				p.Mode = mode
			}
		}
		custom := form.Editable || p.Mode == "custom"
		if !custom && (len(pairs) > 0 || scoped > 0 || args.has("ask")) {
			return "", fmt.Errorf("%s follows the default settings of the member's group%s, which are not theirs to change. With --mode custom in the same "+
				"proposal it becomes their own, starting from the group's values; ask the member whether they want that", c.ID, inGroup(form.Group))
		}
		if p.Mode == "system" && (len(pairs) > 0 || scoped > 0 || args.has("ask")) {
			return "", errors.New("--mode system takes the group's settings as they are: no fields go with it")
		}
		if unasked, err = a.fillProposal(&p, form, args, pairs); err != nil {
			return "", err
		}
	}
	// Switched off on this computer, the connector's tool is not there to test.
	p.Unusable = p.Unusable || p.Switch == "off"
	if p.Switch == "" && p.Mode == "" && p.CardDo == "" && len(p.Fields) == 0 && len(p.Asks) == 0 {
		return "That is how " + c.Title + " is set already. Nothing was proposed; efp connector show " + c.ID + " has its settings.", nil
	}
	replaced, err := a.data().PutConnectorProposal(p)
	if errors.Is(err, store.ErrProposalsFull) {
		return "", fmt.Errorf("%d changes already wait for the member on their cards, and no more may wait. Nothing was proposed. "+
			"Tell the member to save or decline some of them first; efp connector list shows them", store.MaxWaitingProposals)
	}
	if err != nil {
		return "", err
	}
	a.emit(evConnectorProposals, a.ListConnectorProposals())

	var b strings.Builder
	fmt.Fprintf(&b, "Proposed (%s): %s.\n", p.ID, proposalWords(p))
	for _, old := range replaced {
		fmt.Fprintf(&b, "It takes the place of %s, which still waited and is gone now (%s): one proposal is all that changes in a card, so give everything "+
			"that is to change in one.\n", old.ID, proposalWords(old))
	}
	b.WriteString("Nothing has changed: the member saves it on the card Spark shows in this conversation, or turns it down there. ")
	if len(p.Asks) > 0 {
		b.WriteString("They type " + labels(p.Asks) + " on that card. ")
	}
	switch {
	case p.KeepsSecret && !unasked:
		// Every stored credential is asked for: each the member types is new.
		b.WriteString("Left empty, the stored credential stays and would be used with the new address; the card says so. ")
	case p.KeepsSecret:
		b.WriteString("The credential stored with it would be used with the new address; the card says so. ")
	}
	if p.Mode == "custom" {
		b.WriteString("Saved, this connector's settings are the member's own from now on and no longer their group's defaults: say that as well. ")
	}
	b.WriteString("Tell them that in one sentence; do not propose it again.")
	return b.String(), nil
}

// fillProposal reads the card and the fields of a proposal against the form.
// unasked says that a credential stored with an address that changes is not
// one the member is asked to type: it goes to the new address whatever they
// type on the card.
func (a *App) fillProposal(p *store.ConnectorProposal, form connectorForm, args scheduleArgs, pairs []string) (unasked bool, err error) {
	fields := form.Items
	values := map[string]any{}
	stored := map[string]bool{}
	for _, it := range form.Items {
		if it.isField() {
			values[it.Name] = it.Value
			stored[it.Name] = it.Set != nil && *it.Set
		}
	}
	card := ""
	var cards formItem // the kind of card the proposal is about
	for _, name := range []string{"card", "add", "remove"} {
		if args.has(name) {
			card = strings.TrimSpace(args.one(name))
			if card == "" {
				return false, fmt.Errorf("--%s takes the card's name", name)
			}
		}
	}
	if card != "" {
		lists := form.lists()
		if len(lists) == 0 {
			return false, fmt.Errorf("%s has no cards: its fields are %s", form.ID, fieldNames(form.Items))
		}
		// The list is the form's one, or named before the card: <list>/<name>.
		list := lists[0]
		if before, after, ok := strings.Cut(card, "/"); ok && slices.ContainsFunc(lists, func(l formItem) bool { return l.Name == before }) {
			list, card = lists[slices.IndexFunc(lists, func(l formItem) bool { return l.Name == before })], strings.TrimSpace(after)
		}
		found := -1
		for _, l := range lists {
			for i, row := range l.Rows {
				if row.name() == card && (found < 0 || l.Name == list.Name) {
					list, found = l, i
				}
			}
		}
		p.List, p.Card, fields, cards = list.Name, card, list.Fields, list
		values, stored = map[string]any{}, map[string]bool{}
		// A name the form has no card of is the assistant's own word, as a
		// field's value is: with the shape of a credential it is not kept as
		// a new card's name, and not said back.
		if what := secretIn(card); found < 0 && what != "" {
			if args.has("add") {
				return false, fmt.Errorf("what was given as the new card's name looks like %s, and a credential is never part of a command. "+
					"Nothing was proposed. The member names a card in the connector's settings in Spark", what)
			}
			return false, fmt.Errorf("what was given as the card's name looks like %s, and a credential is never part of a command. "+
				"Nothing was proposed. efp connector show %s lists its cards", what, form.ID)
		}
		switch {
		case args.has("add"):
			if found >= 0 {
				return false, fmt.Errorf("%s has a card %s already: --card %s changes it", form.ID, card, card)
			}
			if len(card) > 200 || strings.ContainsAny(card, "\r\n") {
				return false, errors.New("a card's name is one short line")
			}
			p.CardDo = "add"
		case found < 0:
			var names []string
			for _, row := range list.Rows {
				name, _ := withoutPassword(row.name())
				names = append(names, name)
			}
			if len(names) == 0 {
				return false, fmt.Errorf("%s has no cards yet: --add %s makes one", form.ID, card)
			}
			return false, fmt.Errorf("%s has no card %s; its cards are: %s", form.ID, card, strings.Join(names, ", "))
		default:
			values = list.Rows[found].Values
			stored = list.Rows[found].Set
			if args.has("remove") {
				if len(pairs) > 0 || args.has("ask") {
					return false, errors.New("--remove takes the card away: no fields go with it")
				}
				p.CardDo = "remove"
				return false, nil
			}
		}
	}

	seen := map[string]bool{}
	for _, pair := range pairs {
		name, text, ok := strings.Cut(pair, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return false, fmt.Errorf("give each field as <field>=<value>: %q is not one. Text with spaces goes in quotes: name=\"two words\"", pair)
		}
		f, known := fieldOf(fields, name)
		if !known {
			if card == "" && len(form.lists()) > 0 {
				return false, fmt.Errorf("%s has no field %s of its own; its fields are %s. A card's fields go with --card <name>", form.ID, name, fieldNames(fields))
			}
			return false, fmt.Errorf("there is no field %s here; the fields are %s", name, fieldNames(fields))
		}
		if seen[name] {
			return false, fmt.Errorf("%s is given twice", name)
		}
		seen[name] = true
		if p.CardDo == "add" && name == "name" {
			// The name once more is nothing to refuse; another name is.
			if strings.EqualFold(strings.TrimSpace(text), p.Card) {
				continue
			}
			return false, errors.New("the new card's name is what --add names")
		}
		value, shown, err := fieldValue(f, text, form)
		if err != nil {
			return false, err
		}
		was := shownValue(f, values[name])
		if f.Kind == "toggle" {
			was = map[bool]string{true: "on", false: "off"}[values[name] == true]
		}
		if p.CardDo != "add" && was == shown {
			continue // as it is already
		}
		// What it was is kept with the proposal, shown on its card and said
		// to the assistant: without the password of an address.
		was, _ = withoutPassword(was)
		p.Fields = append(p.Fields, store.ProposedField{Name: name, Label: f.Label, Kind: f.Kind, Was: was, To: shown, Value: value})
	}

	asked := map[string]bool{}
	for _, name := range args.flags["ask"] {
		name = strings.TrimSpace(name)
		f, known := fieldOf(fields, name)
		switch {
		case !known:
			return false, fmt.Errorf("there is no field %s here; the fields are %s", name, fieldNames(fields))
		case f.Kind != "secret":
			return false, fmt.Errorf("--ask is for a credential, and %s is not one: give it as %s=<value>", name, name)
		case asked[name]:
			continue
		}
		asked[name] = true
		p.Asks = append(p.Asks, store.ProposedField{Name: name, Label: f.Label, Kind: f.Kind, Stored: stored[name]})
	}
	if p.CardDo == "add" {
		// A new card's credentials are the member's to type, asked for or not.
		for _, f := range fields {
			if f.Kind == "secret" && !asked[f.Name] {
				p.Asks = append(p.Asks, store.ProposedField{Name: f.Name, Label: f.Label, Kind: f.Kind})
			}
		}
		p.Unusable = !usableAfter(*p, cards, freshCard(fields, p.Card))
		return false, nil
	}
	if card == "" {
		p.Unusable = !usableAfter(*p, formItem{Fields: form.Items}, values)
	} else {
		p.Unusable = !usableAfter(*p, cards, values)
	}
	// An address that changes while a credential is stored with it. One that
	// is asked for stays as well when the member leaves it empty, so whether
	// the card warns is not for the assistant to choose with --ask.
	for _, changed := range p.Fields {
		f, _ := fieldOf(fields, changed.Name)
		if changed.Kind != "text" || !isAddress(f, changed.To) {
			continue
		}
		for _, f := range fields {
			if f.Kind == "secret" && stored[f.Name] {
				p.KeepsSecret = true
				unasked = unasked || !asked[f.Name]
			}
		}
	}
	return unasked, nil
}

func labels(fields []store.ProposedField) string {
	var out []string
	for _, f := range fields {
		out = append(out, f.Label)
	}
	return strings.Join(out, ", ")
}

// proposalWords says a proposed change in a sentence.
func proposalWords(p store.ConnectorProposal) string {
	var parts []string
	if p.Mode == "custom" {
		parts = append(parts, "the member's own settings in place of their group's defaults")
	}
	if p.Mode == "system" {
		parts = append(parts, "their group's default settings in place of the member's own")
	}
	var changed []string
	for _, f := range p.Fields {
		if p.CardDo == "add" {
			changed = append(changed, fmt.Sprintf("%s %s", f.Label, inQuotes(f.To)))
			continue
		}
		changed = append(changed, fmt.Sprintf("%s from %s to %s", f.Label, inQuotes(f.Was), inQuotes(f.To)))
	}
	switch {
	case p.CardDo == "add":
		words := "a new card " + p.Card
		if len(changed) > 0 {
			words += " with " + strings.Join(changed, ", ")
		}
		parts = append(parts, words)
	case p.CardDo == "remove":
		parts = append(parts, "the card "+p.Card+" taken away")
	case len(changed) > 0 && p.Card != "":
		parts = append(parts, "in the card "+p.Card+", "+strings.Join(changed, ", "))
	case len(changed) > 0:
		parts = append(parts, strings.Join(changed, ", "))
	}
	if len(p.Asks) > 0 {
		words := "a new " + labels(p.Asks) + " that the member types"
		if p.Card != "" && p.CardDo == "" && len(changed) == 0 {
			words = "in the card " + p.Card + ", " + words
		}
		parts = append(parts, words)
	}
	if p.Switch != "" {
		parts = append(parts, "its switch on this computer turned "+p.Switch)
	}
	return p.Title + ": " + strings.Join(parts, "; ")
}

func inQuotes(text string) string {
	if text == "" {
		return "nothing"
	}
	return `"` + text + `"`
}

// ConnectorProposalView is a proposed change for the page.
type ConnectorProposalView struct {
	store.ConnectorProposal
	// Test says how the connector is tried on this computer once the change
	// is saved: "" not at all, "whole", or card by card (hosttools' Test).
	Test string `json:"test"`
	// Usable says that, once it is saved, the card the change is about (or
	// the connector, for its own fields) is switched on and, a card, has its
	// address: what the change leaves is something to test.
	Usable bool `json:"usable"`
}

func proposalView(p store.ConnectorProposal, test string) ConnectorProposalView {
	return ConnectorProposalView{ConnectorProposal: p, Test: test, Usable: !p.Unusable}
}

// ListConnectorProposals returns the changes the main assistant proposed,
// answered or not, oldest first.
func (a *App) ListConnectorProposals() []ConnectorProposalView {
	tests := map[string]string{}
	for _, c := range a.toolbox().Status().Connectors {
		tests[c.ID] = c.Test
	}
	out := []ConnectorProposalView{}
	for _, p := range a.data().ConnectorProposals() {
		out = append(out, proposalView(p, tests[p.Connector]))
	}
	return out
}

// DeclineConnectorProposal turns a proposed change down.
func (a *App) DeclineConnectorProposal(id string) error {
	release, claimed := a.answerProposal(id)
	if !claimed {
		return errProposalAnswering
	}
	defer release()
	_, ok, err := a.data().UpdateConnectorProposal(id, func(p *store.ConnectorProposal) bool {
		if p.State != store.ProposalWaiting {
			return false
		}
		p.State, p.Ended = store.ProposalDeclined, time.Now()
		return true
	})
	if err == nil && !ok {
		err = errProposalAnswered
	}
	a.emit(evConnectorProposals, a.ListConnectorProposals())
	return err
}

// SaveConnectorProposal carries a proposed change out, as the member saves
// it on its card: typed are the credentials they typed there, by field name.
// They go to the Portal with the change and are kept nowhere else.
//
// A change is what the Portal stores (whose settings the connector uses, and
// its form), then the switch on this computer. Each takes hold as it is done,
// so a proposal is not left saying that all of it waits when part of it is
// done: the Portal's part is stored whole or not at all, or, when the answer
// to the form did not come, the proposal that waits is the form alone
// (saveOnPortal); and when the switch then fails the proposal that waits is
// the switch alone.
func (a *App) SaveConnectorProposal(id string, typed map[string]string) (ConnectorProposalView, error) {
	// One save or decline of a proposal at a time: a second save would read
	// the Portal between the steps of the first, and put back what the first
	// saved.
	release, claimed := a.answerProposal(id)
	if !claimed {
		return ConnectorProposalView{}, errProposalAnswering
	}
	defer release()
	p, ok := a.data().ConnectorProposal(id)
	if !ok || p.State != store.ProposalWaiting {
		return ConnectorProposalView{}, errProposalAnswered
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := a.toolbox()
	// What the Portal said of the save. An answer of any level is a change it
	// stored: "error" is one it could not hand to its own assistants, and one
	// it turns down comes as an error of the call.
	said, onPortal := portalapi.ConnectorSaved{Level: "success"}, p.Mode != "" || changesForm(p)
	if onPortal {
		var err error
		if said, err = a.saveOnPortal(ctx, p, typed); err != nil {
			return ConnectorProposalView{}, err
		}
	}
	if p.Switch != "" {
		if err := m.SetEnabled(p.Connector, p.Switch == "on"); err != nil {
			if !onPortal {
				return ConnectorProposalView{}, err
			}
			// The Portal has its part, and a second save of a card added or
			// taken away would find it done and call the proposal out of
			// date: what waits from here on is the switch. The card it was
			// about stays named, by the name it has now, for the line it ends
			// as and its Test, unless it was taken away.
			_, _, _ = a.data().UpdateConnectorProposal(id, func(x *store.ConnectorProposal) bool {
				if x.CardDo == "remove" {
					x.List, x.Card = "", ""
				}
				for _, f := range x.Fields {
					if f.Name == "name" && x.Card != "" && x.CardDo == "" {
						x.Card = valueText(f.Value)
					}
				}
				x.Mode, x.CardDo, x.Fields, x.Asks, x.KeepsSecret = "", "", nil, nil, false
				x.Message, x.Level = said.Message, said.Level
				return true
			})
			a.emit(evConnectorProposals, a.ListConnectorProposals())
			return ConnectorProposalView{}, fmt.Errorf("the change is saved on the EFP Portal, but the switch on this computer was not turned %s: %w", p.Switch, err)
		}
	}
	p, _, err := a.data().UpdateConnectorProposal(id, func(x *store.ConnectorProposal) bool {
		x.State, x.Ended = store.ProposalSaved, time.Now()
		// The switch that was left of a proposal keeps what the Portal said of the rest.
		if onPortal || x.Level == "" {
			x.Message, x.Level = said.Message, said.Level
		}
		return true
	})
	a.emit(evConnectorProposals, a.ListConnectorProposals())
	test := ""
	for _, c := range m.Status().Connectors {
		if c.ID == p.Connector {
			test = c.Test
		}
	}
	return proposalView(p, test), err
}

// changesForm says whether a proposal changes the connector's form: a card
// of it, or fields.
func changesForm(p store.ConnectorProposal) bool {
	return p.CardDo != "" || len(p.Fields) > 0 || len(p.Asks) > 0
}

// saveOnPortal does the part of a proposal that the Portal stores: whose
// settings the connector uses, and its form. They are two calls, and the
// Portal is left with both or with neither: when the form does not follow
// (it is out of date, the Portal turns it down, the Portal is not reached),
// whose settings the connector uses is put back.
//
// A call whose answer did not come may have been done all the same
// (unanswered). When that is the call of whose settings, they are put back
// as well, which the Portal answers as nothing changed when it was not done.
// When it is the call of the form, they are not: the change may be stored,
// and putting the settings back would set it aside with the member's own of
// before, where a second Save finds it. The proposal is then the form alone,
// and a second Save sends it again.
//
// A proposal that makes the settings the member's own and changes them was
// read against the group's, which were all the Portal showed. The Portal
// makes them the member's own from the group's values, or, when the member
// had settings of their own before, from those: then the change would be
// laid over settings its card did not show, so it is not, and the group's
// are put back.
func (a *App) saveOnPortal(ctx context.Context, p store.ConnectorProposal, typed map[string]string) (portalapi.ConnectorSaved, error) {
	m := a.toolbox()
	if !changesForm(p) {
		return m.SetConnectorMode(ctx, p.Connector, p.Mode)
	}
	// bodyNow lays the change over the form as it is now; same, when given,
	// is what the form's settings have to be for that.
	bodyNow := func(same *connectorForm) (map[string]any, error) {
		form, err := a.readForm(ctx, p.Connector)
		if err != nil {
			return nil, err
		}
		if same != nil && settingsOf(form) != settingsOf(*same) {
			return nil, errOwnFromBefore
		}
		return proposalBody(form, p, typed)
	}
	if p.Mode == "" {
		body, err := bodyNow(nil)
		if err != nil {
			return portalapi.ConnectorSaved{}, err
		}
		return m.SaveConnector(ctx, p.Connector, body)
	}
	before, err := a.readForm(ctx, p.Connector)
	if err != nil {
		return portalapi.ConnectorSaved{}, err
	}
	var same *connectorForm
	if p.Mode == "custom" {
		if before.Mode == "custom" {
			// Made the member's own since it was proposed, or left so by a
			// save that could not be put back: which settings these are is
			// not known here.
			return portalapi.ConnectorSaved{}, fmt.Errorf("%s uses your own settings already: the proposal is out of date", p.Title)
		}
		same = &before
	}
	now := "your own settings now and not your group's defaults"
	if p.Mode == "system" {
		now = "your group's default settings now and not your own"
	}
	switched, err := m.SetConnectorMode(ctx, p.Connector, p.Mode)
	if err != nil && !unanswered(err) {
		return portalapi.ConnectorSaved{}, err
	}
	modeKnown := err == nil
	if modeKnown {
		var body map[string]any
		if body, err = bodyNow(same); err == nil {
			saved, sent := m.SaveConnector(ctx, p.Connector, body)
			if sent == nil {
				return worseAnswer(switched, saved), nil
			}
			if unanswered(sent) {
				_, _, _ = a.data().UpdateConnectorProposal(p.ID, func(x *store.ConnectorProposal) bool {
					if x.State != store.ProposalWaiting {
						return false
					}
					x.Mode = ""
					return true
				})
				a.emit(evConnectorProposals, a.ListConnectorProposals())
				return portalapi.ConnectorSaved{}, fmt.Errorf("%s uses %s, and whether the change was saved is not known (%w). Save again to send it", p.Title, now, sent)
			}
			err = sent
		}
	}
	// In time of its own: the time of the save may be what ran out.
	back, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, undo := m.SetConnectorMode(back, p.Connector, before.Mode); undo != nil {
		// What is known of whose settings the connector uses now.
		uses := "uses"
		if !modeKnown || unanswered(undo) {
			uses = "may use"
		}
		if errors.Is(err, errOwnFromBefore) {
			return portalapi.ConnectorSaved{}, fmt.Errorf("%s has your own settings from before, which are not the group's that this card shows, so the change was not saved; "+
				"but %s %s those settings of yours now: putting the group's back failed. Open its settings to see them", p.Title, p.Title, uses)
		}
		return portalapi.ConnectorSaved{}, fmt.Errorf("the change was not saved (%w), but %s %s %s: putting that back failed. Open its settings to see them", err, p.Title, uses, now)
	}
	if errors.Is(err, errOwnFromBefore) {
		return portalapi.ConnectorSaved{}, fmt.Errorf("%s has your own settings from before, and they are not the group's that this card shows. "+
			"Nothing was changed. Open its settings to make it yours there", p.Title)
	}
	return portalapi.ConnectorSaved{}, err
}

// errOwnFromBefore is a save that made the settings the member's own and got
// back settings of theirs from before, not the group's its card was read
// against.
var errOwnFromBefore = errors.New("the member's own settings from before came back")

// unanswered says whether a change sent to the Portal may have been done
// there although the call failed: no answer came in time, the connection
// broke, or the answer was a server's error, which a proxy between gives as
// well. A change the Portal turned down, or that never reached it, was not.
func unanswered(err error) bool {
	var refused *portalapi.Refusal
	if errors.As(err, &refused) {
		return refused.Code >= 500
	}
	// Not reached: a dial of the Portal or of a proxy on the way to it, the
	// latter with the dial inside it, or a certificate this computer does not
	// trust.
	for e := err; e != nil; e = errors.Unwrap(e) {
		if op, ok := e.(*net.OpError); ok && (op.Op == "dial" || op.Op == "proxyconnect") {
			return false
		}
	}
	var untrusted *tls.CertificateVerificationError
	if errors.As(err, &untrusted) {
		return false
	}
	var lost net.Error
	return errors.As(err, &lost) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, io.ErrUnexpectedEOF)
}

// settingsOf is what a form holds, without how it is laid out: each field's
// value and whether its credential is stored, and the cards of each kind.
// Two forms of one connector hold the same settings when these are equal.
func settingsOf(form connectorForm) string {
	type field struct {
		Value any   `json:"value"`
		Set   *bool `json:"set"`
	}
	held := struct {
		Fields map[string]field      `json:"fields"`
		Cards  map[string][]formCard `json:"cards"`
	}{map[string]field{}, map[string][]formCard{}}
	for _, it := range form.Items {
		switch {
		case it.Kind == "rows":
			held.Cards[it.Name] = it.Rows
		case it.hasValue():
			held.Fields[it.Name] = field{it.Value, it.Set}
		}
	}
	data, _ := json.Marshal(held)
	return string(data)
}

// worseAnswer is the one of the Portal's two answers to a save that the
// member is to read: the one that went less well, the later of two alike.
func worseAnswer(first, second portalapi.ConnectorSaved) portalapi.ConnectorSaved {
	rank := func(level string) int {
		switch level {
		case "error":
			return 2
		case "warning":
			return 1
		}
		return 0
	}
	if rank(first.Level) > rank(second.Level) {
		return first
	}
	return second
}

// proposalBody is what a save sends to the Portal: the form as it is now, as
// the page would send it back, with the proposed change in it. A credential
// left alone is left out, which keeps what is stored.
//
// Every other value goes back as it came, as the connector's page sends it
// (ConnectorForm.tsx, draftOf and sent): also the value of a field of a kind
// this build does not know, and a value of a card that the layout does not
// name. The Portal stores a card as it is sent, so a value left out here
// would be emptied in every card of the connector, whatever the change was.
func proposalBody(form connectorForm, p store.ConnectorProposal, typed map[string]string) (map[string]any, error) {
	type card struct {
		Key    map[string]any `json:"key"`
		Values map[string]any `json:"values"`
	}
	// sent leaves out the credentials that are blank where the Portal said
	// whether one is stored: a blank one sent to a Portal that does not say
	// is how the member empties it, so those go back as they came.
	sent := func(fields []formItem, values map[string]any, said func(name string) bool) map[string]any {
		out := map[string]any{}
		for name, v := range values {
			if f, known := fieldOf(fields, name); known && f.Kind == "secret" && valueText(v) == "" && said(name) {
				continue
			}
			out[name] = v
		}
		return out
	}
	change := func(fields []formItem, values map[string]any) error {
		for _, f := range p.Fields {
			if _, known := fieldOf(fields, f.Name); !known {
				return fmt.Errorf("the connector's form no longer has the field %s: the proposal is out of date", f.Name)
			}
			values[f.Name] = f.Value
			if f.Value == nil {
				values[f.Name] = ""
			}
		}
		for _, f := range p.Asks {
			if text := typed[f.Name]; strings.TrimSpace(text) != "" {
				values[f.Name] = text
			}
		}
		return nil
	}

	values := map[string]any{}
	stated := map[string]bool{}
	for _, it := range form.Items {
		if it.hasValue() {
			values[it.Name] = it.Value
			if it.Value == nil {
				values[it.Name] = "" // a field the Portal gave no value
			}
			stated[it.Name] = it.Set != nil
		}
	}
	rows := map[string][]card{}
	for _, list := range form.lists() {
		cards := []card{}
		for _, row := range list.Rows {
			key := row.Key
			if key == nil {
				key = map[string]any{}
			}
			cards = append(cards, card{Key: key, Values: sent(list.Fields, row.Values, func(name string) bool { _, ok := row.Set[name]; return ok })})
		}
		rows[list.Name] = cards
	}

	if p.Card == "" {
		if err := change(form.Items, values); err != nil {
			return nil, err
		}
	} else {
		at := slices.IndexFunc(form.lists(), func(l formItem) bool { return l.Name == p.List })
		if at < 0 {
			return nil, fmt.Errorf("the connector's form no longer has the cards %s: the proposal is out of date", p.List)
		}
		list := form.lists()[at]
		found := slices.IndexFunc(list.Rows, func(c formCard) bool { return c.name() == p.Card })
		switch {
		case p.CardDo == "add":
			if found >= 0 {
				return nil, fmt.Errorf("there is a card %s now: the proposal is out of date", p.Card)
			}
			fresh := freshCard(list.Fields, p.Card)
			if err := change(list.Fields, fresh); err != nil {
				return nil, err
			}
			rows[list.Name] = append(rows[list.Name], card{Key: map[string]any{}, Values: fresh})
		case found < 0:
			return nil, fmt.Errorf("the card %s is no longer there: the proposal is out of date", p.Card)
		case p.CardDo == "remove":
			rows[list.Name] = slices.Delete(rows[list.Name], found, found+1)
		default:
			if err := change(list.Fields, rows[list.Name][found].Values); err != nil {
				return nil, err
			}
		}
	}
	return map[string]any{
		"values": sent(form.Items, values, func(name string) bool { return stated[name] }),
		"rows":   rows,
	}, nil
}
