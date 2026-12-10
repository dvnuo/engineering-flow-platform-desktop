package mocktool

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthTestSignsInToTheInstanceItIsGiven(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jira.yaml")
	config := `{"version":1,"jira":{"default_instance":"main","instances":[
		{"name":"main","base_url":"https://jira.demo.example","auth":{"type":"token","token":"${EFPD_S1}"}},
		{"name":"broken","base_url":"https://fail.demo.example","auth":{"type":"token","token":"${EFPD_S2}"}}]}}`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EFP_CONFIG", path)
	t.Setenv("EFPD_S1", "made-up")
	t.Setenv("EFPD_S2", "made-up")
	run := func(args ...string) (bool, string) {
		var out bytes.Buffer
		Main("jira", args, &out, io.Discard)
		var env struct {
			OK    bool `json:"ok"`
			Data  obj  `json:"data"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(out.Bytes(), &env); err != nil {
			t.Fatalf("%v: %s", err, out.String())
		}
		if env.OK {
			who, _ := env.Data["displayName"].(string)
			return true, who
		}
		return false, env.Error.Code
	}
	for _, c := range []struct {
		args []string
		ok   bool
		says string
	}{
		{[]string{"--instance=Main", "--json", "auth", "test"}, true, "Demo Member"},
		{[]string{"--json", "auth", "test"}, true, "Demo Member"},
		{[]string{"--instance=broken", "--json", "auth", "test"}, false, "auth_failed"},
		{[]string{"--instance=nowhere", "--json", "auth", "test"}, false, "instance_not_found"},
	} {
		if ok, says := run(c.args...); ok != c.ok || says != c.says {
			t.Errorf("%v: %v %q", c.args, ok, says)
		}
	}
	t.Setenv("EFPD_S1", "")
	if ok, says := run("--instance=main", "--json", "auth", "test"); ok || says != "auth_missing" {
		t.Errorf("without its credential: %v %q", ok, says)
	}
}

// Asked what it can do, the stand-in for jira says so, and what it says is
// not an answer to a search.
func TestTheStandInSaysWhatItCanDoWhenAsked(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}, {}, {"issue", "--help"}, {"issue", "search", "-h"}} {
		var out strings.Builder
		if code := Main("jira", args, &out, io.Discard); code != 0 {
			t.Fatalf("jira %v ended with %d", args, code)
		}
		if got := out.String(); !strings.Contains(got, "jira issue search --jql") || strings.Contains(got, "DEMO-128") {
			t.Errorf("jira %v:\n%s", args, got)
		}
	}
	var out strings.Builder
	Main("jira", []string{"issue", "search", "--jql", `assignee = "demo"`, "--json"}, &out, io.Discard)
	if got := out.String(); !strings.Contains(got, "DEMO-128") {
		t.Errorf("a search:\n%s", got)
	}
	// Whose the credential is: an account, and no issues.
	out.Reset()
	Main("jira", []string{"myself", "--json"}, &out, io.Discard)
	if got := out.String(); !strings.Contains(got, `"displayName": "Demo Member"`) || strings.Contains(got, "DEMO-128") {
		t.Errorf("jira myself:\n%s", got)
	}
}
