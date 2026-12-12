package hosttools_test

// The log a failed run of a connector's tool leaves on this computer
// (runlog.go): through the runner, as an assistant's request runs, with the
// test binary standing in for the tool.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/version"
)

// lineWith is the line of text that starts with start; "" when there is none.
func lineWith(text, start string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, start) {
			return line
		}
	}
	return ""
}

// runLogToolEnv makes the test binary the stand-in of runLogTool.
const runLogToolEnv = "HOSTTOOLS_RUNLOG_TOOL"

func init() {
	if os.Getenv(runLogToolEnv) != "" {
		os.Exit(runLogTool(os.Args[1:]))
	}
}

// runLogTool stands in for a connector's tool: its first argument says how
// it ends.
func runLogTool(args []string) int {
	what := ""
	if len(args) > 0 {
		what = args[0]
	}
	token := os.Getenv("EFPD_S1")
	switch what {
	case "ok":
		fmt.Println(`{"ok":true,"data":{"total":0}}`)
		return 0
	case "--instance=main": // a card's Test: ok, with a token the server did not confirm
		fmt.Println(`{"ok":true,"data":{"verified":false,"verify_error":"the server did not confirm the token"}}`)
		return 0
	case "said-no": // ok:false, with exit code 0
		fmt.Println(`{"ok":false,"error":{"code":"not_found","message":"No issue is named DEMO-0."}}`)
		return 0
	case "loud-fail":
		// The credential as a careless tool might print it, and the proxy as a verbose one does.
		fmt.Println("the start of what it printed")
		fmt.Println("token=" + token)
		fmt.Println("query=" + url.QueryEscape(token))
		fmt.Println("path=" + url.PathEscape(token))
		fmt.Println("base64=" + base64.StdEncoding.EncodeToString([]byte(token)))
		marshalled, _ := json.Marshal(token)
		fmt.Println("json=" + string(marshalled[1:len(marshalled)-1]))
		var raw strings.Builder
		enc := json.NewEncoder(&raw)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(token)
		fmt.Println("jsonraw=" + strings.TrimSuffix(raw.String(), "\n")[1:len(strings.TrimSuffix(raw.String(), "\n"))-1])
		quoted := strconv.Quote(token)
		fmt.Println("quoted=" + quoted[1:len(quoted)-1])
		fmt.Println("lower=" + regexp.MustCompile(`%[0-9A-F]{2}`).ReplaceAllStringFunc(url.PathEscape(token), strings.ToLower))
		fmt.Println("userinfo=" + url.UserPassword("member", token).String())
		fmt.Println("Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("member@demo.example:"+token)))
		fmt.Println("via " + os.Getenv("HTTPS_PROXY"))
		for i := range 800 { // 800 lines of 64 bytes: 50 KiB
			fmt.Fprintf(os.Stderr, "%05d %s\n", i, strings.Repeat("e", 57))
		}
		fmt.Fprintln(os.Stderr, "the end of what it said")
		return 3
	case "big-fail": // 3 MiB
		fmt.Println("HEAD-OF-THE-OUTPUT")
		line := strings.Repeat("m", 1023) + "\n"
		for range 3 << 10 {
			fmt.Print(line)
		}
		fmt.Println("TAIL-OF-THE-OUTPUT")
		return 1
	}
	fmt.Fprintln(os.Stderr, "the stand-in does not know "+what)
	return 2
}

// standInToken is a credential of the connector's, made when the test runs:
// letters the escapes, JSON, %q and base64 change.
func standInToken() string {
	return "to" + "ken-" + strings.Join([]string{"Qx7", "Lm+Wp=Zr Ke!", "<a&\"b>", "9fT"}, "/")
}

// logDesk is a member signed in with Jira switched on, whose tool is the
// stand-in and whose credential is token, and a runner of the assistant
// "demo" for its requests.
func logDesk(t *testing.T, token string) (*desk, *hosttools.Runner) {
	t.Helper()
	d := newDesk(t)
	d.m.StandEnv = func(tool string) []string { return []string{runLogToolEnv + "=" + tool} }
	d.portal.Reconfigure("jira", map[string]any{"version": 1, "jira": map[string]any{"default_instance": "main", "instances": []any{
		map[string]any{"name": "main", "base_url": "https://jira.demo.example", "auth": map[string]any{"type": "bearer_token", "token": "${EFPD_S1}"}},
	}}}, map[string]any{"EFPD_S1": token})
	d.signIn()
	d.switchOn("jira")
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	time.Sleep(80 * time.Millisecond)
	return d, runner
}

func ask(t *testing.T, r *hosttools.Runner, argv ...string) hosttools.Answer {
	t.Helper()
	answer, err := hosttools.Call(context.Background(), r.Folder, argv, "/workspace", nil)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// runLogs are the files of the run logs' folder, by name.
func runLogs(t *testing.T, d *desk) map[string]string {
	t.Helper()
	logs := map[string]string{}
	entries, err := os.ReadDir(filepath.Join(d.data, "logs", "runs"))
	if os.IsNotExist(err) {
		return logs
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(d.data, "logs", "runs", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		logs[e.Name()] = string(data)
	}
	return logs
}

// onlyLog is the one run log there is.
func onlyLog(t *testing.T, d *desk) (string, string) {
	t.Helper()
	logs := runLogs(t, d)
	if len(logs) != 1 {
		t.Fatalf("%d run logs, want 1", len(logs))
	}
	for name, text := range logs {
		return name, text
	}
	return "", ""
}

func TestAFailedRequestKeepsItsWholeOutput(t *testing.T) {
	d, runner := logDesk(t, standInToken())
	answer := ask(t, runner, "jira", "loud-fail")
	if answer.Exit != 3 || !strings.Contains(answer.Err, "the end of what it said") {
		t.Fatalf("the answer: exit %d, %d bytes of errors", answer.Exit, len(answer.Err))
	}
	name, text := onlyLog(t, d)
	if !regexp.MustCompile(`^[0-9]{8}T[0-9]{6}\.[0-9]{3}Z-jira-[0-9a-f]{6}\.log$`).MatchString(name) {
		t.Errorf("the log is called %q", name)
	}
	// The whole of the 50 KiB the tool said on its error output, line by line.
	for i := range 800 {
		if line := fmt.Sprintf("%05d %s\n", i, strings.Repeat("e", 57)); !strings.Contains(text, line) {
			t.Fatalf("line %d of the error output is not in the log", i)
		}
	}
	for _, want := range []string{
		"the start of what it printed\n", "the end of what it said\n",
		"--- Standard error (51224 bytes) ---\n",
		"Assistant:   demo\n", "Connector:   jira (Jira)\n", "Args:        \"loud-fail\"\n", "Exit code:   3\n",
		"Spark:       " + version.Number + "\n", "OS:          " + runtime.GOOS + "/" + runtime.GOARCH + "\n",
		" Hong Kong (UTC+8)\n", "Tool build:  jira ",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the log lacks %q:\n%s", want, text[:min(len(text), 3000)])
		}
	}
	// Of the environment, the names alone, but for the few that are said.
	if !strings.Contains(text, "Other variables (names only):\n") || !strings.Contains(text, "EFPD_S1") || strings.Contains(text, "EFPD_S1=") {
		t.Errorf("the environment:\n%s", text[:min(len(text), 3000)])
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(filepath.Join(d.data, "logs", "runs", name)); info.Mode().Perm() != 0o600 {
			t.Errorf("the log's mode is %v", info.Mode().Perm())
		}
		if info, _ := os.Stat(filepath.Join(d.data, "logs", "runs")); info.Mode().Perm() != 0o700 {
			t.Errorf("the folder's mode is %v", info.Mode().Perm())
		}
	}
}

func TestARunThatWentWellKeepsNoLog(t *testing.T) {
	d, runner := logDesk(t, standInToken())
	if answer := ask(t, runner, "jira", "ok"); answer.Exit != 0 {
		t.Fatalf("%+v", answer)
	}
	if logs := runLogs(t, d); len(logs) != 0 {
		t.Fatalf("a run that went well left %d logs", len(logs))
	}
	// Exit code 0 with ok:false in its envelope is a failure.
	if answer := ask(t, runner, "jira", "said-no"); answer.Exit != 0 {
		t.Fatalf("%+v", answer)
	}
	if _, text := onlyLog(t, d); !strings.Contains(text, `"code":"not_found"`) {
		t.Errorf("the log:\n%s", text)
	}
}

func TestACredentialIsNotInTheLog(t *testing.T) {
	token := standInToken()
	d, runner := logDesk(t, token)
	ask(t, runner, "jira", "loud-fail")
	_, text := onlyLog(t, d)
	basic := base64.StdEncoding.EncodeToString([]byte("member@demo.example:" + token))
	forms := map[string]string{
		"plain":       token,
		"query":       url.QueryEscape(token),
		"path":        url.PathEscape(token),
		"base64":      base64.StdEncoding.EncodeToString([]byte(token)),
		"Basic":       basic,
		"a long part": token[:len(token)-3],
		// The member's name, 20 bytes, puts the token two bytes after a
		// multiple of three: from the base64's 28th character on, but for the
		// last ones, each holds bits of the token alone.
		"Basic's token part": basic[27 : len(basic)-4],
	}
	for what, form := range forms {
		if strings.Contains(text, form) {
			t.Errorf("the credential is in the log, %s", what)
		}
	}
	// A line that held the credential alone holds the mark alone: nothing of
	// any form of it is left beside the mark.
	for _, start := range []string{"token=", "query=", "path=", "base64=", "json=", "jsonraw=", "quoted=", "lower=", "userinfo=member:"} {
		if line := lineWith(text, start); line != start+hosttools.CredentialMark {
			t.Errorf("%q is not %q", line, start+hosttools.CredentialMark)
		}
	}
	if line := lineWith(text, "Authorization: Basic "); !strings.Contains(line, hosttools.CredentialMark) {
		t.Errorf("%q holds no mark", line)
	}
}

// An argument with the credential in it is said with the mark in its place:
// the credential is taken out before the argument is quoted, which would
// write it otherwise.
func TestTheArgumentsAreSaidWithoutTheCredential(t *testing.T) {
	token := standInToken()
	d, runner := logDesk(t, token)
	ask(t, runner, "jira", "said-no", "--note="+token)
	_, text := onlyLog(t, d)
	if line := lineWith(text, "Args:"); line != `Args:        "said-no" "--note=••••••"` {
		t.Errorf("the arguments: %q", line)
	}
}

// A card's Test that fails has its log, also when the tool answered ok with
// exit code 0: Jira's stand-in says the server did not confirm the token
// (verified: false), which counts as a failed run of aws-auth's alone, and
// which the Test shows as a failure.
func TestAFailingCardTestAlwaysHasItsLog(t *testing.T) {
	d, _ := logDesk(t, standInToken())
	got, err := d.m.TestCard(context.Background(), "jira", "main")
	if err != nil || got.OK || got.LogID == "" {
		t.Fatalf("the test: %+v %v", got, err)
	}
	text, err := d.m.RunLog(got.LogID)
	if err != nil || !strings.Contains(text, "Note:        The Test said: the server did not confirm the token\n") ||
		!strings.Contains(text, "Exit code:   0\n") {
		t.Fatalf("%v\n%s", err, text)
	}
}

// A cut through what a tool printed leaves no part of a credential it went
// through, on either side of it.
func TestACutLeavesNoPartOfACredential(t *testing.T) {
	token := standInToken()
	const most = 4096
	head, tail := most/2-7, most-most/2-9 // the token is 7 bytes in at the first cut, 9 bytes out at the second
	text := strings.Repeat("a", head) + token + strings.Repeat("b", 10000) + token + strings.Repeat("c", tail)
	path := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	got := string(hosttools.ReadEnds(path, most, token))
	want := strings.Repeat("a", head) +
		fmt.Sprintf("\n\n[... %d bytes cut here: the start and the end are kept ...]\n\n", len(text)-head-tail) +
		strings.Repeat("c", tail)
	if got != want {
		t.Fatalf("between the a and the c: %q", strings.Trim(got, "ac"))
	}
}

func TestTheProxyIsLoggedWithoutItsPassword(t *testing.T) {
	user, password := "proxy-user", "pr"+"oxy-"+"pass-"+"w0rd"
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("HTTPS_PROXY", "http://"+user+":"+password+"@proxy.test:3128")
	t.Setenv("NO_PROXY", "localhost,.corp.test")
	d, runner := logDesk(t, standInToken())
	ask(t, runner, "jira", "loud-fail")
	_, text := onlyLog(t, d)
	if !strings.Contains(text, "  HTTPS_PROXY=http://proxy.test:3128\n") || !strings.Contains(text, "  NO_PROXY=localhost,.corp.test\n") {
		t.Errorf("the proxy:\n%s", text[:min(len(text), 3000)])
	}
	for _, secret := range []string{password, user + ":" + password} {
		if strings.Contains(text, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
	if !strings.Contains(text, "via http://"+hosttools.CredentialMark+"@proxy.test:3128\n") {
		t.Errorf("what the tool printed of the proxy:\n%s", text[:min(len(text), 2000)])
	}
}

func TestALongLogKeepsItsStartAndEnd(t *testing.T) {
	d, runner := logDesk(t, standInToken())
	if answer := ask(t, runner, "jira", "big-fail"); answer.Exit != 1 {
		t.Fatalf("exit %d", answer.Exit)
	}
	name, text := onlyLog(t, d)
	if len(text) > 2<<20 || len(text) < 2<<20-4096 {
		t.Errorf("the log is %d bytes, want 2 MiB at most and not much less", len(text))
	}
	for _, want := range []string{"Exit code:   1\n", "HEAD-OF-THE-OUTPUT\n", "TAIL-OF-THE-OUTPUT\n", " bytes cut here: the start and the end are kept ...]"} {
		if !strings.Contains(text, want) {
			t.Errorf("the log lacks %q", want)
		}
	}
	// Copy details hands over less, its start and its end too.
	copied, err := d.m.RunLog(name)
	if err != nil {
		t.Fatal(err)
	}
	if len(copied) > hosttools.CopyMax || !strings.Contains(copied, "Exit code:   1\n") || !strings.Contains(copied, "TAIL-OF-THE-OUTPUT\n") {
		t.Errorf("copied %d bytes", len(copied))
	}
}

func TestTheNewestFiftyLogsAreKept(t *testing.T) {
	d, runner := logDesk(t, standInToken())
	runs := filepath.Join(d.data, "logs", "runs")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	var old []string
	for i := range 52 {
		name := fmt.Sprintf("20260101T0000%02d.000Z-jira-%06x.log", i, i)
		old = append(old, name)
		if err := os.WriteFile(filepath.Join(runs, name), []byte("an older run"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A file that is not a run log is not Spark's to remove.
	if err := os.WriteFile(filepath.Join(runs, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	ask(t, runner, "jira", "loud-fail")
	logs := runLogs(t, d)
	if len(logs) != 51 || logs["notes.txt"] != "mine" {
		t.Fatalf("%d files are left", len(logs))
	}
	for i, name := range old {
		if _, kept := logs[name]; kept != (i >= 3) {
			t.Errorf("%s kept: %v", name, kept)
		}
	}
}

func TestALogThatCannotBeWrittenChangesNothing(t *testing.T) {
	d, runner := logDesk(t, standInToken())
	// A file where the folder would be.
	if err := os.MkdirAll(filepath.Join(d.data, "logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.data, "logs", "runs"), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	answer := ask(t, runner, "jira", "loud-fail")
	if answer.Exit != 3 || !strings.Contains(answer.Out, "the start of what it printed") || !strings.Contains(answer.Err, "the end of what it said") {
		t.Fatalf("exit %d", answer.Exit)
	}
}

// Every form of the proxy's password the run was handed (Launch.Hide) is
// taken out of the whole log, the arguments too. Here an argument holds the
// password as an address writes it with lower-case escapes, which only those
// forms name.
func TestTheProxysPasswordIsNotInTheLogsArguments(t *testing.T) {
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"} {
		t.Setenv(name, "")
	}
	d, runner := logDesk(t, standInToken())
	password := "Pr0xy" + "/Pa:ss-" + "w0rd"
	if _, err := d.m.SaveProxy(hosttools.ProxyInput{Mode: hosttools.ProxyManual, Address: "http://proxy.test:3128",
		User: "proxy-user", Password: password}); err != nil {
		t.Fatal(err)
	}
	escaped := strings.NewReplacer("/", "%2f", ":", "%3a").Replace(password)
	ask(t, runner, "jira", "said-no", "--proxy-note="+escaped)
	_, text := onlyLog(t, d)
	if strings.Contains(text, escaped) || strings.Contains(text, password) {
		t.Errorf("the log holds the proxy's password:\n%s", text[:min(len(text), 2000)])
	}
	if line := lineWith(text, "Args:"); line != `Args:        "said-no" "--proxy-note=`+hosttools.CredentialMark+`"` {
		t.Errorf("the arguments: %q", line)
	}
}

// tools.log is written without the connectors' credentials: an argument that
// holds one is recorded with the mark in its place.
func TestToolsLogHoldsNoCredential(t *testing.T) {
	token := standInToken()
	d, runner := logDesk(t, token)
	ask(t, runner, "jira", "said-no", "--instance="+token)
	path := filepath.Join(d.data, "logs", "tools.log")
	var text string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile(path)
		if text = string(data); strings.Contains(text, `"said-no"`) {
			break
		}
	}
	if !strings.Contains(text, `"args":["said-no","--instance=`+hosttools.CredentialMark+`"]`) {
		t.Errorf("tools.log:\n%s", text)
	}
	for what, form := range map[string]string{"plain": token, "query": url.QueryEscape(token), "base64": base64.StdEncoding.EncodeToString([]byte(token))} {
		if strings.Contains(text, form) {
			t.Errorf("tools.log holds the credential, %s", what)
		}
	}
}
