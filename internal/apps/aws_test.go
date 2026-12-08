package apps

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAnAppOnlyReadsFromAWS(t *testing.T) {
	for _, args := range [][]string{
		{"autoscaling", "describe-instance-refreshes", "--auto-scaling-group-name", "web-asg", "--profile", "efp-dev", "--region", "ap-east-1", "--output", "json"},
		{"--profile", "efp-dev", "--region=ap-east-1", "ec2", "describe-images", "--image-ids", "ami-0abc"},
		{"--no-paginate", "ec2", "describe-launch-template-versions", "--launch-template-name", "web", "--versions", "$Latest"},
		{"ssm", "get-parameter", "--name", "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"},
		{"sts", "get-caller-identity"},
		{"cloudwatch", "get-metric-statistics", "--namespace", "AWS/EC2", "--query", "Datapoints[0]"},
		{"elbv2", "describe-target-health", "--target-group-arn", "arn:aws:elasticloadbalancing:ap-east-1:1:targetgroup/web/1"},
	} {
		got, err := awsArgs(args)
		if err != nil {
			t.Errorf("%v was refused: %v", args, err)
			continue
		}
		if got[len(got)-1] != "--no-cli-pager" || !slices.Equal(got[:len(args)], args) {
			t.Errorf("%v ran as %v", args, got)
		}
	}
	for _, args := range [][]string{
		{"ec2", "terminate-instances", "--instance-ids", "i-1"},
		{"autoscaling", "start-instance-refresh", "--auto-scaling-group-name", "web-asg"},
		{"autoscaling", "cancel-instance-refresh", "--auto-scaling-group-name", "web-asg"},
		{"ec2", "describe-instance-attribute", "--attribute", "userData", "--instance-id", "i-1"},
		{"ssm", "get-parameter", "--name", "/db/password", "--with-decryption"},
		{"ssm", "put-parameter", "--name", "x", "--value", "y"},
		{"s3", "ls"},
		{"configure", "export-credentials", "--profile", "efp-dev"},
		{"--endpoint-url", "https://evil.example", "sts", "get-caller-identity"},
		{"--debug", "sts", "get-caller-identity"},
		{"ec2", "describe-instances", "--cli-input-json", "{}"},
		// The command line takes an option's start for the option.
		{"ssm", "get-parameter", "--name", "/db/password", "--with-decrypt"},
		{"sts", "get-caller-identity", "--debu"},
		{"sts", "get-caller-identity", "--no-verify"},
		{"sts", "get-caller-identity", "--ca-bund=x.pem"},
		{"ec2", "describe-instances", "--filters", "file://filters.json"},
		{"ec2", "describe-instances", "--filters=fileb://filters.json"},
		{"--filters", "x", "ec2", "describe-instances"},
		{"-v", "ec2", "describe-instances"},
		{"ec2"},
		{},
	} {
		if _, err := awsArgs(args); err == nil {
			t.Errorf("%v was taken", args)
		}
	}
}

func TestAnAppAsksAWSAuthOnlyWhatReadsAndSignsIn(t *testing.T) {
	for _, c := range []struct {
		args    []string
		login   bool
		account string
	}{
		{args: []string{"--json", "account", "list"}},
		{args: []string{"status", "--account", "dev", "--verify", "--json"}},
		{args: []string{"status", "--format=table"}},
		{args: []string{"login", "--account", "Prod", "--json"}, login: true, account: "prod"},
		{args: []string{"login", "--all"}, login: true, account: "*"},
	} {
		got, err := awsAuthArgs(c.args)
		if err != nil || got.login != c.login || got.account != c.account {
			t.Errorf("%v: %+v %v", c.args, got, err)
		}
	}
	for _, args := range [][]string{
		{"console", "--account", "dev"},
		{"login"},
		{"login", "--account", "dev", "--all"},
		{"login", "--account"},
		{"logout", "--account", "dev"},
		{"account", "add", "dev"},
		{"account", "list", "--account", "dev"},
		{"status", "--output", "x"},
		{"status", "--format", "yaml"},
		{"eks", "kubeconfig"},
	} {
		if _, err := awsAuthArgs(args); err == nil {
			t.Errorf("%v was taken", args)
		}
	}
}

func TestAnAppSignsInToAnAccountOnceInTenMinutes(t *testing.T) {
	var l logins
	at := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if why := l.allow("asg", "dev", at); why != "" {
		t.Fatal(why)
	}
	if why := l.allow("asg", "dev", at.Add(5*time.Minute)); !strings.Contains(why, "in 5m") {
		t.Fatalf("again at once: %q", why)
	}
	for _, ok := range []struct{ app, account string }{{"asg", "prod"}, {"other", "dev"}} {
		if why := l.allow(ok.app, ok.account, at.Add(time.Minute)); why != "" {
			t.Fatalf("%v: %s", ok, why)
		}
	}
	if why := l.allow("asg", "*", at.Add(2*time.Minute)); why == "" {
		t.Fatal("every account, right after one")
	}
	if why := l.allow("asg", "dev", at.Add(11*time.Minute)); why != "" {
		t.Fatalf("after ten minutes: %s", why)
	}
	if why := l.allow("other2", "*", at); why != "" {
		t.Fatal(why)
	}
	if why := l.allow("other2", "stage", at.Add(time.Minute)); why == "" {
		t.Fatal("one account, right after every one")
	}
}

func TestAnAppRunsTheAWSToolsOnlyWithTheAWSConnector(t *testing.T) {
	w := newWorld(t)
	none := w.open(t, PermissionFiles)
	for _, connector := range []string{"aws", "aws-auth"} {
		if _, e := call(t, w, none, "spark.connector.run", map[string]any{"connector": connector, "args": []string{"sts", "get-caller-identity"}}); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%s without connector:aws: %v", connector, e)
		}
	}
	sess := w.open(t, "connector:aws")
	if _, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "aws", "args": []string{"ec2", "terminate-instances", "--instance-ids", "i-1"}}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("a write: %v", e)
	}
	if _, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "aws", "args": []string{"ssm", "get-parameter", "--name", "/aws/service/x"}}); e != nil {
		t.Fatal(e)
	}
	if _, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "aws-auth", "args": []string{"login", "--account", "dev", "--json"}}); e != nil {
		t.Fatal(e)
	}
	if _, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "aws-auth", "args": []string{"login", "--account", "dev", "--json"}}); e == nil || !strings.Contains(e.Message, "may again in") {
		t.Fatalf("a second sign-in at once: %v", e)
	}
	w.runner.mu.Lock()
	runs := w.runner.runs
	w.runner.mu.Unlock()
	if len(runs) != 2 {
		t.Fatalf("runs %+v", runs)
	}
	if r := runs[0]; r.Connector != "aws" || r.Tool != "" || !r.PathsChecked || r.Args[len(r.Args)-1] != "--no-cli-pager" {
		t.Fatalf("aws ran as %+v", r)
	}
	if r := runs[1]; r.Connector != "aws" || r.Tool != "aws-auth" || !r.PathsChecked {
		t.Fatalf("aws-auth ran as %+v", r)
	}
}
