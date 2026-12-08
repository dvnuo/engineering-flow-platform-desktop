package hosttools

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
)

// consoleHelper answers aws-auth console as the tool does: the link goes to
// the file --output names, only on a run Spark set EFP_AWS_CONSOLE_SIGNIN for.
func consoleHelper(args []string) int {
	flags := map[string]string{}
	for _, a := range args {
		if name, value, ok := strings.Cut(strings.TrimPrefix(a, "--"), "="); ok {
			flags[name] = value
		}
	}
	say := func(v map[string]any) int {
		out, _ := json.Marshal(v)
		fmt.Println(string(out))
		if v["ok"] == true {
			return 0
		}
		return 1
	}
	if os.Getenv("EFP_AWS_CONSOLE_SIGNIN") != "1" {
		return say(map[string]any{"ok": false, "error": map[string]any{"code": "console_not_here", "message": "not here"}})
	}
	if flags["account"] == "nobody" {
		return say(map[string]any{"ok": false, "error": map[string]any{"code": "not_signed_in", "message": "nobody is not signed in",
			"hint": "Run aws-auth login --account nobody --json, then try again."}})
	}
	link := "https://signin.aws.amazon.com/federation?Action=login&Destination=" + url.QueryEscape(flags["destination"]) +
		"&SigninToken=demo-token-" + flags["account"] + "-0123456789abcdef"
	if err := os.WriteFile(flags["output"], []byte(link), 0o600); err != nil {
		return say(map[string]any{"ok": false, "error": map[string]any{"code": "output_failed", "message": err.Error()}})
	}
	return say(map[string]any{"ok": true, "data": map[string]any{"account": flags["account"]}})
}

func isConsoleCall(args []string) bool {
	return slices.Contains(args, "console") && slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--output=") })
}

func TestTheAWSConsoleLinkAndKeysNeverGoToAnAssistant(t *testing.T) {
	for _, c := range []struct {
		tool string
		args []string
	}{
		{"aws-auth", []string{"console", "--account", "dev"}},
		{"aws-auth", []string{"--json", "console", "--account=dev", "--output=x"}},
		{"aws-auth", []string{"--json", " Console "}},
		{"aws", []string{"configure", "export-credentials", "--profile", "efp-dev"}},
		{"aws", []string{"--profile", "efp-dev", "configure", "get", "aws_secret_access_key"}},
	} {
		if why := refusedCommand(c.tool, c.args); why == "" {
			t.Errorf("%s %v was run for an assistant", c.tool, c.args)
		}
	}
	for _, c := range []struct {
		tool string
		args []string
	}{
		{"aws-auth", []string{"--json", "status", "--account", "dev"}},
		{"aws-auth", []string{"login", "--account", "dev"}},
		{"aws", []string{"configure", "list", "--profile", "efp-dev"}},
		{"aws", []string{"ec2", "describe-instances", "--filters", "Name=tag:get,Values=configure"}},
	} {
		if why := refusedCommand(c.tool, c.args); why != "" {
			t.Errorf("%s %v was refused: %s", c.tool, c.args, why)
		}
	}
}
