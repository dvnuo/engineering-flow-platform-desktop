package mocktool

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The AWS connector's tools in demo mode: aws-auth with three accounts that
// are signed in, its console link (written to --output only when Spark asked
// for it; the console page, unsigned), and the AWS command line's answers for an Auto Scaling group whose
// instance refresh is halfway (examples/apps/asg-refresh-check).

// AWSPasswordEnv names the variable that says what the demo's directory does
// with the AWS connector's password: with "rejected" in it, every sign-in to
// an account is answered as aws-auth answers one the directory rejected. The
// tests of what Spark does then set it; the demo never does.
const AWSPasswordEnv = "SPARK_DEMO_AWS_PASSWORD"

// AWSFailAccountEnv names an account of the demo's whose sign-in finds no
// role. login --all signs in to the others and answers ok, as aws-auth does
// when one account fails, and aws-auth writes its own log of that account.
// The tests set it; the demo never does.
const AWSFailAccountEnv = "SPARK_DEMO_AWS_FAIL_ACCOUNT"

// AWSOtherRunEnv, set, makes the stand-in write a log of its own as another
// aws-auth that ran at the same time would, under another process id, next
// to each of its own. The tests set it; the demo never does.
const AWSOtherRunEnv = "SPARK_DEMO_AWS_OTHER_RUN"

var demoAccounts = []obj{
	{"name": "dev", "account_id": "111111111111", "profile": "efp-dev", "regions": []string{"ap-east-1"}, "enabled": true},
	{"name": "stage", "account_id": "222222222222", "profile": "efp-stage", "regions": []string{"ap-east-1"}, "enabled": true},
	{"name": "prod", "account_id": "333333333333", "profile": "efp-prod", "regions": []string{"ap-east-1"}, "enabled": true},
}

func awsAuth(args []string, has func(...string) bool, say func(any) int, fail func(code, message string) int) (int, bool) {
	switch {
	case has("account", "list"):
		return say(obj{"accounts": demoAccounts}), true
	case has("status"):
		// As aws-auth status says it: a profile for each account, present and not expired.
		list := []obj{}
		for _, a := range demoAccounts {
			if want := flag(args, "account"); want == "" || want == a["name"] {
				list = append(list, obj{"profile": a["profile"], "account": a["name"], "account_id": a["account_id"], "region": "ap-east-1",
					"present": true, "source": "credentials", "expired": false, "seconds_remaining": 3000,
					"expires_at": time.Now().Add(50 * time.Minute).UTC().Format(time.RFC3339)})
			}
		}
		return say(obj{"provider": "adfs", "profiles": list, "present_count": len(list), "expired_count": 0}), true
	case has("login"):
		// As aws-auth login says it: signed in, and who AWS says that is; or,
		// where a test made the demo's directory reject the password, what
		// aws-auth says of a sign-in that was rejected.
		if hasFlag(args, "all") {
			results := []obj{}
			for _, a := range demoAccounts {
				if a["name"] == os.Getenv(AWSFailAccountEnv) {
					authLog(args, noRoleSignIn(a["profile"].(string), a["account_id"].(string)))
					results = append(results, obj{"account": a["name"], "account_id": a["account_id"], "authenticated": false,
						"error": obj{"code": "no_role", "message": "The sign-in page offered no role for this account."}})
					continue
				}
				results = append(results, obj{"account": a["name"], "account_id": a["account_id"], "profile": a["profile"],
					"authenticated": true, "verified": true})
			}
			return say(obj{"results": results}), true
		}
		want := flag(args, "account")
		for _, a := range demoAccounts {
			if want == a["name"] || want == a["account_id"] {
				if os.Getenv(AWSPasswordEnv) == "rejected" {
					authLog(args, rejectedSignIn(a["profile"].(string), a["account_id"].(string)))
					return fail("auth_failed", "Error: Invalid username or password"), true
				}
				id := a["account_id"].(string)
				return say(obj{"account": a["name"], "account_id": id, "profile": a["profile"], "role": "ADFS-ReadOnly", "signed_in": true,
					"authenticated": true, "verified": true,
					"identity": obj{"arn": "arn:aws:sts::" + id + ":assumed-role/ADFS-ReadOnly/demo.member", "account": id}}), true
			}
		}
		return fail("account_not_found", fmt.Sprintf("No AWS account is named %s: the demo's aws-auth knows dev, stage and prod.", want)), true
	case has("console"):
		if os.Getenv("EFP_AWS_CONSOLE_SIGNIN") != "1" {
			return fail("console_not_here", "aws-auth console is run only by the desktop app"), true
		}
		account, out := flag(args, "account"), flag(args, "output")
		if account == "" || out == "" {
			return fail("usage", "name --account and --output"), true
		}
		region := flag(args, "region")
		if region == "" {
			region = "ap-east-1"
		}
		destination := flag(args, "destination")
		if destination == "" {
			destination = "https://" + region + ".console.aws.amazon.com/console/home?region=" + region
		}
		// The demo has no token for AWS's sign-in to take, and sends none: its
		// link is the console page itself, which asks to sign in.
		if err := os.WriteFile(out, []byte(destination), 0o600); err != nil {
			return fail("output_failed", err.Error()), true
		}
		return say(obj{"account": account, "region": region, "destination": destination, "output": out,
			"expires_at": time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339)}), true
	}
	return 0, false
}

// AuthLogVar names the folder where aws-auth writes its own full log of each
// command that fails. aws-auth reads it before ToolLogVar; Spark sets both,
// and adds what is written there to the log of the run
// (internal/hosttools/runlog.go).
const AuthLogVar = "AWS_AUTH_LOG_DIR"

// ToolLogVar names the folder where every tool writes its own full log of
// each command that fails.
const ToolLogVar = "EFP_TOOL_LOG_DIR"

// authLog writes aws-auth's own log of a command that failed, as aws-auth
// does: the whole of what the sign-in said, of which the envelope keeps the
// first 1000 characters.
func authLog(args []string, said string) {
	dir := os.Getenv(AuthLogVar)
	if dir == "" {
		dir = os.Getenv(ToolLogVar)
	}
	text := "aws-auth log, format 1\naws-auth " + strings.Join(args, " ") + "\n" + said
	when := toolLog(dir, "aws-auth", args, os.Getpid(), text)
	if when != "" && os.Getenv(AWSOtherRunEnv) != "" {
		writeToolLog(dir, fmt.Sprintf("aws-auth-%s-status-%d", when, os.Getpid()+1),
			"aws-auth log, format 1\naws-auth status --json\nanother aws-auth's log\n")
	}
}

// toolLog writes a tool's own log of a command into dir as the tools do,
// named <tool>-<UTC time>-<command>-<pid>.log, and returns the time in the
// name; "" when dir is not set.
func toolLog(dir, tool string, args []string, pid int, text string) string {
	if dir == "" {
		return ""
	}
	var command []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			if len(command) > 0 {
				break
			}
			continue // a flag before the command, as in --json auth test
		}
		command = append(command, a)
	}
	when := time.Now().UTC().Format("20060102T150405.000Z")
	writeToolLog(dir, fmt.Sprintf("%s-%s-%s-%d", tool, when, strings.Join(command, "-"), pid), text)
	return when
}

// writeToolLog writes one of a tool's own logs as base.log, or base-2.log
// and on when that name is taken.
func writeToolLog(dir, base, text string) {
	for n := 1; n < 100; n++ {
		name := base + ".log"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.log", base, n)
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			continue
		}
		_, _ = f.WriteString(text)
		_ = f.Close()
		return
	}
}

// noRoleSignIn is what adfs-assume says, in the demo, of an account the
// sign-in page offered no role for.
func noRoleSignIn(profile, account string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "adfs-assume --profile %s --account %s --region ap-east-1\n", profile, account)
	b.WriteString("[demo] The sign-in page answered with the roles of 111111111111 and 333333333333\n")
	fmt.Fprintf(&b, "[demo] No role of the sign-in page is in account %s\n", account)
	b.WriteString("adfs_assume.errors.NoRole: the sign-in page offered no role for this account\n")
	return b.String()
}

// rejectedSignIn is what adfs-assume says, in the demo, of a sign-in the
// company's directory rejected: longer than the envelope keeps.
func rejectedSignIn(profile, account string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "adfs-assume --profile %s --account %s --region ap-east-1\n", profile, account)
	b.WriteString("[demo] Opening https://sts.demo.example/adfs/ls/IdpInitiatedSignOn.aspx?loginToRp=urn:amazon:webservices\n")
	b.WriteString("[demo] The sign-in page answered 200 with a form: posting the user name and the password\n")
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&b, "[demo] Step %02d of the directory's answer: no SAML assertion yet, the form asks again\n", i)
	}
	b.WriteString("Traceback (most recent call last):\n")
	b.WriteString("  File \"adfs_assume/cli.py\", line 214, in main\n")
	b.WriteString("  File \"adfs_assume/saml.py\", line 88, in assertion\n")
	b.WriteString("adfs_assume.errors.SignInRejected: the directory said: Invalid username or password\n")
	b.WriteString("Error: Invalid username or password\n")
	return b.String()
}

// awsWords are the service and the command of an AWS command line: the first
// two words that are not an option or an option's value.
func awsWords(args []string) []string {
	plain := map[string]bool{"--no-cli-pager": true, "--no-paginate": true, "--no-cli-auto-prompt": true}
	var words []string
	for i := 0; i < len(args) && len(words) < 2; i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			if !strings.Contains(a, "=") && !plain[a] {
				i++ // its value
			}
			continue
		}
		words = append(words, a)
	}
	return words
}

// awsCLI answers the AWS command line in its own form: plain JSON.
func awsCLI(words []string, stdout, stderr io.Writer) int {
	print := func(v any) int {
		out, _ := json.MarshalIndent(v, "", "    ")
		fmt.Fprintln(stdout, string(out))
		return 0
	}
	started := time.Now().Add(-12 * time.Minute).UTC().Format(time.RFC3339)
	switch strings.Join(words, " ") {
	case "sts get-caller-identity":
		return print(obj{"UserId": "AROADEMO:demo", "Account": "111111111111", "Arn": "arn:aws:sts::111111111111:assumed-role/Demo/demo"})
	case "autoscaling describe-instance-refreshes":
		return print(obj{"InstanceRefreshes": []obj{{
			"InstanceRefreshId": "08b91cf7-8fa6-48af-b6a6-d227f40f1b9b", "AutoScalingGroupName": "web-asg",
			"Status": "InProgress", "StatusReason": "Waiting for instances to warm up before continuing.",
			"StartTime": started, "PercentageComplete": 50, "InstancesToUpdate": 2,
			"DesiredConfiguration": obj{"LaunchTemplate": obj{"LaunchTemplateName": "web", "Version": "7"}},
		}}})
	case "autoscaling describe-auto-scaling-groups":
		return print(obj{"AutoScalingGroups": []obj{{
			"AutoScalingGroupName": "web-asg", "DesiredCapacity": 4, "MinSize": 2, "MaxSize": 6,
			"LaunchTemplate": obj{"LaunchTemplateName": "web", "Version": "7"},
			"Instances": []obj{
				{"InstanceId": "i-0aaa1111", "LifecycleState": "InService", "HealthStatus": "Healthy", "LaunchTemplate": obj{"Version": "7"}},
				{"InstanceId": "i-0aaa2222", "LifecycleState": "InService", "HealthStatus": "Healthy", "LaunchTemplate": obj{"Version": "7"}},
				{"InstanceId": "i-0bbb3333", "LifecycleState": "InService", "HealthStatus": "Healthy", "LaunchTemplate": obj{"Version": "6"}},
				{"InstanceId": "i-0bbb4444", "LifecycleState": "Pending", "HealthStatus": "Healthy", "LaunchTemplate": obj{"Version": "7"}},
			},
		}}})
	case "ec2 describe-launch-template-versions":
		return print(obj{"LaunchTemplateVersions": []obj{{"LaunchTemplateName": "web", "VersionNumber": 7,
			"LaunchTemplateData": obj{"ImageId": "ami-0demo2026120800001", "InstanceType": "t3.medium"}}}})
	case "ec2 describe-images":
		return print(obj{"Images": []obj{{"ImageId": "ami-0demo2026120800001", "Name": "web-golden-2026-12-08", "CreationDate": "2026-12-08T02:00:00.000Z"}}})
	case "autoscaling describe-scaling-activities":
		return print(obj{"Activities": []obj{{"ActivityId": "a1", "Description": "Launching a new EC2 instance: i-0bbb4444",
			"StatusCode": "InProgress", "StartTime": started, "Cause": "At 2026-12-08T16:00:00Z an instance was launched in response to an instance refresh."}}})
	}
	fmt.Fprintln(stderr, "\naws: [demo] no made-up answer for: aws "+strings.Join(words, " "))
	return 254
}
