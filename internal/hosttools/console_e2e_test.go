package hosttools_test

import (
	"context"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
)

func TestSparkSignsInToTheAWSConsoleWithTheConnectorsOwnTool(t *testing.T) {
	d := newDesk(t)
	d.portal.Configure("aws", true)
	d.signIn()
	ctx := context.Background()
	if _, err := d.m.ConsoleSignIn(ctx, "dev", "", ""); err == nil {
		t.Fatal("signed in before the connector was switched on")
	}
	d.switchOn("aws")

	link, err := d.m.ConsoleSignIn(ctx, "dev", "ap-east-1", "https://ap-east-1.console.aws.amazon.com/ec2/home?region=ap-east-1")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil || u.Host != "signin.aws.amazon.com" || u.Query().Get("SigninToken") != "demo-token-dev-0123456789abcdef" ||
		u.Query().Get("Destination") != "https://ap-east-1.console.aws.amazon.com/ec2/home?region=ap-east-1" {
		t.Fatalf("link %q", link)
	}
	// The file the link came in is gone, and the link is in no log.
	_ = filepath.WalkDir(d.data, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if strings.HasPrefix(e.Name(), "link-") {
				t.Errorf("left behind: %s", path)
			}
			if data, _ := os.ReadFile(path); strings.Contains(string(data), "demo-token-dev") {
				t.Errorf("the link's token is in %s", path)
			}
		}
		return nil
	})

	for _, bad := range [][3]string{{"", "", ""}, {"dev\nprod", "", ""}, {"dev", "ap-east-1\x00", ""}} {
		if _, err := d.m.ConsoleSignIn(ctx, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%q signed in", bad)
		}
	}
}

func TestAppsRunTheAWSConnectorsTools(t *testing.T) {
	d := newDesk(t)
	d.portal.Configure("aws", true)
	d.signIn()
	d.switchOn("aws")
	work := t.TempDir()
	run := func(tool string, checked bool, args ...string) (hosttools.ConnectorResult, error) {
		return d.m.RunConnector(context.Background(), hosttools.ConnectorRun{
			App: "ASG refresh check", Connector: "aws", Tool: tool, Args: args, PathsChecked: checked,
			Dir: work, Allowed: []string{work}, Timeout: time.Minute, MaxOutput: 1 << 20,
		})
	}
	got, err := run("aws-auth", true, "--json", "account", "list")
	if err != nil || got.Exit != 0 || !strings.Contains(got.Out, "arg1=account") || !strings.Contains(got.Out, "arg2=list") {
		t.Fatalf("aws-auth: %+v %v", got, err)
	}
	// An SSM parameter's name starts with a slash: the app's own rules checked it.
	got, err = run("aws", true, "ssm", "get-parameter", "--name", "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64")
	if err != nil {
		t.Fatalf("aws with a parameter's name: %v", err)
	}
	if _, err := run("aws", false, "ssm", "get-parameter", "--name", "/etc/passwd"); err == nil {
		t.Fatal("a path outside the app's folders went through unchecked")
	}
	if _, err := run("kubectl", true, "get", "pods"); err == nil || !strings.Contains(err.Error(), "not a tool an app runs") {
		t.Fatalf("an app ran kubectl: %v", err)
	}
	if _, err := run("aws-auth", true, "console", "--account", "dev"); err == nil {
		t.Fatal("an app ran aws-auth console")
	}
}
