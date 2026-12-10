package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/store"
)

// titleApp is an app with three assistants and nothing running: what a
// display name is checked against is the list alone.
func titleApp(t *testing.T) *App {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lead", "hand", "ops"} {
		if err := st.PutAgent(store.Agent{Name: name, Workspace: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	return &App{main: st, hubs: map[string]*chat.Hub{}}
}

// stored is an assistant as the list keeps it.
func stored(t *testing.T, a *App, name string) store.Agent {
	t.Helper()
	agent, ok := a.data().Agent(name)
	if !ok {
		t.Fatalf("no assistant %s", name)
	}
	return agent
}

func TestADisplayNameIsCheckedAndKept(t *testing.T) {
	a := titleApp(t)
	view, err := a.SetAgentTitle("hand", "  账单助手 \t")
	if err != nil || view.Title != "账单助手" || view.Name != "hand" {
		t.Fatalf("set as %+v, %v", view, err)
	}
	if got := stored(t, a, "hand"); got.Title != "账单助手" || len(got.Titles) != 0 {
		t.Fatalf("kept as %+v", got)
	}
	if list := a.ListAgents(); list.Agents[1].Name != "hand" || list.Agents[1].Title != "账单助手" {
		t.Fatalf("listed as %+v", list.Agents[1])
	}

	// What is refused leaves what was kept.
	refused := map[string]string{
		"65 characters":                strings.Repeat("账", maxTitle+1),
		"a line break":                 "账单\n助手",
		"a carriage return":            "账单\r助手",
		"a tab inside":                 "账单\t助手",
		"a control character":          "账单\x07助手",
		"a line separator":             "账单\u2028助手",
		"another assistant's name":     "ops",
		"that name in other case":      " OPS ",
		"the main assistant's name":    "Lead",
		"another one's display name":   "",
		"that display name, otherwise": "",
	}
	if _, err := a.SetAgentTitle("ops", "Ops Helper"); err != nil {
		t.Fatal(err)
	}
	refused["another one's display name"] = "Ops Helper"
	refused["that display name, otherwise"] = "  ops helper "
	for what, title := range refused {
		if _, err := a.SetAgentTitle("hand", title); err == nil {
			t.Errorf("%s was taken: %q", what, title)
		}
	}
	if got := stored(t, a, "hand"); got.Title != "账单助手" || len(got.Titles) != 0 {
		t.Fatalf("a refusal changed what was kept: %+v", got)
	}
	_, err = a.SetAgentTitle("hand", "ops")
	if err == nil || !strings.Contains(err.Error(), `"ops" is the name of another assistant`) {
		t.Fatalf("the refusal of another's name says %v", err)
	}
	_, err = a.SetAgentTitle("hand", "OPS HELPER")
	if err == nil || !strings.Contains(err.Error(), `another assistant is shown as "Ops Helper"`) {
		t.Fatalf("the refusal of another's display name says %v", err)
	}
	if _, err := a.SetAgentTitle("nobody", "Nobody"); err == nil {
		t.Fatal("an assistant that is not there was given a display name")
	}
	// As long as may be, in characters and not in bytes.
	if view, err := a.SetAgentTitle("hand", strings.Repeat("账", maxTitle)); err != nil || view.Title != strings.Repeat("账", maxTitle) {
		t.Fatalf("64 characters: %+v, %v", view, err)
	}

	// Its own name is no display name, and neither is nothing: it is shown by its name.
	if view, err := a.SetAgentTitle("hand", " hand "); err != nil || view.Title != "" || stored(t, a, "hand").Title != "" {
		t.Fatalf("its own name: %+v, %v", view, err)
	}
	if view, err := a.SetAgentTitle("hand", "Hand"); err != nil || view.Title != "Hand" {
		t.Fatalf("its own name in other case is its display name: %+v, %v", view, err)
	}
	if view, err := a.SetAgentTitle("hand", "  "); err != nil || view.Title != "" {
		t.Fatalf("cleared: %+v, %v", view, err)
	}

	// The ones it had before are kept, the latest first, five of them; one
	// it is called again is not among them.
	for _, title := range []string{"one", "two", "three", "four", "five", "six", "seven"} {
		if _, err := a.SetAgentTitle("hand", title); err != nil {
			t.Fatal(err)
		}
	}
	if got := stored(t, a, "hand").Titles; !slices.Equal(got, []string{"six", "five", "four", "three", "two"}) {
		t.Fatalf("the ones it had before: %q", got)
	}
	if _, err := a.SetAgentTitle("hand", "FOUR"); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, a, "hand").Titles; !slices.Equal(got, []string{"seven", "six", "five", "three", "two"}) {
		t.Fatalf("after going back to one: %q", got)
	}
	if _, err := a.SetAgentTitle("hand", ""); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, a, "hand"); got.Title != "" || !slices.Equal(got.Titles, []string{"FOUR", "seven", "six", "five", "three"}) {
		t.Fatalf("after clearing: %+v", got)
	}
	// Nothing else of it changed, and no other assistant.
	if got := stored(t, a, "ops"); got.Title != "Ops Helper" || len(got.Titles) != 0 {
		t.Fatalf("another assistant: %+v", got)
	}
}

// A new assistant is not given a name the member sees another one called:
// the two would look alike in every list.
func TestANewAssistantIsNotNamedAsAnotherIsShown(t *testing.T) {
	a, root := folderApp(t)
	if err := a.data().PutAgent(store.Agent{Name: "billing", Title: "Invoices", Workspace: filepath.Join(root, "billing")}); err != nil {
		t.Fatal(err)
	}
	_, err := a.CreateAgent("invoices", filepath.Join(root, "invoices"), "", store.KitChoice{})
	if err == nil || !strings.Contains(err.Error(), `another assistant is shown as "Invoices"`) {
		t.Fatalf("a new assistant named as another is shown: %v", err)
	}
	if _, made := a.data().Agent("invoices"); made {
		t.Fatal("the refused assistant is in the list")
	}
}

// The main assistant's note names each other assistant by its name and says
// what the member calls it, and says what the member calls the main
// assistant itself. A rename is told at once, without a restart.
func TestTheMainAssistantIsToldWhatTheMemberCallsEach(t *testing.T) {
	a, lead, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	tools := filepath.Join(lead, chat.FolderName, hosttools.ToolsFile)
	note := func() string {
		data, err := os.ReadFile(tools)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := note(); !strings.Contains(got, "- `hand`, for the project folder") || strings.Contains(got, "either name") || strings.Contains(got, "calls you") {
		t.Fatalf("with no display name the note says:\n%s", got)
	}

	if _, err := a.SetAgentTitle("hand", "账单助手"); err != nil {
		t.Fatal(err)
	}
	got := note()
	for _, want := range []string{
		"- `hand` (the member calls it “账单助手”), for the project folder",
		"The member may call an assistant by either name: in commands write the first, as in `efp assistant send hand`.",
		"A name they use that is neither, write as they said it",
		"tell the member that no assistant has that name and ask which one they mean",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("after the rename the note does not say %q:\n%s", want, got)
		}
	}
	out, _, _ := runAssistant(t, a, "lead", "", "list")
	for _, want := range []string{"hand (the member calls it “账单助手”)  ", "in commands write the first, as in `efp assistant send hand`"} {
		if !strings.Contains(out, want) {
			t.Errorf("efp assistant list does not say %q:\n%s", want, out)
		}
	}

	if _, err := a.SetAgentTitle("hand", "发票助手"); err != nil {
		t.Fatal(err)
	}
	if got := note(); !strings.Contains(got, "(the member calls it “发票助手”)") || strings.Contains(got, "账单助手") {
		t.Errorf("after another rename the note says:\n%s", got)
	}
	if _, err := a.SetAgentTitle("hand", ""); err != nil {
		t.Fatal(err)
	}
	if got := note(); !strings.Contains(got, "- `hand`, for the project folder") || strings.Contains(got, "the member calls it") || strings.Contains(got, "either name") {
		t.Errorf("shown by its name again, the note says:\n%s", got)
	}

	// The main assistant itself: it is told what the member calls it, and
	// its one conversation, which Spark named after it, is called so too.
	made, err := a.CreateSession("lead")
	if err != nil || made.Title != "lead" {
		t.Fatalf("its conversation: %+v, %v", made, err)
	}
	if _, err := a.SetAgentTitle("lead", "总管"); err != nil {
		t.Fatal(err)
	}
	if got := note(); !strings.Contains(got, "The member calls you “总管”.") {
		t.Errorf("the main assistant is not told what the member calls it:\n%s", got)
	}
	titleOf := func() string {
		list, err := a.ListSessions("lead")
		if err != nil || len(list.Sessions) != 1 {
			t.Fatalf("its conversations: %+v, %v", list.Sessions, err)
		}
		return list.Sessions[0].Title
	}
	if got := titleOf(); got != "总管" {
		t.Fatalf("its conversation is called %q", got)
	}
	// A name the member gave the conversation stays.
	if err := a.RenameSession("lead", made.ID, "Daily work"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("lead", "大总管"); err != nil {
		t.Fatal(err)
	}
	if got := titleOf(); got != "Daily work" {
		t.Fatalf("the member's name for the conversation became %q", got)
	}
}

// efp assistant send takes an assistant by its name or by what the member
// calls it now, case and spaces aside. One the member called it before is
// refused with what it is called now; one that is neither, with who there is.
func TestEfpAssistantTakesADisplayName(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("hand", "Billing helper"); err != nil {
		t.Fatal(err)
	}
	out, errs, code := runAssistant(t, a, "lead", "Count the invoices of May.\n", "send", "  billing HELPER ", "-")
	if code != 0 {
		t.Fatalf("send by the display name: %d %q", code, errs)
	}
	e := onlyErrand(t, a)
	if e.Agent != "hand" || !strings.Contains(out, "Handed to hand as errand "+e.ID) {
		t.Fatalf("handed to %q, told %q", e.Agent, out)
	}
	waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Over() })

	refusal := func(args ...string) string {
		t.Helper()
		out, errs, code := runAssistant(t, a, "lead", "", args...)
		if code == 0 {
			t.Fatalf("%q was taken: %s", args, out)
		}
		return errs
	}
	// What it was called before.
	if _, err := a.SetAgentTitle("hand", "Invoices"); err != nil {
		t.Fatal(err)
	}
	errs = refusal("send", "Billing helper", "Do it")
	for _, want := range []string{"“Billing helper” is what the member called the assistant hand before; they call it “Invoices” now.", "efp assistant send hand <<'WORDS'"} {
		if !strings.Contains(errs, want) {
			t.Errorf("the refusal of a former display name does not say %q: %s", want, errs)
		}
	}
	if _, err := a.SetAgentTitle("hand", ""); err != nil {
		t.Fatal(err)
	}
	errs = refusal("send", "invoices", "Do it")
	if !strings.Contains(errs, "“invoices” is what the member called the assistant hand before; now they call it by its name.") {
		t.Errorf("the refusal of a former display name, with none now: %s", errs)
	}
	// One that is neither: who there is, with what the member calls each.
	if _, err := a.SetAgentTitle("hand", "Invoices"); err != nil {
		t.Fatal(err)
	}
	errs = refusal("send", "nobody", "Do it")
	for _, want := range []string{`the member has no assistant named "nobody"; they have hand (the member calls it “Invoices”).`,
		"tell them that no assistant has that name and ask which one they mean, rather than choose one yourself"} {
		if !strings.Contains(errs, want) {
			t.Errorf("the refusal of an unknown one does not say %q: %s", want, errs)
		}
	}
	// The main assistant by what the member calls it is the main assistant.
	if _, err := a.SetAgentTitle("lead", "Chief"); err != nil {
		t.Fatal(err)
	}
	if errs := refusal("send", "chief", "Do it"); !strings.Contains(errs, "that is you") {
		t.Errorf("sending to itself by its display name: %s", errs)
	}
	if n := len(a.data().Errands()); n != 1 {
		t.Fatalf("refused commands made errands: %d", n)
	}
}

func TestWhichAssistantAWordMeans(t *testing.T) {
	agents := []store.Agent{{Name: "hand", Title: "Ops", Titles: []string{"Billing"}}, {Name: "ops"}, {Name: "Web"}, {Name: "web"}, {Name: "Docs"}, {Name: "billing"}}
	for word, want := range map[string]string{
		"hand": "hand", " hand ": "hand", "ops": "ops", "OPS": "hand", " ops ": "ops",
		"Web": "Web", "web": "web", "WEB": "", "docs": "Docs", "": "", "nobody": "",
		// What hand was called before is not billing's name in other case:
		// notCalled says what hand is called now. Its exact name is billing's.
		"billing": "billing", "BILLING": "", "ｂｉｌｌｉｎｇ": "",
		// What nameKey puts aside: width, a character that shows nothing.
		"ｏｐｓ": "hand", "O\u200bps": "hand",
	} {
		got, ok := assistantCalled(agents, word)
		if (want == "") == ok || got.Name != want {
			t.Errorf("%q means %q (%v), not %q", word, got.Name, ok, want)
		}
	}
}

func TestANameIsMadeOfTheFolder(t *testing.T) {
	long := strings.Repeat("a", 70)
	for _, c := range []struct {
		folder string
		taken  []string
		want   string
	}{
		{"billing-service_2", nil, "billing-service_2"},
		{"Billing", nil, "Billing"},
		{"billing service", nil, "billing-service"},
		{"  billing   service. ", nil, "billing-service"},
		{"账单", nil, "assistant"},
		{"账单 billing v2", nil, "billing-v2"},
		{"v1.2.3", nil, "v1-2-3"},
		{"---", nil, "assistant"},
		{"café", nil, "caf"},
		{long, nil, long[:folderNameRoom]},
		{long[:folderNameRoom-1] + " x", nil, long[:folderNameRoom-1]},
		{long, []string{long[:folderNameRoom]}, long[:folderNameRoom] + "-2"},
		{"billing", []string{"billing"}, "billing-2"},
		{"billing", []string{"billing", "billing-2", "billing-3"}, "billing-4"},
		{"Billing", []string{"billing"}, "Billing-2"},
		{"billing", []string{"BILLING-2", "Billing"}, "billing-3"},
		{"账单", []string{"assistant"}, "assistant-2"},
		// A display name in other width, or with a character that shows
		// nothing, is the name it looks like.
		{"ops", []string{"ｏｐｓ"}, "ops-2"},
		{"ops", []string{"o\u200bps", "OPS-2"}, "ops-3"},
		// Names Windows keeps for a device, in any case, which no folder of
		// the cache can have, and the word lor runs its agent by.
		{"CON", nil, "CON-2"},
		{"nul", nil, "nul-2"},
		{"Aux", nil, "Aux-2"},
		{"prn", nil, "prn-2"},
		{"com1", nil, "com1-2"},
		{"COM0", nil, "COM0-2"},
		{"lpt9", nil, "lpt9-2"},
		{"COM1调试", nil, "COM1-2"},
		{"aux 资料", nil, "aux-2"},
		{"nul.报表", nil, "nul-2"},
		{"con", []string{"con-2"}, "con-3"},
		{"opencode", nil, "opencode-2"},
		{"OpenCode", nil, "OpenCode-2"},
		// Only the very names.
		{"com10", nil, "com10"},
		{"con-1", nil, "con-1"},
		{"console", nil, "console"},
		{"opencode-billing", nil, "opencode-billing"},
	} {
		got, err := nameFromFolder(c.folder, c.taken)
		if err != nil || got != c.want {
			t.Errorf("%q with %q taken: %q, %v; want %q", c.folder, c.taken, got, err, c.want)
		}
		if !lorica.ValidName(got) {
			t.Errorf("%q made %q, which lor does not take", c.folder, got)
		}
		if store.DeviceName(got) {
			t.Errorf("%q made %q, which Windows keeps for a device", c.folder, got)
		}
	}
	taken := []string{"x"}
	for n := 2; n <= 999; n++ {
		taken = append(taken, "x-"+strconv.Itoa(n))
	}
	if got, err := nameFromFolder("x", taken); err == nil {
		t.Fatalf("every name taken made %q", got)
	}
}

// A new assistant whose name the member did not type is named after its
// folder: not as an assistant Spark has or is shown as, and not as a sandbox
// lor has, which is never taken over. When the folder's name is not the name
// made of it, the member sees the folder's name; a display name they typed
// goes before that, and is checked before anything is made.
func TestANewAssistantIsNamedAfterItsFolder(t *testing.T) {
	a, root := folderApp(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// A sandbox lor has that Spark does not, and an assistant Spark has.
	elsewhere := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.lor().Create(ctx, lorica.CreateOptions{Name: "billing", Workspace: elsewhere}); err != nil {
		t.Fatal(err)
	}
	if err := a.data().PutAgent(store.Agent{Name: "Payments", Title: "Ledger", Workspace: filepath.Join(root, "payments-old")}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ folder, title, name, shown string }{
		// The folder's name is a sandbox's that Spark does not manage: not
		// shown, or two rows would look alike.
		{"billing", "", "billing-2", ""},
		// The folder's name is another assistant's name, or what it is shown as: not shown.
		{"payments", "", "payments-2", ""},
		{"ledger", "", "ledger-2", ""},
		{"docs", "", "docs", ""},
		{"账单 v2", "", "v2", "账单 v2"},
		{"发票", " 发票助手 ", "assistant", "发票助手"},
		{"assistant", "", "assistant-2", ""},
	} {
		view, err := a.CreateAgent("", filepath.Join(root, c.folder), c.title, store.KitChoice{})
		if err != nil || view.Name != c.name || view.Title != c.shown {
			t.Errorf("%q: made %q shown as %q, %v; want %q shown as %q", c.folder, view.Name, view.Title, err, c.name, c.shown)
			continue
		}
		if got := stored(t, a, c.name); got.Title != c.shown || got.Workspace != filepath.Join(root, c.folder) {
			t.Errorf("%q: kept as %+v", c.folder, got)
		}
	}
	// The sandbox lor had is as it was.
	list, err := a.lor().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, sb := range list {
		if sb.Name == "billing" && sb.Fields["workspace"] != "" && sb.Fields["workspace"] != elsewhere {
			t.Fatalf("the sandbox billing was made over again: %+v", sb)
		}
	}
	if _, managed := a.data().Agent("billing"); managed {
		t.Fatal("the sandbox lor had was taken over")
	}

	// A display name that cannot be is refused before anything is made.
	for _, title := range []string{"Ledger", "docs", strings.Repeat("账", maxTitle+1)} {
		if view, err := a.CreateAgent("", filepath.Join(root, "refused"), title, store.KitChoice{}); err == nil {
			t.Errorf("%q was taken as a display name: %+v", title, view)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "refused")); err == nil {
		t.Fatal("a refused assistant's folder was made")
	}
	if names := sandboxes(t, a); strings.Contains(names, "refused") {
		t.Fatalf("a refused assistant's sandbox was made: %s", names)
	}
	// A name typed is taken as it is, and so is a display name typed with it.
	if view, err := a.CreateAgent("typed", filepath.Join(root, "其他"), "", store.KitChoice{}); err != nil || view.Name != "typed" || view.Title != "" {
		t.Fatalf("a typed name: %+v, %v", view, err)
	}
	// The command for a terminal names the sandbox as Spark would.
	if command := a.CreateCommand("", filepath.Join(root, "more", "billing")); !strings.Contains(command, "--name billing-3") {
		t.Fatalf("the command for a terminal: %q", command)
	}
}

// shownTwice says which shown name, as nameKey compares them, two of Spark's
// assistants have; "" when none.
func shownTwice(a *App) string {
	seen := map[string]bool{}
	for _, agent := range a.data().Agents() {
		key := nameKey(shownName(agent))
		if seen[key] {
			return shownName(agent)
		}
		seen[key] = true
	}
	return ""
}

// A sandbox lor lists that Spark does not manage is a row of the list too: a
// new assistant is not shown by its name, an assistant is not renamed to it,
// and it is not added while another assistant is shown by its name. Made
// again over a folder whose sandbox was kept, an assistant is not shown as
// the one it replaces.
func TestNoTwoRowsAreShownByOneName(t *testing.T) {
	a, root := folderApp(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	elsewhere := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.lor().Create(ctx, lorica.CreateOptions{Name: "billing", Workspace: elsewhere}); err != nil {
		t.Fatal(err)
	}

	// Made over a folder named as that sandbox: named and shown otherwise.
	view, err := a.CreateAgent("", filepath.Join(root, "billing"), "", store.KitChoice{})
	if err != nil || view.Name != "billing-2" || view.Title != "" {
		t.Fatalf("made beside the sandbox billing: %+v, %v", view, err)
	}
	if got := stored(t, a, "billing-2"); got.Title != "" {
		t.Fatalf("kept as %+v", got)
	}
	// Renamed to that sandbox's name, in any case: refused.
	for _, title := range []string{"billing", "BILLING", " Billing "} {
		if _, err := a.SetAgentTitle("billing-2", title); err == nil || !strings.Contains(err.Error(), `there is a sandbox named "billing" that Spark does not manage`) {
			t.Errorf("renamed to %q beside the sandbox billing: %v", title, err)
		}
	}
	// A display name typed when it is made: refused too, before anything is made.
	if _, err := a.CreateAgent("", filepath.Join(root, "invoices"), "Billing", store.KitChoice{}); err == nil {
		t.Error("made shown as the sandbox billing")
	}
	if _, err := os.Stat(filepath.Join(root, "invoices")); err == nil {
		t.Error("the refused assistant's folder was made")
	}

	// Removed with its sandbox kept, as the remove dialog has it, and made
	// again over the same folder: the new one has a number and is not shown
	// as the sandbox left behind, which stays as it was.
	docs := filepath.Join(root, "docs")
	if _, err := a.CreateAgent("", docs, "", store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveAgent("docs", false); err != nil {
		t.Fatal(err)
	}
	view, err = a.CreateAgent("", docs, "", store.KitChoice{})
	if err != nil || view.Name != "docs-2" || view.Title != "" {
		t.Fatalf("made again over its folder: %+v, %v", view, err)
	}
	if names := sandboxes(t, a); !strings.Contains(" "+names+" ", " docs ") {
		t.Fatalf("the sandbox that was kept is gone: %s", names)
	}

	// Added while another assistant is shown by that sandbox's name: refused.
	// That one was shown so before the sandbox was there, and lor cannot
	// name a sandbox otherwise.
	if _, _, err := a.data().UpdateAgent("docs-2", func(x *store.Agent) { x.Title = "Scratch" }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.lor().Create(ctx, lorica.CreateOptions{Name: "scratch", Workspace: elsewhere}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AdoptAgent("scratch", elsewhere); err == nil || !strings.Contains(err.Error(), `another assistant is shown as "Scratch"`) {
		t.Fatalf("added while another is shown by its name: %v", err)
	}
	if _, managed := a.data().Agent("scratch"); managed {
		t.Fatal("the refused sandbox is in the list")
	}
	if twice := shownTwice(a); twice != "" {
		t.Fatalf("two assistants are shown as %q", twice)
	}
	// The sandbox billing is still free to be added.
	if _, err := a.AdoptAgent("billing", elsewhere); err != nil {
		t.Fatal(err)
	}
	if twice := shownTwice(a); twice != "" {
		t.Fatalf("two assistants are shown as %q", twice)
	}
}

// When lor cannot list the sandboxes, a display name is checked against
// Spark's assistants only: a rename does not wait on lor.
func TestARenameGoesOnWhenLorCannotList(t *testing.T) {
	a, root := folderApp(t)
	if err := a.data().PutAgent(store.Agent{Name: "hand", Workspace: filepath.Join(root, "hand")}); err != nil {
		t.Fatal(err)
	}
	if err := a.main.SaveSettings(store.Settings{LorPath: filepath.Join(root, "no-lor.exe")}); err != nil {
		t.Fatal(err)
	}
	if view, err := a.SetAgentTitle("hand", "scratch"); err != nil || view.Title != "scratch" {
		t.Fatalf("renamed while lor cannot list: %+v, %v", view, err)
	}
}

// When lor cannot list the sandboxes no name is made, as it may be a
// sandbox's, and the member is told that trying again usually works.
func TestNoNameIsMadeWhenLorCannotList(t *testing.T) {
	a, root := folderApp(t)
	if err := a.main.SaveSettings(store.Settings{LorPath: filepath.Join(root, "no-lor.exe")}); err != nil {
		t.Fatal(err)
	}
	_, err := a.CreateAgent("", filepath.Join(root, "billing"), "", store.KitChoice{})
	if err == nil {
		t.Fatal("a name was made without the list of sandboxes")
	}
	for _, want := range []string{"Spark could not list the sandboxes", "trying again usually works"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "billing")); err == nil {
		t.Error("the folder was made")
	}
}

// A display name is trimmed of spaces before it is compared with the name:
// a folder whose name has a space before it gives the name as it is, and no
// display name.
func TestAFolderNamedWithSpacesGivesNoDisplayName(t *testing.T) {
	a, root := folderApp(t)
	view, err := a.CreateAgent("", filepath.Join(root, " billing"), "", store.KitChoice{})
	if err != nil || view.Name != "billing" || view.Title != "" {
		t.Fatalf("made %+v, %v", view, err)
	}
	if got := stored(t, a, "billing"); got.Title != "" {
		t.Fatalf("kept as %+v", got)
	}
}

// After a Create that failed, the command for a terminal names the sandbox
// as that Create named it: lor may have made it before it failed, and then
// the next free name would be a second sandbox over the folder.
func TestACommandAfterAFailedCreateNamesWhatWasMade(t *testing.T) {
	a, root := folderApp(t)
	billing := filepath.Join(root, "billing")
	t.Setenv("MOCKLOR_RUN_FAILS", "1") // a lor that makes the sandbox and then fails
	if _, err := a.CreateAgent("", billing, "", store.KitChoice{}); err == nil {
		t.Fatal("the stand-in did not fail")
	}
	if names := sandboxes(t, a); !strings.Contains(" "+names+" ", " billing ") {
		t.Fatalf("the stand-in made no sandbox: %s", names)
	}
	command := a.CreateCommand("", billing)
	if !strings.Contains(command, "--name billing") || strings.Contains(command, "billing-2") {
		t.Fatalf("the command after the failure: %q", command)
	}
	// Another folder is named as ever.
	if command := a.CreateCommand("", filepath.Join(root, "more", "billing")); !strings.Contains(command, "--name billing-2") {
		t.Fatalf("the command for another folder: %q", command)
	}
	// Once that sandbox is an assistant, the folder is named anew.
	t.Setenv("MOCKLOR_RUN_FAILS", "")
	if _, err := a.AdoptAgent("billing", billing); err != nil {
		t.Fatal(err)
	}
	if command := a.CreateCommand("", billing); command != "" {
		t.Fatalf("a command for a folder an assistant has: %q", command)
	}
}

// What shows nothing, and what looks like another assistant's name, is no
// display name.
func TestInvisibleAndLookAlikeDisplayNames(t *testing.T) {
	a := titleApp(t)
	for _, title := range []string{
		"ops\u200b",       // a zero-width space
		"\u200b",          // nothing but one
		"o\u200dps",       // a zero-width joiner
		"\u2060",          // a word joiner
		"\ufeffops",       // a byte order mark, which JavaScript trims and Go does not
		"\u00adops",       // a soft hyphen
		"\u202eops",       // a mark of direction
		"ｏｐｓ",             // ops in full width
		"ＯＰＳ",             // and in upper case
		"ops\u3164",       // a Hangul filler after it
		"\u3164",          // nothing but one
		"\u2800",          // a blank of Braille
		"ops\ufe0f",       // a variant mark after it
		"\u0301",          // an accent on nothing
		"ｌｅａｄ",            // another assistant's name in full width
		"\u3000ops\u3000", // ideographic spaces around it are trimmed
	} {
		if _, err := a.SetAgentTitle("hand", title); err == nil {
			t.Errorf("hand may be shown as %q beside ops and lead", title)
		}
	}
	if got := stored(t, a, "hand"); got.Title != "" {
		t.Fatalf("a refusal changed what was kept: %+v", got)
	}
	// é as one character, and as e with an accent: one name.
	if _, err := a.SetAgentTitle("ops", "Café"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("hand", "CAFE\u0301"); err == nil {
		t.Error("hand shown as café written otherwise beside ops shown as café")
	}
	// What is allowed: full-width letters of a name nobody has, an emoji with
	// its variant mark, Chinese.
	for _, title := range []string{"ｈｅｌｐ", "❤️ Team", "账单助手"} {
		if view, err := a.SetAgentTitle("hand", title); err != nil || view.Title != title {
			t.Errorf("%q: %+v, %v", title, view, err)
		}
	}
}

// The page compares names by the same key (nameKey in names.ts); the same
// table is in tools/smoke/names.test.mjs.
func TestNamesAreComparedAsThePageComparesThem(t *testing.T) {
	for in, want := range map[string]string{
		"Billing":         "billing",
		"ｏｐｓ":             "ops",
		"ＯＰＳ":             "ops",
		"Cafe\u0301":      "café",
		"o\u200bp\u2060s": "ops",
		"ops\u3164\ufe0f": "ops",
		"İstanbul":        "istanbul",
		"ΣΑΣ":             "σασ",
		"ﬁle①":            "file1",
		"账单 助手":           "账单 助手",
		"\ufeffops\u00ad": "ops",
	} {
		if got := nameKey(in); got != want {
			t.Errorf("nameKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// What the member calls an assistant is their words, and the model reads them
// between “ and ”: a quote or a backtick in them does not end the quote or
// start code.
func TestADisplayNameIsQuotedForTheModel(t *testing.T) {
	a, lead, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	if _, err := a.SetAgentTitle("hand", "Bills” `run` “x"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("lead", "Boss” “y"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(lead, chat.FolderName, hosttools.ToolsFile))
	if err != nil {
		t.Fatal(err)
	}
	note := string(data)
	for _, want := range []string{"- `hand` (the member calls it “Bills' 'run' 'x”)", "The member calls you “Boss' 'y”."} {
		if !strings.Contains(note, want) {
			t.Errorf("the note does not say %q:\n%s", want, note)
		}
	}
	out, _, _ := runAssistant(t, a, "lead", "", "list")
	if !strings.Contains(out, "hand (the member calls it “Bills' 'run' 'x”)") {
		t.Errorf("efp assistant list says:\n%s", out)
	}
	// Called so before: the refusal quotes both as safely.
	if _, err := a.SetAgentTitle("hand", "Now “z”"); err != nil {
		t.Fatal(err)
	}
	_, errs, code := runAssistant(t, a, "lead", "", "send", "Bills” `run` “x", "Do it")
	if code == 0 || !strings.Contains(errs, "“Bills' 'run' 'x” is what the member called the assistant hand before; they call it “Now 'z'” now.") {
		t.Errorf("the refusal of a former display name: %d %s", code, errs)
	}
	_, errs, _ = runAssistant(t, a, "lead", "", "send", "nobody", "Do it")
	if !strings.Contains(errs, "hand (the member calls it “Now 'z'”)") {
		t.Errorf("the refusal of an unknown one: %s", errs)
	}
}

// A new assistant is not named as another was shown before: a model told
// that name would be sent to the new one without a word.
func TestANewAssistantIsNotNamedAsAnotherWasShown(t *testing.T) {
	a, root := folderApp(t)
	if err := a.data().PutAgent(store.Agent{Name: "hand", Workspace: filepath.Join(root, "hand")}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("hand", "Ops"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("hand", "Bills"); err != nil {
		t.Fatal(err)
	}
	// Nor shown so: the folder's name is what hand was called before.
	view, err := a.CreateAgent("", filepath.Join(root, "ops"), "", store.KitChoice{})
	if err != nil || view.Name != "ops-2" || view.Title != "" {
		t.Fatalf("made %+v, %v", view, err)
	}
	if _, ok := assistantCalled(a.data().Agents(), "Ops"); ok {
		t.Fatal("what hand was called before means an assistant")
	}
	if err := notCalled(a.data().Agents(), "", "Ops"); !strings.Contains(err.Error(), "is what the member called the assistant hand before") {
		t.Fatalf("the refusal: %v", err)
	}
}

// The main assistant's conversation follows renames made while it was not
// connected, once it is connected, and the next rename after that.
func TestTheMainConversationFollowsARenameMadeWhileItWasAway(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	if _, err := a.CreateSession("lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAgentTitle("lead", "Alpha"); err != nil {
		t.Fatal(err)
	}
	titleOf := func() string {
		t.Helper()
		list, err := a.ListSessions("lead")
		if err != nil || len(list.Sessions) != 1 {
			t.Fatalf("its conversations: %+v, %v", list.Sessions, err)
		}
		return list.Sessions[0].Title
	}
	if got := titleOf(); got != "Alpha" {
		t.Fatalf("its conversation is called %q", got)
	}
	// Twice while it is not connected: the conversation still has the
	// display name before the two.
	h.Disconnect()
	for _, title := range []string{"Beta", "Gamma"} {
		if _, err := a.SetAgentTitle("lead", title); err != nil {
			t.Fatal(err)
		}
	}
	connected(t, a, "lead")
	deadline := time.Now().Add(30 * time.Second)
	for titleOf() != "Gamma" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if got := titleOf(); got != "Gamma" {
		t.Fatalf("connected again, its conversation is called %q", got)
	}
	if _, err := a.SetAgentTitle("lead", "Delta"); err != nil {
		t.Fatal(err)
	}
	if got := titleOf(); got != "Delta" {
		t.Fatalf("renamed while connected, its conversation is called %q", got)
	}
}

// Making a sandbox takes minutes. A display name given to another assistant
// meanwhile, in another window, is not shown by two: the new assistant is
// checked as it is written down, and shown by its name.
func TestADisplayNameGivenWhileAnAssistantIsMadeIsNotShownTwice(t *testing.T) {
	a, root := folderApp(t)
	if err := a.data().PutAgent(store.Agent{Name: "other", Workspace: filepath.Join(root, "other")}); err != nil {
		t.Fatal(err)
	}
	was := sandboxMade
	t.Cleanup(func() { sandboxMade = was })
	meanwhile := map[string]string{"assistant": "账单", "typed": "Ledger"}
	sandboxMade = func(name string) {
		if title, ok := meanwhile[name]; ok {
			if _, err := a.SetAgentTitle("other", title); err != nil {
				t.Errorf("the rename meanwhile: %v", err)
			}
			return
		}
		// A rename made before lor listed the new sandbox, which
		// SetAgentTitle would refuse once it does.
		if _, _, err := a.data().UpdateAgent("other", func(x *store.Agent) { x.Title = strings.ToUpper(name) }); err != nil {
			t.Error(err)
		}
	}
	// Shown by the folder's name, which the other one is given meanwhile.
	view, err := a.CreateAgent("", filepath.Join(root, "账单"), "", store.KitChoice{})
	if err != nil || view.Name != "assistant" || view.Title != "" {
		t.Fatalf("made %+v, %v", view, err)
	}
	if twice := shownTwice(a); twice != "" {
		t.Fatalf("two assistants are shown as %q", twice)
	}
	// A display name typed, which the other one is given meanwhile.
	view, err = a.CreateAgent("typed", filepath.Join(root, "typed"), "Ledger", store.KitChoice{})
	if err != nil || view.Title != "" {
		t.Fatalf("made %+v, %v", view, err)
	}
	if twice := shownTwice(a); twice != "" {
		t.Fatalf("two assistants are shown as %q", twice)
	}
	// The name itself, which the other one is shown as meanwhile: not added,
	// and the member is told how to add it.
	_, err = a.CreateAgent("late", filepath.Join(root, "late"), "", store.KitChoice{})
	if err == nil || !strings.Contains(err.Error(), "the sandbox late was made but not added") {
		t.Fatalf("made while another is shown by its name: %v", err)
	}
	if _, managed := a.data().Agent("late"); managed {
		t.Fatal("added while another is shown by its name")
	}
}
