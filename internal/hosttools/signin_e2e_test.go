package hosttools_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
)

// signInEnv says what the directory does with the sign-ins of the stand-in
// aws-auth (signin_test.go).
const signInEnv = "HOSTTOOLS_TEST_SIGNIN"

// directory stands for the company's directory: what it does with a sign-in
// is handed to the stand-in aws-auth each time one is started.
type directory struct {
	mu   sync.Mutex
	does string
}

func (dir *directory) set(does string) {
	dir.mu.Lock()
	dir.does = does
	dir.mu.Unlock()
}

// awsDesk is a desk whose AWS connector is switched on, and the directory
// its sign-ins go to.
func awsDesk(t *testing.T) (*desk, *directory) {
	t.Helper()
	d, dir := newDesk(t), &directory{}
	d.m.StandEnv = func(string) []string {
		dir.mu.Lock()
		defer dir.mu.Unlock()
		return []string{standEnv + "=1", signInEnv + "=" + dir.does}
	}
	d.signIn()
	d.switchOn("aws")
	return d, dir
}

// assistant connects one more assistant to the desk's tools, in a project of
// its own. What it returns asks for a tool the way the assistant's sandbox
// does. limit is how long one call may take; 0 is as long as Spark gives one.
func (d *desk) assistant(name string, limit time.Duration) func(ctx context.Context, argv ...string) hosttools.Answer {
	d.t.Helper()
	workspace := d.t.TempDir()
	runner := &hosttools.Runner{Agent: name, Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Timeout: limit, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	d.t.Cleanup(func() { cancel(); <-done })
	time.Sleep(80 * time.Millisecond) // Run empties the requests folder first; a call made before that is lost
	return func(ctx context.Context, argv ...string) hosttools.Answer {
		answer, err := hosttools.Call(ctx, runner.Folder, argv, "/workspace", nil)
		if err != nil && ctx.Err() == nil {
			d.t.Errorf("%s asked for %v: %v", name, argv, err)
		}
		return answer
	}
}

// signedIn lists the sign-ins the stand-in aws-auth made, as it noted them:
// "in <account>" when one began and "out <account>" when it ended.
func (d *desk) signedIn() []string {
	data, _ := os.ReadFile(filepath.Join(d.data, "tools", "aws", "credentials"))
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// notRun says whether an answer is Spark's own, that the sign-in was not
// run, in all of these words.
func notRun(a hosttools.Answer, words ...string) bool {
	if a.Exit != hosttools.ExitRefused || a.Out != "" || !strings.HasPrefix(a.Err, "efp: aws-auth login") {
		return false
	}
	for _, word := range words {
		if !strings.Contains(a.Err, word) {
			return false
		}
	}
	return true
}

// Two sign-ins write the same credentials file, so an assistant's waits for
// another assistant's, and for the member's own test of an account, as that
// test waits for it. One that waited for as long as a call may take, or
// whose command was interrupted, ends and says so. Nothing else of aws-auth
// waits.
func TestAssistantsSignInToAWSOneAtATime(t *testing.T) {
	d, directory := awsDesk(t)
	one, other, brief := d.assistant("one", 0), d.assistant("other", 0), d.assistant("brief", 300*time.Millisecond)
	ctx := context.Background()

	directory.set("takes:300ms")
	answers := make([]hosttools.Answer, 2)
	var both sync.WaitGroup
	both.Add(2)
	go func() { defer both.Done(); answers[0] = one(ctx, "aws-auth", "login", "--account", "dev", "--json") }()
	go func() { defer both.Done(); answers[1] = other(ctx, "aws-auth", "login", "--account=stage") }()
	both.Wait()
	ran := d.signedIn()
	if answers[0].Exit != 0 || answers[1].Exit != 0 || len(ran) != 4 || ran[0] == ran[2] ||
		ran[1] != "out "+strings.TrimPrefix(ran[0], "in ") || ran[3] != "out "+strings.TrimPrefix(ran[2], "in ") {
		t.Fatalf("two sign-ins at once did not run one after the other: %q\n%+v", ran, answers)
	}

	// The member's test of an account holds the same turn.
	directory.set("")
	release := hosttools.HoldSignIn()
	got := brief(ctx, "aws-auth", "login", "--account", "dev", "--json")
	if !notRun(got, "another sign-in to AWS was still running after 300ms", "Nothing was changed", "Try again when it has ended") {
		t.Errorf("a sign-in whose turn did not come in time: %+v", got)
	}
	interrupted, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	got = one(interrupted, "aws-auth", "login", "--all")
	cancel()
	if got.Exit != hosttools.ExitCancelled || !strings.Contains(got.Err, "the command was interrupted") {
		t.Errorf("a sign-in interrupted while it waited: %+v", got)
	}
	for says, free := range map[string][]string{"arg0=status": {"aws-auth", "status", "--json"}, "arg0=account": {"aws-auth", "account", "list"},
		`"dry_run": true`: {"aws-auth", "login", "--account", "dev", "--dry-run", "--json"}} {
		if got := other(ctx, free...); got.Exit != 0 || !strings.Contains(got.Out, says) {
			t.Errorf("%v waited for the sign-in: %+v", free, got)
		}
	}
	if ran := d.signedIn(); len(ran) != 4 {
		t.Errorf("a sign-in ran out of turn: %q", ran)
	}
	// Neither of them kept the turn: the test gives it back, and the next sign-in runs.
	release()
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Errorf("after the turn was given back: %+v", got)
	}
}

// After a sign-in that aws-auth says was rejected, the next ones to that
// account are not run, whichever assistant asks and however it writes the
// call: each would be one more failed logon at the directory. The model is
// told what happened and what to do. Another account is still signed in to.
func TestASignInTheDirectoryRejectedIsNotTriedAgain(t *testing.T) {
	d, directory := awsDesk(t)
	one, other := d.assistant("one", 0), d.assistant("other", 0)
	ctx := context.Background()
	directory.set("rejects:stage rejects:prod")

	// The first is run, and its answer is aws-auth's own.
	got := one(ctx, "aws-auth", "login", "--account", "stage", "--json")
	if got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("the first sign-in: %+v", got)
	}
	for _, again := range [][]string{{"login", "--account", "stage", "--json"}, {"--json", "login", "--account=Stage"}, {"login", "--account", "stage", "--role", "Admin"}} {
		for name, ask := range map[string]func(context.Context, ...string) hosttools.Answer{"one": one, "other": other} {
			got := ask(ctx, append([]string{"aws-auth"}, again...)...)
			if !notRun(got, `the sign-in to AWS account "stage" was rejected at `, "(aws-auth said: Error: Invalid username or password)",
				"Spark has stopped signing in to that account", "lock the member's directory account", "Nothing was changed",
				"Do not try again: tell the member to check the AWS connector in Spark", "not before ") {
				t.Errorf("%s asked for %v after the rejection: %+v", name, again, got)
			}
		}
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in stage", "out stage"}) {
		t.Fatalf("the rejected sign-in was tried again: %q", ran)
	}

	// Another account, and what does not sign in, go on as before.
	if got := other(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Errorf("another account: %+v", got)
	}
	for _, free := range [][]string{{"aws-auth", "status", "--account", "stage"}, {"aws-auth", "account", "list"}, {"aws-auth", "eks", "kubeconfig", "--account", "stage"}} {
		if got := other(ctx, free...); got.Exit != 0 {
			t.Errorf("%v was held back: %+v", free, got)
		}
	}

	// A rejection is read from the line aws-auth prints when no form is asked for, too.
	got = other(ctx, "aws-auth", "login", "--account", "prod")
	if got.Exit != 0 || !strings.HasPrefix(got.Out, "ok=false code=auth_failed message=") {
		t.Fatalf("a rejected sign-in with no form asked for: %+v", got)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "prod"); !notRun(got, `AWS account "prod" was rejected at `) {
		t.Errorf("after that rejection: %+v", got)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in stage", "out stage", "in dev", "out dev", "in prod", "out prod"}) {
		t.Errorf("ran: %q", ran)
	}

	// What was not run is in the record of what ran, with the reason.
	time.Sleep(100 * time.Millisecond)
	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if err != nil || strings.Count(string(log), `"exit":126,`) != 7 || strings.Count(string(log), `"note":"aws-auth login was not run: the sign-in to AWS account`) != 7 {
		t.Errorf("log (%v):\n%s", err, log)
	}
}

// Sign-ins that waited behind one the directory rejected are not run when
// their turn comes: several pieces of work that all need AWS make one failed
// logon between them, not one each.
func TestSignInsThatWaitedBehindARejectedOneAreNotRun(t *testing.T) {
	d, directory := awsDesk(t)
	directory.set("rejects:* takes:300ms")
	asking := make([]func(context.Context, ...string) hosttools.Answer, 4)
	for i := range asking {
		asking[i] = d.assistant(fmt.Sprintf("errand-%d", i), 0)
	}
	answers := make([]hosttools.Answer, len(asking))
	var all sync.WaitGroup
	for i, ask := range asking {
		all.Add(1)
		go func() {
			defer all.Done()
			answers[i] = ask(context.Background(), "aws-auth", "login", "--account", "dev", "--json")
		}()
	}
	all.Wait()
	rejected, held := 0, 0
	for _, a := range answers {
		switch {
		case a.Exit == 0 && strings.Contains(a.Out, `"code": "auth_failed"`):
			rejected++
		case notRun(a, `the sign-in to AWS account "dev" was rejected at `):
			held++
		}
	}
	if ran := d.signedIn(); rejected != 1 || held != len(asking)-1 || !slices.Equal(ran, []string{"in dev", "out dev"}) {
		t.Fatalf("%d were rejected and %d not run; ran: %q\n%+v", rejected, held, ran, answers)
	}
}

// What aws-auth tells apart from a rejected sign-in is held against nobody:
// the program it signs in with could not be run, it ended without an answer,
// Spark stopped it when its time was up, or the settings have no such
// account. The next sign-in is run.
func TestASignInThatFailedForAnotherReasonIsTriedAgain(t *testing.T) {
	d, directory := awsDesk(t)
	one, brief := d.assistant("one", 0), d.assistant("brief", time.Second)
	ctx := context.Background()
	for _, c := range []struct {
		does    string
		ask     func(context.Context, ...string) hosttools.Answer
		account string
		exit    int
		says    string
	}{
		{"cannot-run", one, "dev", 0, `"code": "execution_failed"`},
		{"crashes", one, "dev", 2, "panic: something broke"},
		{"takes:1m", brief, "dev", hosttools.ExitTimedOut, "aws-auth ran longer than 1s"},
		{"", one, "nowhere", 0, `"code": "account_not_found"`},
	} {
		directory.set(c.does)
		for range 2 {
			if got := c.ask(ctx, "aws-auth", "login", "--account", c.account, "--json"); got.Exit != c.exit || !strings.Contains(got.Out+got.Err, c.says) {
				t.Fatalf("a sign-in while the directory %q: %+v", c.does, got)
			}
		}
		directory.set("")
		if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
			t.Fatalf("the sign-in after the directory %q: %+v", c.does, got)
		}
	}
}

// The member's own test of an account is run whatever the assistants were
// refused, and one that signs in ends the refusal: the member has seen to it.
// A test that fails changes nothing: it leaves a refusal standing, and it
// makes none.
func TestAPassingTestOfTheAccountLetsAssistantsSignInAgain(t *testing.T) {
	d, directory := awsDesk(t)
	one := d.assistant("one", 0)
	ctx := context.Background()
	directory.set("rejects:dev")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("the first sign-in: %+v", got)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); !notRun(got, "the account's Test has passed") {
		t.Fatalf("after the rejection: %+v", got)
	}

	if got, err := d.m.TestCard(ctx, "aws", "dev"); err != nil || got.OK || got.Message != "Error: Invalid username or password" {
		t.Fatalf("the member's test while the directory rejects: %+v %v", got, err)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); !notRun(got) {
		t.Fatalf("after a test that failed: %+v", got)
	}

	directory.set("")
	if got, err := d.m.TestCard(ctx, "aws", "dev"); err != nil || !got.OK {
		t.Fatalf("the member's test once the directory takes the password: %+v %v", got, err)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Fatalf("after the test passed: %+v", got)
	}

	// The member's test of an account that the directory rejects is not held
	// against the assistants: the next sign-in one of them asks for is run.
	directory.set("rejects:stage")
	if got, err := d.m.TestCard(ctx, "aws", "stage"); err != nil || got.OK || got.Message != "Error: Invalid username or password" {
		t.Fatalf("the member's test of an account the directory rejects: %+v %v", got, err)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "stage", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("an assistant's sign-in after the member's test of the account failed: %+v", got)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev", "in dev", "out dev", "in dev", "out dev", "in dev", "out dev",
		"in stage", "out stage", "in stage", "out stage"}) {
		t.Errorf("ran: %q", ran)
	}
}

// The main assistant's test of an account's card (efp connector test) is a
// sign-in an assistant asked for, like its aws-auth login. It is not run
// while Spark has stopped signing in to the account, and says why in words
// for the one who asked for a test; one that the directory rejects stops the
// next sign-ins, whichever way they are asked for. The Test the member
// presses is run all the same.
func TestAnAssistantsTestOfAnAccountIsASignInLikeItsOthers(t *testing.T) {
	d, directory := awsDesk(t)
	one := d.assistant("one", 0)
	ctx := context.Background()
	directory.set("rejects:*")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("the first sign-in: %+v", got)
	}
	got, err := d.m.TestCardForAssistant(ctx, "aws", "dev")
	if err != nil || got.OK || !got.Rejected || !strings.Contains(got.Message, "Do not try again: tell the member to check the AWS connector in Spark") ||
		!strings.HasPrefix(got.Message, `Spark did not run the test, which signs in to the account: the sign-in to AWS account "dev" was rejected at `) {
		t.Fatalf("an assistant's test of the account that was rejected: %+v %v", got, err)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev"}) {
		t.Fatalf("the test of the rejected account was run: %q", ran)
	}

	// Its test of another account is run, and the rejection counts: with two
	// accounts rejected in a row no account is signed in to, for a test or
	// for aws-auth login.
	got, err = d.m.TestCardForAssistant(ctx, "aws", "stage")
	if err != nil || got.OK || !got.Rejected || got.Message != "Error: Invalid username or password" {
		t.Fatalf("an assistant's test of another account: %+v %v", got, err)
	}
	for range 3 {
		for _, account := range []string{"dev", "stage", "prod"} {
			got, err := d.m.TestCardForAssistant(ctx, "aws", account)
			if err != nil || got.OK || !got.Rejected || !strings.Contains(got.Message, "Spark has stopped signing in to any AWS account") {
				t.Errorf("an assistant's test of %s after two accounts were rejected in a row: %+v %v", account, got, err)
			}
		}
	}
	if got := one(ctx, "aws-auth", "login", "--account", "prod", "--json"); !notRun(got, "Spark has stopped signing in to any AWS account") {
		t.Errorf("a sign-in after an assistant's test was rejected: %+v", got)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev", "in stage", "out stage"}) {
		t.Fatalf("ran: %q", ran)
	}
	// Each test that was not run is in the record of what ran, with the reason.
	time.Sleep(100 * time.Millisecond)
	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if not := `"agent":"spark:test","tool":"aws-auth","args":["login","--account=prod","--json"]`; err != nil || strings.Count(string(log), not) != 3 ||
		strings.Count(string(log), `"exit":126,`) != 11 || strings.Count(string(log), `"note":"Spark did not run the test, which signs in to the account: `) != 10 {
		t.Errorf("log (%v):\n%s", err, log)
	}

	// The member's own Test is run whatever the assistants were refused.
	if got, err := d.m.TestCard(ctx, "aws", "prod"); err != nil || got.OK || got.Message != "Error: Invalid username or password" {
		t.Fatalf("the member's test: %+v %v", got, err)
	}
	if ran := d.signedIn(); len(ran) != 6 {
		t.Fatalf("the member's test was not run: %q", ran)
	}
	// Once one of them passes the password is known to be right, and a test
	// an assistant asks for is run again, for an account that was not rejected.
	directory.set("")
	if got, err := d.m.TestCard(ctx, "aws", "dev"); err != nil || !got.OK {
		t.Fatalf("the member's test once the directory takes the password: %+v %v", got, err)
	}
	if got, err := d.m.TestCardForAssistant(ctx, "aws", "prod"); err != nil || !got.OK || got.Rejected {
		t.Errorf("an assistant's test of an account that was not rejected: %+v %v", got, err)
	}
	if got, err := d.m.TestCardForAssistant(ctx, "aws", "stage"); err != nil || got.OK || !strings.Contains(got.Message, "Spark has stopped signing in to that account") {
		t.Errorf("an assistant's test of the account that was rejected, after another's test passed: %+v %v", got, err)
	}
}

// aws-auth finds the account a call means from the connector's settings: by
// its name, its number or its profile, and the default account when none is
// named. Spark finds it the same way, so an account that is asked for in
// another way is still that account, to the refusal and to the test of its
// card that ends it.
func TestAnAccountAskedForInAnotherWayIsStillThatAccount(t *testing.T) {
	d, directory := awsDesk(t)
	one, other := d.assistant("one", 0), d.assistant("other", 0)
	ctx := context.Background()
	d.portal.Reconfigure("aws", map[string]any{"version": 1, "aws": map[string]any{
		"domain": "DEMO", "username": "demo.member", "password": "${EFPD_S1}", "default_account": "Dev",
		"accounts": []map[string]any{
			{"name": "Dev", "account_id": "111111111111", "role": "ADFS-ReadOnly", "profile": "development"},
			{"name": "stage", "account_id": "222222222222", "role": "ADFS-ReadOnly"},
		}}}, map[string]any{"EFPD_S1": "made-up-password"})
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	directory.set("rejects:dev")
	if got := one(ctx, "aws-auth", "login", "--account", "111111111111", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("the first sign-in, by the account's number: %+v", got)
	}
	for _, again := range [][]string{{"login", "--json"}, {"login", "--account", "Development"}, {"login", "--account=dev", "--json"}, {"login", "--account", "111111111111"}} {
		if got := other(ctx, append([]string{"aws-auth"}, again...)...); !notRun(got, `the sign-in to AWS account "dev" was rejected at `, "Spark has stopped signing in to that account") {
			t.Errorf("%v after the account was rejected by its number: %+v", again, got)
		}
	}
	// One account under each of its names is one account: another is signed in to.
	if got := other(ctx, "aws-auth", "login", "--account", "222222222222", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Errorf("another account: %+v", got)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev", "in stage", "out stage"}) {
		t.Fatalf("ran: %q", ran)
	}

	// The test of its card, which names it as the settings do, ends the
	// refusal however the account is asked for.
	directory.set("")
	if got, err := d.m.TestCard(ctx, "aws", "Dev"); err != nil || !got.OK {
		t.Fatalf("the member's test of the card: %+v %v", got, err)
	}
	for _, again := range [][]string{{"login", "--json"}, {"login", "--account", "111111111111", "--json"}} {
		if got := other(ctx, append([]string{"aws-auth"}, again...)...); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
			t.Errorf("%v after the test of the account's card passed: %+v", again, got)
		}
	}
}

// aws-auth signs in before it finds that it does not know the form its
// answer was asked in, and then says nothing of the sign-in. Such a call is
// not run: however often it was tried, Spark could not learn from it that
// the directory rejects the password.
func TestASignInAskedForInAFormAwsAuthDoesNotKnowIsNotRun(t *testing.T) {
	d, directory := awsDesk(t)
	one := d.assistant("one", 0)
	ctx := context.Background()
	directory.set("rejects:*")
	for _, written := range [][]string{{"login", "--account", "dev", "--format", "text"}, {"login", "--all", "--format=xml"}} {
		got := one(ctx, append([]string{"aws-auth"}, written...)...)
		if !notRun(got, "aws-auth does not know --format ", "(it knows table, json and yaml)", "Nothing was changed", "Run it again with --json") {
			t.Errorf("%v: %+v", written, got)
		}
	}
	if ran := d.signedIn(); len(ran) != 0 {
		t.Fatalf("a sign-in whose answer could not have been read was run: %q", ran)
	}
	// In a form it knows the sign-in is run, and what it says is taken note of.
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--format", "table"); got.Exit != 0 || !strings.HasPrefix(got.Out, "ok=false code=auth_failed") {
		t.Fatalf("a sign-in in a form aws-auth knows: %+v", got)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--format", "YAML"); !notRun(got, `the sign-in to AWS account "dev" was rejected at `) {
		t.Errorf("the next sign-in to that account: %+v", got)
	}
}

// A sign-in waits for its turn before Spark looks at the connector's
// settings, so it runs with the settings as they are when its turn comes.
// One that waited while the member changed the password signs in with the
// new one, and is not refused for what the old one did.
func TestASignInRunsWithTheSettingsOfWhenItsTurnCame(t *testing.T) {
	d, directory := awsDesk(t)
	one, other := d.assistant("one", 0), d.assistant("other", 0)
	ctx := context.Background()
	settings := map[string]any{"version": 1, "aws": map[string]any{"domain": "DEMO", "username": "demo.member", "password": "${EFPD_S1}"}}
	d.portal.Reconfigure("aws", settings, map[string]any{"EFPD_S1": "made-up-expired-password"})
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	directory.set("rejects:*")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("the first sign-in: %+v", got)
	}

	release := sync.OnceFunc(hosttools.HoldSignIn())
	defer release()
	waited := make(chan hosttools.Answer, 1)
	go func() { waited <- other(ctx, "aws-auth", "login", "--account", "dev", "--json") }()
	time.Sleep(300 * time.Millisecond) // it waits for its turn by now
	d.portal.Reconfigure("aws", settings, map[string]any{"EFPD_S1": "made-up-new-password"})
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	directory.set("")
	release()
	if got := <-waited; got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Fatalf("a sign-in that waited while the password was changed: %+v", got)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev", "in dev", "out dev"}) {
		t.Errorf("ran: %q", ran)
	}
}

// A rejection belongs to the settings it was made with. When the member has
// changed the AWS connector, were it the password alone or the username
// alone, the next sign-in is run; the same settings read again change nothing.
func TestChangedSettingsLetAssistantsSignInAgain(t *testing.T) {
	d, directory := awsDesk(t)
	one := d.assistant("one", 0)
	ctx := context.Background()
	settings := map[string]any{"version": 1, "aws": map[string]any{"domain": "DEMO", "username": "demo.member", "password": "${EFPD_S1}"}}
	d.portal.Reconfigure("aws", settings, map[string]any{"EFPD_S1": "made-up-expired-password"})
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	directory.set("rejects:*")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("the first sign-in: %+v", got)
	}
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	got := one(ctx, "aws-auth", "login", "--account", "dev", "--json")
	if !notRun(got, "once the member has changed the connector's settings") || strings.Contains(got.Err, "made-up") {
		t.Fatalf("after the same settings were read again: %+v", got)
	}

	d.portal.Reconfigure("aws", settings, map[string]any{"EFPD_S1": "made-up-new-password"})
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	directory.set("")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Fatalf("after the password was changed: %+v", got)
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev", "in dev", "out dev"}) {
		t.Errorf("ran: %q", ran)
	}

	// The username alone: the password, and so every credential, stays as it is.
	directory.set("rejects:*")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("a sign-in the directory rejects again: %+v", got)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); !notRun(got) {
		t.Fatalf("after that rejection: %+v", got)
	}
	renamed := map[string]any{"version": 1, "aws": map[string]any{"domain": "DEMO", "username": "demo.member.2", "password": "${EFPD_S1}"}}
	d.portal.Reconfigure("aws", renamed, map[string]any{"EFPD_S1": "made-up-new-password"})
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	directory.set("")
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Fatalf("after the username was changed: %+v", got)
	}
	if ran := d.signedIn(); len(ran) != 8 {
		t.Errorf("ran: %q", ran)
	}
}

// login --all signs in to every account, so it is not run while one of them
// stands rejected. An account that aws-auth could not sign in to while it
// did sign in to another is that account's own trouble, and holds nothing
// back. A password that is wrong for every account costs two failed logons,
// however many accounts there are and whoever asks: the one --all stops at,
// and one more.
func TestSigningInToEveryAccountIsNotRunWhileOneStandsRejected(t *testing.T) {
	d, directory := awsDesk(t)
	one, other := d.assistant("one", 0), d.assistant("other", 0)
	ctx := context.Background()

	directory.set("rejects:stage")
	for range 2 {
		if got := one(ctx, "aws-auth", "login", "--all", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"partial": true`) {
			t.Fatalf("every account, one of them not signed in to: %+v", got)
		}
	}
	if got := one(ctx, "aws-auth", "login", "--account", "stage", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("that account alone: %+v", got)
	}
	got := other(ctx, "aws-auth", "login", "--all", "--json")
	if !notRun(got, `aws-auth login --all was not run: it signs in to every account, and the sign-in to AWS account "stage" was rejected at `,
		"An account that was not rejected is still signed in to by its name (--account), one at a time") {
		t.Fatalf("every account after one was rejected: %+v", got)
	}
	if got := other(ctx, "aws-auth", "login", "--account", "prod", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Fatalf("an account that was not rejected: %+v", got)
	}
	if ran := d.signedIn(); len(ran) != 2*6+2+2 {
		t.Errorf("ran: %q", ran)
	}

	// The password is wrong for every account.
	d, directory = awsDesk(t)
	one, other = d.assistant("one", 0), d.assistant("other", 0)
	directory.set("rejects:*")
	if got := one(ctx, "aws-auth", "login", "--all", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"aborted": "auth_failed"`) {
		t.Fatalf("every account, the first rejected: %+v", got)
	}
	for _, again := range [][]string{{"login", "--all", "--json"}, {"login", "--all"}, {"login", "--account", "dev"}} {
		if got := other(ctx, append([]string{"aws-auth"}, again...)...); !notRun(got, `AWS account "dev" was rejected at `) {
			t.Fatalf("%v after --all was rejected: %+v", again, got)
		}
	}
	if got := other(ctx, "aws-auth", "login", "--account", "stage", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"code": "auth_failed"`) {
		t.Fatalf("one more account: %+v", got)
	}
	for _, again := range [][]string{{"login", "--account", "prod", "--json"}, {"login", "--json"}, {"login", "--all"}, {"login", "--account", "dev"}} {
		got := one(ctx, append([]string{"aws-auth"}, again...)...)
		if !notRun(got, `the sign-ins to AWS account "dev" and AWS account "stage" were rejected, the last at `,
			"how a wrong, expired or locked password shows", "Spark has stopped signing in to any AWS account", "a Test there has passed") {
			t.Fatalf("%v after two accounts were rejected in a row: %+v", again, got)
		}
	}
	if ran := d.signedIn(); !slices.Equal(ran, []string{"in dev", "out dev", "in stage", "out stage"}) {
		t.Fatalf("ran: %q", ran)
	}

	// A test that passes says the password is right after all: the accounts
	// that were not rejected are signed in to again, the rejected ones wait.
	directory.set("")
	if got, err := d.m.TestCard(ctx, "aws", "stage"); err != nil || !got.OK {
		t.Fatalf("the member's test: %+v %v", got, err)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "prod", "--json"); got.Exit != 0 || !strings.Contains(got.Out, `"authenticated": true`) {
		t.Errorf("an account that was not rejected, after the test passed: %+v", got)
	}
	if got := one(ctx, "aws-auth", "login", "--account", "dev", "--json"); !notRun(got, "Spark has stopped signing in to that account") {
		t.Errorf("the account that was rejected, after another's test passed: %+v", got)
	}
}
