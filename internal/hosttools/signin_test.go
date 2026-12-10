package hosttools

import (
	"encoding/json"
	"fmt"
	"os"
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
// does not confirm. A sign-in leaves a line in the credentials file when it
// begins and another when it ends, which is how a test sees what ran and in
// what order.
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
		"Do not try again: tell the member to check the AWS connector in Spark, under Connectors (its username and password, and the account's card, which has a Test). " +
		"Spark signs in again once the member has changed the connector's settings or the account's Test has passed, and otherwise not before 14:32. " +
		"`efp aws-auth status` says which accounts are still signed in"
	if got := s.refusal(dev, after(12)); got != want {
		t.Errorf("twelve minutes later the model is told:\n%s\nwant:\n%s", got, want)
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
}
