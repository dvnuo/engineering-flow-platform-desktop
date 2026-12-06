package hosttools_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-desktop/internal/fakeportal"
	"engineering-flow-platform-desktop/internal/hosttools"
	"engineering-flow-platform-desktop/internal/platform"
)

// The test binary stands in for the tools: see TestMain in runner_test.go.
const standEnv = "HOSTTOOLS_TEST_TOOL"

type desk struct {
	t       *testing.T
	portal  *fakeportal.Server
	web     *httptest.Server
	data    string
	bin     string
	m       *hosttools.Manager
	mu      sync.Mutex
	changed int
	last    hosttools.Status
}

// browser stands for the member's browser: it follows the Portal's page to
// wherever it sends them.
func browser(address string) error {
	resp, err := http.Get(address)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{t: t, portal: fakeportal.New(), data: t.TempDir(), bin: t.TempDir()}
	d.web = httptest.NewServer(d.portal)
	t.Cleanup(d.web.Close)
	d.open()
	return d
}

// open starts the app's side afresh on the same folders, as a restart does.
func (d *desk) open() {
	if d.m != nil {
		d.m.Close()
	}
	self, err := os.Executable()
	if err != nil {
		d.t.Fatal(err)
	}
	d.m = &hosttools.Manager{
		DataDir: d.data, BinDir: d.bin, OpenBrowser: browser, HTTP: d.web.Client(),
		Stand:    self,
		StandEnv: func(string) []string { return []string{standEnv + "=1"} },
		Emit: func(st hosttools.Status) {
			d.mu.Lock()
			d.last = st
			d.mu.Unlock()
		},
		Changed: func() {
			d.mu.Lock()
			d.changed++
			d.mu.Unlock()
		},
	}
	d.m.Open(d.web.URL)
	d.t.Cleanup(d.m.Close)
}

func (d *desk) signIn() {
	d.t.Helper()
	if err := d.m.SignIn(); err != nil {
		d.t.Fatalf("sign in: %v", err)
	}
}

func (d *desk) row(id string) hosttools.ConnectorStatus {
	d.t.Helper()
	for _, c := range d.m.Status().Connectors {
		if c.ID == id {
			return c
		}
	}
	d.t.Fatalf("no connector %q in %+v", id, d.m.Status())
	return hosttools.ConnectorStatus{}
}

func (d *desk) waitFor(id, state string) hosttools.ConnectorStatus {
	d.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		row := d.row(id)
		if row.State == state {
			return row
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("%s is %q (%s), want %q", id, row.State, row.Error, state)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (d *desk) switchOn(id string) hosttools.ConnectorStatus {
	d.t.Helper()
	if err := d.m.SetEnabled(id, true); err != nil {
		d.t.Fatalf("switch %s on: %v", id, err)
	}
	return d.waitFor(id, hosttools.ConnReady)
}

func commands(m *hosttools.Manager) string {
	var names []string
	for _, c := range m.Commands() {
		name := c.Name
		if c.ViaEntry {
			name = "efp " + name
		}
		names = append(names, name)
	}
	return strings.Join(names, ",")
}

func env(launch hosttools.Launch, name string) string {
	value := ""
	for _, pair := range launch.Env {
		if key, v, ok := strings.Cut(pair, "="); ok && strings.EqualFold(key, name) {
			value = v
		}
	}
	return value
}

func TestSignInShowsTheMembersConnectors(t *testing.T) {
	d := newDesk(t)
	if st := d.m.Status(); st.SignedIn || len(st.Connectors) != 0 {
		t.Fatalf("before signing in: %+v", st)
	}
	if _, err := d.m.Lookup("jira"); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("lookup before signing in: %v", err)
	}
	d.signIn()

	st := d.m.Status()
	if !st.SignedIn || st.User != "Demo Member" || st.SettingsURL != d.web.URL+"/app/settings" || st.Checked == 0 {
		t.Fatalf("%+v", st)
	}
	want := map[string]string{"jira": "off", "confluence": "off", "jenkins": "off", "heet": "off",
		"nexus": "not_set_up", "splunk": "not_set_up", "pgsql": "not_set_up", "aws": "not_set_up"}
	for id, state := range want {
		if got := d.row(id).State; got != state {
			t.Errorf("%s is %q, want %q", id, got, state)
		}
	}
	if row := d.row("confluence"); row.Source != "group" || row.Size == 0 {
		t.Errorf("confluence: %+v", row)
	}
	// Nothing is fetched and nothing can run until a connector is switched on.
	if got := commands(d.m); got != "" {
		t.Errorf("commands = %q", got)
	}
	if len(d.portal.Downloads) != 0 {
		t.Errorf("downloads = %v", d.portal.Downloads)
	}
	if _, err := d.m.Lookup("jira"); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Errorf("lookup: %v", err)
	}
	if err := d.m.SetEnabled("nexus", true); err == nil || !strings.Contains(err.Error(), "not set up") {
		t.Errorf("switching on a connector without credentials: %v", err)
	}
}

func TestSwitchingOnFetchesTheToolAndHandsItItsSettings(t *testing.T) {
	t.Setenv("EFP_JIRA_INSTANCES_0_BASE_URL", "https://wrong.example") // would make the tool ignore its file
	t.Setenv("ATLASSIAN_CONFIG", "C:/somewhere/else.yaml")
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"} {
		t.Setenv(name, "")
	}
	t.Setenv("HTTPS_PROXY", "http://proxy.test:3128")
	d := newDesk(t)
	d.signIn()
	row := d.switchOn("jira")
	if len(row.Tools) != 1 || !row.Tools[0].Installed || row.Tools[0].Command != "jira" {
		t.Fatalf("%+v", row)
	}
	if d.portal.Downloads["jira"] != 1 || len(d.portal.Downloads) != 1 {
		t.Fatalf("downloads = %v", d.portal.Downloads)
	}
	if got := commands(d.m); got != "jira" {
		t.Fatalf("commands = %q", got)
	}

	launch, err := d.m.Lookup("jira")
	if err != nil {
		t.Fatal(err)
	}
	config := env(launch, "EFP_CONFIG")
	text, err := os.ReadFile(config)
	if err != nil {
		t.Fatalf("the configuration file: %v", err)
	}
	if !strings.Contains(string(text), `"${EFPD_S1}"`) || strings.Contains(string(text), "made-up-jira-token") {
		t.Fatalf("the file on disk must name the credential, not hold it:\n%s", text)
	}
	if got := env(launch, "EFPD_S1"); got != "made-up-jira-token" {
		t.Errorf("credential = %q", got)
	}
	for _, name := range []string{"EFP_JIRA_INSTANCES_0_BASE_URL", "ATLASSIAN_CONFIG"} {
		if got := env(launch, name); got != "" {
			t.Errorf("%s was passed on as %q", name, got)
		}
	}
	if got := env(launch, "HTTPS_PROXY"); got != "http://proxy.test:3128" {
		t.Errorf("proxy = %q", got)
	}
	for _, name := range []string{"AWS_SHARED_CREDENTIALS_FILE", "AWS_CONFIG_FILE", "KUBECONFIG"} {
		if got := env(launch, name); !strings.HasPrefix(got, d.data) {
			t.Errorf("%s = %q, want a file of the app's own", name, got)
		}
	}
	if os.WriteFile(config, []byte("x"), 0o600) == nil {
		t.Error("a tool could overwrite its configuration file")
	}

	// Nothing that holds a credential is readable on disk.
	_ = filepath.Walk(d.data, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if data, _ := os.ReadFile(path); bytes.Contains(data, []byte("made-up-jira-token")) || bytes.Contains(data, []byte("efpd_")) {
				t.Errorf("%s holds a credential in the clear", path)
			}
		}
		return nil
	})

	// And through the runner, as an agent would call it.
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".efp-desktop"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)
	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"jira", "issue", "get", "DEMO-1"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 || !strings.Contains(answer.Out, "arg2=DEMO-1") {
		t.Fatalf("%v, %+v", err, answer)
	}
	answer, _ = hosttools.Call(context.Background(), runner.Folder, []string{"confluence", "page", "get", "1"}, "/workspace", nil)
	if answer.Exit != hosttools.ExitRefused || !strings.Contains(answer.Err, "Confluence connector") {
		t.Fatalf("%+v", answer)
	}
	time.Sleep(100 * time.Millisecond)
	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if err != nil || strings.Count(string(log), "\n") != 2 || !strings.Contains(string(log), `"tool":"jira"`) || strings.Contains(string(log), "made-up") {
		t.Fatalf("log (%v):\n%s", err, log)
	}

	// Off again: the command and the configuration file go, the download stays.
	if err := d.m.SetEnabled("jira", false); err != nil {
		t.Fatal(err)
	}
	if got := commands(d.m); got != "" {
		t.Errorf("commands = %q", got)
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Errorf("the configuration file is still there (%v)", err)
	}
	d.switchOn("jira")
	if d.portal.Downloads["jira"] != 1 {
		t.Errorf("switching on again fetched the tool again: %v", d.portal.Downloads)
	}
}

func TestGitHubCLIGetsASignInForItsHostAloneForOneRun(t *testing.T) {
	// The member's own GitHub CLI settings are not the agent's.
	t.Setenv("GH_TOKEN", "members-own-token")
	t.Setenv("GITHUB_TOKEN", "members-own-token")
	t.Setenv("GH_HOST", "elsewhere.example")
	t.Setenv("GH_CONFIG_DIR", filepath.Join(t.TempDir(), "members-own"))
	d := newDesk(t)

	// A sign-in a run left when the app ended under it goes when the app starts.
	leftover := filepath.Join(d.data, "tools", "gh", "run-left")
	if err := os.MkdirAll(leftover, 0o700); err != nil {
		t.Fatal(err)
	}
	d.open()
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("the leftover sign-in is still there (%v)", err)
	}

	d.signIn()
	row := d.switchOn("github")
	if len(row.Tools) != 1 || row.Tools[0].Command != "gh" || !strings.Contains(commands(d.m), "gh") {
		t.Fatalf("%+v; commands %q", row, commands(d.m))
	}

	launch, err := d.m.Lookup("gh")
	if err != nil {
		t.Fatal(err)
	}
	dir := env(launch, "GH_CONFIG_DIR")
	if !strings.HasPrefix(dir, filepath.Join(d.data, "tools", "gh")) {
		t.Fatalf("GH_CONFIG_DIR = %q", dir)
	}
	hosts, err := os.ReadFile(filepath.Join(dir, "hosts.yml"))
	if err != nil || string(hosts) != "\"github.com\":\n    oauth_token: \"made-up-github-token\"\n    git_protocol: https\n" {
		t.Fatalf("hosts.yml (%v):\n%s", err, hosts)
	}
	if config, _ := os.ReadFile(filepath.Join(dir, "config.yml")); string(config) != "version: \"1\"\n" {
		t.Fatalf("config.yml:\n%s", config)
	}
	want := map[string]string{
		"GH_HOST": "github.com", "GH_PROMPT_DISABLED": "1", "GH_NO_UPDATE_NOTIFIER": "1",
		// The token is in the sign-in for its host, never where gh would send it anywhere.
		"GH_TOKEN": "", "GITHUB_TOKEN": "", "GH_ENTERPRISE_TOKEN": "", "EFPD_S1": "", "EFP_CONFIG": "",
	}
	for name, value := range want {
		if got := env(launch, name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
	for _, name := range []string{"XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		if got := env(launch, name); !strings.HasPrefix(got, dir) {
			t.Errorf("%s = %q, want a folder of this run's", name, got)
		}
	}
	// Its PATH is its own folder alone: no git for it to find.
	installed, _ := filepath.Glob(filepath.Join(d.bin, "gh", "*", "gh", platform.Executable("gh", platform.Name())))
	if len(installed) != 1 || env(launch, "PATH") != filepath.Dir(installed[0]) {
		t.Errorf("PATH = %q, installed %v", env(launch, "PATH"), installed)
	}
	launch.Cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the sign-in outlived the run (%v)", err)
	}

	// Through the runner: the sign-in is there while gh runs and gone after,
	// and gh auth, which would print the token, is not run.
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".efp-desktop"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)
	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"gh", "hosts", "-R", "o/r"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 || !strings.Contains(answer.Out, `oauth_token: \"made-up-github-token\"`) {
		t.Fatalf("%v, %+v", err, answer)
	}
	answer, _ = hosttools.Call(context.Background(), runner.Folder, []string{"gh", "auth", "token"}, "/workspace", nil)
	if answer.Exit != hosttools.ExitRefused || !strings.Contains(answer.Err, "gh auth") || strings.Contains(answer.Out+answer.Err, "made-up") {
		t.Fatalf("%+v", answer)
	}
	if left, _ := os.ReadDir(filepath.Join(d.data, "tools", "gh")); len(left) != 0 {
		t.Fatalf("runs left %d folders behind", len(left))
	}
}

func TestConnectorWithSeveralToolsAndAnArchive(t *testing.T) {
	d := newDesk(t)
	d.portal.Configure("aws", true)
	d.signIn()
	row := d.switchOn("aws")
	if len(row.Tools) != 3 {
		t.Fatalf("%+v", row)
	}
	if got := commands(d.m); got != "aws-auth,efp aws,kubectl" {
		t.Fatalf("commands = %q", got)
	}
	// The archive was unpacked: the program sits beside the other files it came with.
	matches, _ := filepath.Glob(filepath.Join(d.bin, "aws", "*", "aws", platform.Executable("aws", platform.Name())))
	readme, _ := filepath.Glob(filepath.Join(d.bin, "aws", "*", "aws", "README.txt"))
	if len(matches) != 1 || len(readme) != 1 {
		t.Fatalf("unpacked: %v %v", matches, readme)
	}
	// One of the connector's programs can start another: all are on its PATH.
	launch, err := d.m.Lookup("aws-auth")
	if err != nil {
		t.Fatal(err)
	}
	path := env(launch, "PATH")
	for _, tool := range []string{"aws-auth", "aws", "kubectl"} {
		if !strings.Contains(path, filepath.Join(d.bin, tool)) {
			t.Errorf("%s is not on the PATH of aws-auth", tool)
		}
	}
}

func TestDownloadThatDoesNotMatchItsChecksumIsThrownAway(t *testing.T) {
	d := newDesk(t)
	d.portal.Tamper = "jenkins"
	d.signIn()
	if err := d.m.SetEnabled("jenkins", true); err != nil {
		t.Fatal(err)
	}
	row := d.waitFor("jenkins", hosttools.ConnFailed)
	if !strings.Contains(row.Error, "checksum") || row.Tools[0].Installed {
		t.Fatalf("%+v", row)
	}
	if got := commands(d.m); got != "" {
		t.Fatalf("commands = %q", got)
	}
	left, _ := filepath.Glob(filepath.Join(d.bin, "jenkins", "*"))
	if len(left) != 0 {
		t.Fatalf("left on disk: %v", left)
	}
	// The next look at the Portal tries again.
	d.portal.Tamper = ""
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.waitFor("jenkins", hosttools.ConnReady)
}

func TestRestartKeepsSignInSwitchesAndTools(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	d.web.Close() // the Portal cannot be reached after the restart
	d.open()
	st := d.m.Status()
	if !st.SignedIn || d.row("jira").State != hosttools.ConnReady || commands(d.m) != "jira" {
		t.Fatalf("%+v", st)
	}
	launch, err := d.m.Lookup("jira")
	if err != nil || env(launch, "EFPD_S1") != "made-up-jira-token" {
		t.Fatalf("%v", err)
	}
	if err := d.m.Refresh(context.Background()); err == nil {
		t.Fatal("refresh without a Portal succeeded")
	}
	if st := d.m.Status(); st.Error == "" || !st.SignedIn || commands(d.m) != "jira" {
		t.Fatalf("an unreachable Portal must leave things usable: %+v", st)
	}
}

func TestSignInThatEndedOnThePortal(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	d.portal.RevokeAll()
	if err := d.m.Refresh(context.Background()); err == nil {
		t.Fatal("refresh with a revoked sign-in succeeded")
	}
	st := d.m.Status()
	if st.SignedIn || st.Error == "" || len(st.Connectors) != 0 || commands(d.m) != "" {
		t.Fatalf("%+v", st)
	}
	if _, err := d.m.Lookup("jira"); err == nil {
		t.Fatal("a tool still runs")
	}
	if left, _ := filepath.Glob(filepath.Join(d.data, "tools", "config", "*")); len(left) != 0 {
		t.Fatalf("configuration left behind: %v", left)
	}
	// Signing in again brings the switch back as it was.
	d.signIn()
	d.waitFor("jira", hosttools.ConnReady)
}

func TestAPortalThatNoLongerAnswersThisVersionPausesTheTools(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	before := d.changed

	d.portal.Minimum = "99.0"
	if err := d.m.Refresh(context.Background()); !errors.Is(err, hosttools.ErrTooOld) {
		t.Fatalf("refresh from an app that is too old: %v", err)
	}
	st := d.m.Status()
	if !st.SignedIn || !st.Outdated || st.Error == "" || commands(d.m) != "" {
		t.Fatalf("%+v, commands %q", st, commands(d.m))
	}
	if _, err := d.m.Lookup("jira"); err == nil || !strings.Contains(err.Error(), "update EFP Desktop") {
		t.Fatalf("a tool of an app that is too old: %v", err)
	}
	if d.changed == before {
		t.Fatal("the agents were not told that the commands are gone")
	}
	// The sign-in and the switches are kept for the updated app: once the
	// Portal answers again, everything is as it was.
	d.portal.Minimum = ""
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := d.m.Status(); st.Outdated || st.Error != "" || commands(d.m) != "jira" {
		t.Fatalf("%+v, commands %q", st, commands(d.m))
	}
	if _, err := d.m.Lookup("jira"); err != nil {
		t.Fatal(err)
	}

	// Signing in from an app that is too old is refused, and says why.
	d.m.SignOut()
	d.portal.Minimum = "99.0"
	if err := d.m.SignIn(); !errors.Is(err, hosttools.ErrTooOld) {
		t.Fatalf("sign-in from an app that is too old: %v", err)
	}
	if st := d.m.Status(); st.SignedIn {
		t.Fatalf("%+v", st)
	}
}

func TestSignOutAndRefusedSignIn(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.m.SignOut()
	if st := d.m.Status(); st.SignedIn || len(st.Connectors) != 0 {
		t.Fatalf("%+v", st)
	}
	for _, name := range []string{"session.bin", "profile.bin"} {
		if _, err := os.Stat(filepath.Join(d.data, "tools", name)); !os.IsNotExist(err) {
			t.Errorf("%s is still on disk", name)
		}
	}
	d.portal.Deny = true
	if err := d.m.SignIn(); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("refused sign-in: %v", err)
	}
	if d.m.Status().SignedIn {
		t.Fatal("signed in after a refusal")
	}
}

func TestRebuiltToolReplacesTheOldOne(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("heet")
	before, _ := d.m.Lookup("heet")
	d.portal.SetFile(fakeportal.File{Name: "heet", About: "HEET requests", Config: true, Data: []byte("a newer build of heet")})
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.waitFor("heet", hosttools.ConnReady)
	if d.portal.Downloads["heet"] != 2 {
		t.Fatalf("downloads = %v", d.portal.Downloads)
	}
	builds, _ := filepath.Glob(filepath.Join(d.bin, "heet", "*"))
	if len(builds) != 1 {
		t.Fatalf("builds on disk: %v", builds)
	}
	data, _ := os.ReadFile(filepath.Join(builds[0], platform.Executable("heet", platform.Name())))
	if string(data) != "a newer build of heet" {
		t.Fatalf("on disk: %q", data)
	}
	_ = before
}

func TestChangingThePortalEndsTheSignIn(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.m.SetPortal("https://another-portal.example")
	if st := d.m.Status(); st.SignedIn || st.Portal != "https://another-portal.example" {
		t.Fatalf("%+v", st)
	}
}

func TestNormalizePortal(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "",
		" portal.example ":             "https://portal.example",
		"https://portal.example/":      "https://portal.example",
		"http://127.0.0.1:8000/efp/":   "http://127.0.0.1:8000/efp",
		"https://portal.example/?a=b#": "https://portal.example",
	} {
		if got, err := hosttools.NormalizePortal(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"ftp://portal.example", "https://user:pw@portal.example", "://x"} {
		if got, err := hosttools.NormalizePortal(bad); err == nil {
			t.Errorf("%q was accepted as %q", bad, got)
		}
	}
}

// An archive must not be able to write outside the tool's own folder.
func TestArchiveCannotWriteOutsideItsFolder(t *testing.T) {
	d := newDesk(t)
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, name := range []string{"../../escaped.txt", "evil/evil.exe"} {
		out, _ := archive.Create(name)
		fmt.Fprint(out, "x")
	}
	_ = archive.Close()
	d.portal.SetFile(fakeportal.File{Name: "kubectl", Raw: buf.Bytes(), Zip: true})
	d.portal.Configure("aws", true)
	d.signIn()
	if err := d.m.SetEnabled("aws", true); err != nil {
		t.Fatal(err)
	}
	row := d.waitFor("aws", hosttools.ConnFailed)
	if !strings.Contains(row.Error, "outside its own folder") {
		t.Fatalf("%+v", row)
	}
	if _, err := os.Stat(filepath.Join(d.bin, "escaped.txt")); !os.IsNotExist(err) {
		t.Fatal("the archive wrote outside its folder")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(d.bin), "escaped.txt")); !os.IsNotExist(err) {
		t.Fatal("the archive wrote outside its folder")
	}
}
