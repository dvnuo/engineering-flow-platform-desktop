package hosttools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// signInEnv says what the directory does with the sign-ins of the stand-in
// aws-auth: "rejects:<account>" (rejects:* for a password that is wrong for
// every account), "takes:<how long>", "cannot-run" (the program it signs in
// with could not be started) and "crashes", in any number.
const signInEnv = "HOSTTOOLS_TEST_SIGNIN"

// awsLoginHelper answers aws-auth login as the tool does: an envelope in the
// form asked for, which says how the sign-in went, and exit code 0 whichever
// way that was. It knows the accounts dev, stage and prod, and two that AWS
// does not confirm; where the settings it is handed list accounts, it finds
// the one that is meant as aws-auth does, by its name, its number or its
// profile, and the default one when none is named. A sign-in leaves a line in
// the credentials file when it begins and another when it ends, which is how
// a test sees what ran and in what order.
func awsLoginHelper(args []string) int {
	account, all, inJSON, dry := "", false, false, false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--all":
			all = true
		case a == "--dry-run":
			dry = true
		case a == "--json":
			inJSON = true
		case a == "--account" && i+1 < len(args):
			i++
			account = args[i]
		case strings.HasPrefix(a, "--account="):
			account = strings.TrimPrefix(a, "--account=")
		}
	}
	var settings struct {
		AWS struct {
			DefaultAccount string `json:"default_account"`
			Accounts       []struct {
				Name      string `json:"name"`
				AccountID string `json:"account_id"`
				Profile   string `json:"profile"`
			} `json:"accounts"`
		} `json:"aws"`
	}
	if data, err := os.ReadFile(os.Getenv("EFP_CONFIG")); err == nil && json.Unmarshal(data, &settings) == nil {
		if account == "" {
			account = settings.AWS.DefaultAccount
		}
		for _, a := range settings.AWS.Accounts {
			if strings.EqualFold(a.Name, account) || a.AccountID == account || (a.Profile != "" && strings.EqualFold(a.Profile, account)) {
				account = strings.ToLower(a.Name)
				break
			}
		}
	}
	rejects, does, takes := map[string]bool{}, map[string]bool{}, time.Duration(0)
	for _, word := range strings.Fields(os.Getenv(signInEnv)) {
		if name, ok := strings.CutPrefix(word, "rejects:"); ok {
			rejects[name] = true
		} else if long, ok := strings.CutPrefix(word, "takes:"); ok {
			takes, _ = time.ParseDuration(long)
		} else {
			does[word] = true
		}
	}
	note := func(line string) {
		if f, err := os.OpenFile(os.Getenv("AWS_SHARED_CREDENTIALS_FILE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(f, line)
			f.Close()
		}
	}
	say := func(envelope map[string]any) int {
		failed, _ := envelope["error"].(map[string]any)
		switch {
		case inJSON:
			out, _ := json.MarshalIndent(envelope, "", "  ")
			fmt.Println(string(out))
		case failed != nil:
			fmt.Printf("ok=false code=%s message=%s\n", failed["code"], failed["message"])
		default:
			fmt.Println("ok=true instance=")
		}
		return 0
	}
	failure := func(code, message string) map[string]any {
		return map[string]any{"code": code, "message": message, "hint": "Run aws-auth account list --json."}
	}
	// signIn is one account's sign-in: what it brought, or why it failed.
	signIn := func(name string) (map[string]any, map[string]any) {
		data := map[string]any{"account": name, "authenticated": true, "verified": true,
			"identity": map[string]any{"arn": "arn:aws:sts::111111111111:assumed-role/ADFS-ReadOnly/demo", "account": "111111111111"}}
		switch name {
		case "dev", "stage", "prod":
		case "stranger":
			data["verified"], data["verify_error"] = false, "credentials belong to account 999999999999, expected 111111111111"
		case "silent":
			data["verified"] = false
			delete(data, "identity")
		default:
			return nil, failure("account_not_found", "No AWS account is named "+name+".")
		}
		note("in " + name)
		defer note("out " + name)
		time.Sleep(takes)
		switch {
		case does["cannot-run"]:
			return nil, failure("execution_failed", "fork/exec adfs-assume: permission denied")
		case rejects[name] || rejects["*"]:
			return nil, failure("auth_failed", "Error: Invalid username or password")
		}
		return data, nil
	}
	if dry {
		return say(map[string]any{"ok": true, "data": map[string]any{"account": account, "authenticated": false, "dry_run": true}})
	}
	if does["crashes"] {
		note("in " + account)
		fmt.Fprintln(os.Stderr, "panic: something broke")
		return 2
	}
	if !all {
		data, failed := signIn(account)
		if failed != nil {
			return say(map[string]any{"ok": false, "error": failed})
		}
		return say(map[string]any{"ok": true, "data": data})
	}
	// Every account in turn, as aws-auth does it: the first rejection ends the
	// run while none has been signed in to.
	results, succeeded, aborted := []map[string]any{}, 0, false
	for _, name := range []string{"dev", "stage", "prod"} {
		data, failed := signIn(name)
		if failed != nil {
			results = append(results, map[string]any{"account": name, "ok": false, "error": failed})
			if aborted = failed["code"] == "auth_failed" && succeeded == 0; aborted {
				break
			}
			continue
		}
		data["ok"] = true
		results = append(results, data)
		succeeded++
	}
	summary := map[string]any{"results": results, "succeeded": succeeded, "failed": len(results) - succeeded, "partial": succeeded > 0 && succeeded < len(results)}
	switch {
	case aborted:
		summary["aborted"] = "auth_failed"
		return say(map[string]any{"ok": false, "data": summary,
			"error": failure("auth_failed", "the first account was rejected; stopped so the same directory password is not retried once per account")})
	case succeeded == 0:
		return say(map[string]any{"ok": false, "data": summary, "error": failure("auth_failed", fmt.Sprintf("all %d accounts failed to authenticate", len(results)))})
	}
	return say(map[string]any{"ok": true, "data": summary})
}

func TestOnlyAwsAuthLoginSignsIn(t *testing.T) {
	for _, c := range []struct {
		args string
		want signIn
	}{
		{"login --account dev --json", signIn{account: "dev"}},
		{"--json login --account=Dev", signIn{account: "dev"}},
		{"login --account=111111111111 --role Admin --profile p --region eu-west-1", signIn{account: "111111111111"}},
		// The value of an option is not the command, wherever it stands.
		{"--format json --config status login --account status", signIn{account: "status"}},
		{"login --all --json", signIn{all: true}},
		{"login --all=true", signIn{all: true}},
		{"login --all=false --account dev", signIn{account: "dev"}},
		{"login", signIn{}}, // the settings' default account
		{"login --dry-run=false --account dev", signIn{account: "dev"}},
		{"LOGIN --account dev", signIn{account: "dev"}},
		// The real aws-auth signed in for each of these, with a program in
		// adfs-assume's place that counted its calls. The last of an option
		// said twice is the one that counts, and nothing after "--" is an option.
		{"login --account dev --dry-run --dry-run=false", signIn{account: "dev"}},
		{"login --account dev --json --help --help=false", signIn{account: "dev"}},
		{"login --account dev -h -h=false", signIn{account: "dev"}},
		{"login --account dev -- --dry-run", signIn{account: "dev"}},
		{"login -- --account dev", signIn{}},
		{"login --account stage --account dev", signIn{account: "dev"}},
		// Before the command, the argument after an option that is not
		// aws-auth's own is taken for that option's value, not for a command.
		{"--verify status login --account dev", signIn{account: "dev"}},
		{"--all status login", signIn{all: true}},
		// A form aws-auth does not know is found only after it has signed in.
		{"login --account dev --format text", signIn{account: "dev", format: "text"}},
		{"login --all --format=xml", signIn{all: true, format: "xml"}},
		{"login --account dev --format yaml --format text", signIn{account: "dev", format: "text"}},
		{"login --account dev --format text --json=false", signIn{account: "dev", format: "text"}},
		{"login --account dev --format JSON", signIn{account: "dev"}},
		{"login --account dev --format text --format yaml", signIn{account: "dev"}},
		{"login --account dev --format text --json", signIn{account: "dev"}},
		{"login --account dev --format=", signIn{account: "dev"}},
	} {
		got, ok := signInAsked(awsAuthTool, strings.Split(c.args, " "))
		if !ok || got != c.want {
			t.Errorf("aws-auth %s: %+v %v, want %+v", c.args, got, ok, c.want)
		}
	}
	for _, args := range []string{
		"status --json", "status --account login", "account list", "eks kubeconfig --account dev --cluster login",
		"auth login --domain D --username u --password-stdin", "auth status", "help login", "schema login", "version", "",
		// Nothing is signed in to by a dry run, nor by asking what login takes.
		"login --account dev --dry-run", "--dry-run login --all", "login --help", "login -h",
		"login --account dev --dry-run=false --dry-run", "login --account dev --help=false -h",
		// Nor by these, which the real aws-auth answered without signing in:
		// "--" before the command, and a command that is an option's value.
		"-- login --account dev", "-- status login --account dev", "--all login", "--help status login --account dev", "status login --account dev",
	} {
		if got, ok := signInAsked(awsAuthTool, strings.Split(args, " ")); ok {
			t.Errorf("aws-auth %s is taken for a sign-in: %+v", args, got)
		}
	}
	// Another tool's login is its own business.
	if _, ok := signInAsked("jira", []string{"login", "--account", "dev"}); ok {
		t.Error("jira login is taken for a sign-in to AWS")
	}
}

// What the real aws-auth printed, each with exit code 0, when it was run
// with a program in adfs-assume's place that failed as the name says.
const (
	awsRejected = `{
  "ok": false,
  "error": {
    "code": "auth_failed",
    "message": "Traceback (most recent call last):\n  File \"adfs_assume.py\", line 212, in main\n    assertion = login(session)\nRuntimeError: Login failed: the username or password is incorrect",
    "hint": "Verify the configured AWS domain, username, password, and the supplied account and role. The sign-in ran in region eu-west-1; it must be a region the account has enabled.",
    "status": 401
  }
}
`
	awsRejectedLine = "ok=false code=auth_failed message=Error: Invalid username or password\n"
	awsRejectedYAML = `ok: false
error:
    code: auth_failed
    message: 'Error: Invalid username or password'
    hint: Verify the configured AWS domain, username, password, and the supplied account and role.
    status: 401

`
	// A directory that could not be reached reads the same but for the message.
	awsUnreachable = `{
  "ok": false,
  "error": {
    "code": "auth_failed",
    "message": "requests.exceptions.ConnectionError: HTTPSConnectionPool(host='sts.corp', port=443): Max retries exceeded",
    "status": 401
  }
}
`
	awsSignedIn = `{
  "ok": true,
  "data": {
    "account": "dev",
    "account_id": "111111111111",
    "authenticated": true,
    "profile": "dev",
    "verified": false,
    "verify_error": "aws CLI is not installed or not on PATH"
  }
}
`
	awsDryRun = `{
  "ok": true,
  "data": {
    "account": "dev",
    "authenticated": false,
    "dry_run": true
  }
}
`
	awsNoProvider = `{
  "ok": false,
  "error": {
    "code": "provider_missing",
    "message": "adfs-assume is not installed or not on PATH",
    "status": 500
  }
}
`
	awsUnknownAccount = `{
  "ok": false,
  "data": {
    "candidates": ["dev", "prod"]
  },
  "error": {
    "code": "unknown_account",
    "message": "account \"nope\" is not in the configured account matrix",
    "status": 400
  }
}
`
	awsAllRejected = `{
  "ok": false,
  "data": {
    "aborted": "auth_failed",
    "failed": 1,
    "partial": false,
    "results": [
      {
        "account": "Dev",
        "account_id": "111111111111",
        "error": {
          "code": "auth_failed",
          "message": "Error: Invalid username or password"
        },
        "ok": false,
        "profile": "dev"
      }
    ],
    "succeeded": 0
  },
  "error": {
    "code": "auth_failed",
    "message": "the first account was rejected; stopped so the same directory password is not retried once per account",
    "status": 401
  }
}
`
	awsAllRejectedLine = "ok=false code=auth_failed message=the first account was rejected; stopped so the same directory password is not retried once per account\n"
	awsAllRejectedYAML = `ok: false
data:
    aborted: auth_failed
    failed: "1"
    results:
        - account: dev
          error:
            code: auth_failed
            message: 'Error: Invalid username or password'
          ok: false
    succeeded: "0"
error:
    code: auth_failed
    message: the first account was rejected; stopped so the same directory password is not retried once per account
    status: 401

`
	// One account signed in to and one not: the password was right.
	awsAllPartly = `{
  "ok": true,
  "data": {
    "failed": 1,
    "partial": true,
    "results": [
      {
        "account": "dev",
        "authenticated": true,
        "ok": true,
        "verified": true
      },
      {
        "account": "prod",
        "error": {
          "code": "auth_failed",
          "message": "Error: role not found"
        },
        "ok": false
      }
    ],
    "succeeded": 1
  }
}
`
	// No account has a role: aws-auth calls the whole auth_failed, and no sign-in was tried.
	awsAllWithoutRoles = `{
  "ok": false,
  "data": {
    "failed": 2,
    "results": [
      {
        "account": "dev",
        "error": {
          "code": "invalid_args",
          "message": "role is not configured for this account"
        },
        "ok": false
      },
      {
        "account": "prod",
        "error": {
          "code": "invalid_args",
          "message": "role is not configured for this account"
        },
        "ok": false
      }
    ],
    "succeeded": 0
  },
  "error": {
    "code": "auth_failed",
    "message": "all 2 accounts failed to authenticate",
    "status": 401
  }
}
`
)

func TestHowASignInEndedIsReadFromWhatAwsAuthPrints(t *testing.T) {
	one, every := signIn{account: "dev"}, signIn{all: true}
	for _, c := range []struct {
		name     string
		asked    signIn
		printed  string
		took     []string
		rejected map[string]string
	}{
		{"a rejected sign-in", one, awsRejected, nil, map[string]string{"dev": "RuntimeError: Login failed: the username or password is incorrect"}},
		{"the same with no form asked for", one, awsRejectedLine, nil, map[string]string{"dev": "Error: Invalid username or password"}},
		{"the same, the reason in several lines", one, "ok=false code=auth_failed message=Traceback (most recent call last):\nRuntimeError: Login failed\n", nil,
			map[string]string{"dev": "RuntimeError: Login failed"}},
		{"the same as YAML", one, awsRejectedYAML, nil, map[string]string{"dev": "Error: Invalid username or password"}},
		// aws-auth does not tell this one from a rejected password, so neither can Spark.
		{"a directory that was not reached", one, awsUnreachable, nil,
			map[string]string{"dev": "requests.exceptions.ConnectionError: HTTPSConnectionPool(host='sts.corp', port=443): Max retries exceeded"}},
		{"a sign-in", one, awsSignedIn, []string{"dev"}, nil},
		{"a sign-in by the account's number", signIn{account: "111111111111"}, awsSignedIn, []string{"111111111111", "dev"}, nil},
		{"a sign-in to the default account", signIn{}, awsSignedIn, []string{"", "dev"}, nil},
		{"a sign-in with no form asked for", one, "ok=true instance=\n", []string{"dev"}, nil},
		{"a dry run", one, awsDryRun, nil, nil},
		{"no program to sign in with", one, awsNoProvider, nil, nil},
		{"an account the settings lack", one, awsUnknownAccount, nil, nil},
		{"no answer", one, "", nil, nil},
		{"an answer that broke off", one, awsRejected[:60], nil, nil},
		{"something else altogether", one, "panic: something broke\n", nil, nil},

		{"every account, the first rejected", every, awsAllRejected, nil, map[string]string{"dev": "Error: Invalid username or password"}},
		{"the same with no form asked for", every, awsAllRejectedLine, nil,
			map[string]string{everyAccount: "the first account was rejected; stopped so the same directory password is not retried once per account"}},
		{"the same as YAML", every, awsAllRejectedYAML, nil,
			map[string]string{everyAccount: "the first account was rejected; stopped so the same directory password is not retried once per account"}},
		{"every account, one of them not signed in to", every, awsAllPartly, []string{"dev"}, nil},
		{"every account, with no form asked for", every, "ok=true instance=\n", nil, nil},
		{"every account, none with a role", every, awsAllWithoutRoles, nil, nil},
	} {
		got := readSignIn(c.asked, c.printed)
		if !slices.Equal(got.took, c.took) || fmt.Sprint(got.rejected) != fmt.Sprint(c.rejected) {
			t.Errorf("%s: took %q, rejected %q; want %q and %q", c.name, got.took, got.rejected, c.took, c.rejected)
		}
	}
}

func TestRejectedSignInsAreTriedAgainAfterHalfAnHour(t *testing.T) {
	start := time.Date(2026, 12, 10, 14, 2, 0, 0, time.Local)
	after := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	rejected := func(account string) signInEnd {
		return signInEnd{rejected: map[string]string{account: "Error: Invalid username or password"}}
	}
	dev, stage, prod := signIn{account: "dev"}, signIn{account: "stage"}, signIn{account: "prod"}

	s := &signIns{}
	s.learn(rejected("dev"), start)
	want := `aws-auth login was not run: the sign-in to AWS account "dev" was rejected at 14:02, 12 minutes ago (aws-auth said: Error: Invalid username or password). ` +
		"Spark has stopped signing in to that account, so that more failed sign-ins do not lock the member's directory account. Nothing was changed. " +
		"Do not try again: tell the member to check the AWS connector in Spark, under Connectors (its username and password; each account's card has a Test, which is the member's to press). " +
		"Spark signs in again once the member has changed the connector's settings or the account's Test has passed, and otherwise not before 14:32. " +
		"`efp aws-auth status` says which accounts are still signed in"
	if got := s.refusal(dev, after(12)); got != want {
		t.Errorf("twelve minutes later the model is told:\n%s\nwant:\n%s", got, want)
	}
	// The main assistant's test of the account's card is that sign-in too,
	// and is told the same in words for what it asked.
	asTest := strings.Replace(want, "aws-auth login was not run: ", "Spark did not run the test, which signs in to the account: ", 1)
	if got := s.refusal(signIn{account: "dev", test: true}, after(12)); got != asTest {
		t.Errorf("a test of the account's card is told:\n%s\nwant:\n%s", got, asTest)
	}
	if got := s.refusal(stage, after(12)); got != "" {
		t.Errorf("another account is refused too: %s", got)
	}
	if got := s.refusal(dev, after(29)); got == "" {
		t.Error("the account is signed in to again before the wait is over")
	}
	if got := s.refusal(dev, after(30)); got != "" {
		t.Errorf("the account is still refused when the wait is over: %s", got)
	}

	// The wait runs from the last rejection: the failed logons Spark makes
	// come at most two together, and then none for half an hour.
	s = &signIns{}
	s.learn(rejected("dev"), start)
	s.learn(rejected("stage"), after(20))
	for _, asked := range []signIn{dev, stage, prod, {}, {all: true}} {
		got := s.refusal(asked, after(45))
		if !strings.Contains(got, `the sign-ins to AWS account "dev" and AWS account "stage" were rejected, the last at 14:22, 25 minutes ago`) ||
			!strings.Contains(got, "stopped signing in to any AWS account") || !strings.Contains(got, "not before 14:52") {
			t.Errorf("%+v after two accounts were rejected in a row: %s", asked, got)
		}
	}
	if got := s.refusal(prod, after(50)); got != "" {
		t.Errorf("half an hour after the last rejection: %s", got)
	}

	// A rejection that comes when the wait of an earlier one is over stands
	// alone: the earlier one is forgotten, and the two do not count as two in
	// a row.
	s = &signIns{}
	s.learn(rejected("dev"), start)
	s.learn(rejected("stage"), after(31))
	if got := s.refusal(stage, after(32)); !strings.Contains(got, "stopped signing in to that account") || !strings.Contains(got, "not before 15:03") {
		t.Errorf("the later rejection: %s", got)
	}
	for _, asked := range []signIn{dev, prod} {
		if got := s.refusal(asked, after(32)); got != "" {
			t.Errorf("%+v after a rejection whose wait was over when the next one came: %s", asked, got)
		}
	}

	// A sign-in in between says the password is right: the two rejected
	// accounts wait, each for its own trouble, and the others do not.
	s = &signIns{}
	s.learn(rejected("dev"), start)
	s.learn(signInEnd{took: []string{"prod"}}, after(1))
	s.learn(rejected("stage"), after(2))
	if got := s.refusal(prod, after(3)); got != "" {
		t.Errorf("an account that was not rejected is refused: %s", got)
	}
	for _, asked := range []signIn{dev, stage} {
		if got := s.refusal(asked, after(3)); !strings.Contains(got, "stopped signing in to that account") {
			t.Errorf("%+v: %s", asked, got)
		}
	}
	if got := s.refusal(signIn{all: true}, after(3)); !strings.Contains(got, "aws-auth login --all was not run: it signs in to every account, and the sign-ins to") ||
		!strings.Contains(got, "stopped signing in to those accounts") || !strings.Contains(got, "by its name (--account)") {
		t.Errorf("every account while two of them stand rejected: %s", got)
	}
	// And a sign-in to a rejected account ends its wait.
	s.learn(signInEnd{took: []string{"dev"}}, after(4))
	if got := s.refusal(dev, after(5)); got != "" {
		t.Errorf("an account that has been signed in to since: %s", got)
	}

	// A login --all that was rejected with no form asked for names no account.
	// It is not run again, and the model is told so in words of its own; an
	// account is still signed in to by its name.
	every := signIn{all: true}
	s = &signIns{}
	s.learn(readSignIn(every, awsAllRejectedLine), start)
	want = "aws-auth login --all was not run: it signs in to every account, and the sign-in to the first account that login --all tried was rejected at 14:02, 12 minutes ago " +
		"(aws-auth said: the first account was rejected; stopped so the same directory password is not retried once per account). " +
		"Spark has stopped running login --all, so that more failed sign-ins do not lock the member's directory account. Nothing was changed. " +
		"Do not try again: tell the member to check the AWS connector in Spark, under Connectors (its username and password; each account's card has a Test, which is the member's to press). " +
		"Spark signs in again once the member has changed the connector's settings or a Test of any account has passed, and otherwise not before 14:32. " +
		"An account is still signed in to by its name (--account), one at a time. " +
		"`efp aws-auth status` says which accounts are still signed in"
	if got := s.refusal(every, after(12)); got != want {
		t.Errorf("after a login --all that named no account the model is told:\n%s\nwant:\n%s", got, want)
	}
	for _, asked := range []signIn{dev, stage, {}} {
		if got := s.refusal(asked, after(12)); got != "" {
			t.Errorf("%+v after a login --all that named no account: %s", asked, got)
		}
	}
	// A sign-in to any account says the password is right, as the refusal
	// promises: login --all is run again.
	s.learn(signInEnd{took: []string{"prod"}}, after(13))
	if got := s.refusal(every, after(14)); got != "" {
		t.Errorf("login --all after an account was signed in to: %s", got)
	}
	// One more rejection in a row with it is the password.
	s = &signIns{}
	s.learn(readSignIn(every, awsAllRejectedLine), start)
	s.learn(rejected("dev"), after(1))
	for _, asked := range []signIn{stage, every} {
		if got := s.refusal(asked, after(2)); !strings.Contains(got, `the sign-ins to the first account that login --all tried and AWS account "dev" were rejected, the last at 14:03`) ||
			!strings.Contains(got, "stopped signing in to any AWS account") {
			t.Errorf("%+v after login --all and one more account were rejected: %s", asked, got)
		}
	}
}

// awsSettings are settings of the AWS connector as the Portal hands them
// over: an account with a profile of its own that is the default one, one
// without, one that has only a number, and one that is switched off.
const awsSettings = `{"version": 1, "aws": {"domain": "DEMO", "username": "demo.member", "password": "${EFPD_S1}", "default_account": "Dev",
	"accounts": [
		{"name": "Dev", "account_id": "111111111111", "role": "ADFS-ReadOnly", "profile": "development"},
		{"name": "stage", "account_id": "222222222222", "role": "ADFS-ReadOnly"},
		{"name": "", "account_id": "555555555555", "role": "ADFS-ReadOnly"},
		{"name": "asleep", "account_id": "444444444444", "role": "ADFS-ReadOnly", "enabled": false}]}}`

// aws-auth takes an account by its name, its number or its profile, and the
// default one when none is named; a failed sign-in's answer names none. So
// what is asked for is brought to one name before it is kept or looked up:
// an account that was tried under two of its names is one rejected account,
// which leaves the others free, and the passing test of its card ends what
// stands against it under any of them.
func TestAnAccountIsTheSameAccountUnderEachOfItsNames(t *testing.T) {
	under := func(settings string) *signIns { return signInsUnder(Connector{Config: []byte(settings)}) }
	for asked, want := range map[string]string{
		"": "dev", "dev": "dev", "111111111111": "dev", "development": "dev",
		"stage": "stage", "222222222222": "stage",
		"555555555555": "555555555555",
		// What the settings do not have, or have switched off, stays as it was asked for.
		"asleep": "asleep", "444444444444": "444444444444", "999999999999": "999999999999", "nowhere": "nowhere", everyAccount: everyAccount,
	} {
		if got := under(awsSettings).named(asked); got != want {
			t.Errorf("%q is kept as %q, want %q", asked, got, want)
		}
	}
	// With no default account named, the only account is the one meant; of
	// several, none is.
	only := `{"aws": {"accounts": [{"name": "Prod", "account_id": "333333333333"}, {"name": "asleep", "account_id": "444444444444", "enabled": false}]}}`
	several := `{"aws": {"accounts": [{"name": "dev", "account_id": "111111111111"}, {"name": "prod", "account_id": "333333333333"}]}}`
	for settings, want := range map[string]string{only: "prod", several: "", "": "", `{"aws": {"default_account": "gone", "accounts": [{"name": "dev"}]}}`: ""} {
		if got := under(settings).named(""); got != want {
			t.Errorf("no account named under %s is kept as %q, want %q", settings, got, want)
		}
	}

	start := time.Date(2026, 12, 10, 14, 2, 0, 0, time.Local)
	names := []signIn{{}, {account: "dev"}, {account: "111111111111"}, {account: "development"}}
	// Rejected as the default account, then again by its name: one account.
	s := under(awsSettings)
	s.learn(readSignIn(signIn{}, awsRejected), start)
	s.learn(readSignIn(signIn{account: "dev"}, awsRejected), start.Add(time.Minute))
	for _, asked := range names {
		if got := s.refusal(asked, start.Add(2*time.Minute)); !strings.Contains(got, `the sign-in to AWS account "dev" was rejected at 14:03`) ||
			!strings.Contains(got, "stopped signing in to that account") {
			t.Errorf("%+v after the account was rejected under two of its names: %s", asked, got)
		}
	}
	if got := s.refusal(signIn{account: "stage"}, start.Add(2*time.Minute)); got != "" {
		t.Errorf("another account, after one account was rejected under two of its names: %s", got)
	}
	// Rejected under each of its names in turn: the test of its card, which
	// asks for it by its name, ends it.
	for _, rejected := range names {
		s := under(awsSettings)
		s.learn(readSignIn(rejected, awsRejected), start)
		s.learn(signInEnd{took: readSignIn(signIn{account: "dev", test: true}, awsSignedIn).took}, start.Add(time.Minute))
		for _, asked := range names {
			if got := s.refusal(asked, start.Add(2*time.Minute)); got != "" {
				t.Errorf("%+v after the account was rejected as %+v and its test passed: %s", asked, rejected, got)
			}
		}
	}
}

// A sign-in that waits for its turn ends when the command that asked for it
// is gone, and when the assistant is disconnected from Spark: neither waits
// for as long as a call may take, and Spark is not kept from closing.
func TestASignInThatWaitsEndsWhenNobodyWaitsForIt(t *testing.T) {
	signInTurn <- struct{}{}
	defer func() { <-signInTurn }()
	g := newRig(t)
	g.runner.Silence = 300 * time.Millisecond
	g.start()
	requests := filepath.Join(g.folder, RequestsDir)
	ask := func(id string, alive bool) string {
		tmp, req := filepath.Join(requests, "."+id), filepath.Join(requests, id)
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(tmp, "argv"), []byte("aws-auth\x00login\x00--account\x00dev\x00"), 0o644)
		_ = os.WriteFile(filepath.Join(tmp, "cwd"), []byte("/workspace\n"), 0o644)
		if alive {
			_ = os.WriteFile(filepath.Join(tmp, "alive"), []byte("0\n"), 0o644)
		}
		if err := os.Rename(tmp, req); err != nil {
			t.Fatal(err)
		}
		return req
	}
	ended := func(n int) []Record {
		deadline := time.Now().Add(5 * time.Second)
		for len(g.records()) < n && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		return g.records()
	}

	// A request whose command wrote one sign of life and was then killed.
	ask("1700000000-7-0a0b0c0d", true)
	log := ended(1)
	if len(log) != 1 || log[0].Exit != ExitCancelled || !strings.Contains(log[0].Note, "is gone") {
		t.Fatalf("a sign-in whose command is gone, while it waited: %+v", log)
	}

	// One that still waits when the assistant is disconnected.
	req := ask("1700000001-7-0a0b0c0d", false)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(req, "ack")); err == nil {
			break
		}
	}
	time.Sleep(100 * time.Millisecond) // it is waiting for the turn by now
	g.stop()
	select {
	case <-g.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the assistant was disconnected, and a sign-in that waits for its turn keeps Spark waiting")
	}
	log = g.records()
	if len(log) != 2 || log[1].Exit != ExitCancelled || !strings.Contains(log[1].Note, "disconnected from Spark") {
		t.Fatalf("a sign-in that waited when the assistant was disconnected: %+v", log)
	}
}
