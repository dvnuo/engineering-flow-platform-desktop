package hosttools_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-desktop/internal/hosttools"
)

// TestAgainstARealPortal runs the app's side against the EFP Portal's own
// code and a real tool, not the stand-ins. It needs a Portal that somebody
// started for it (tools/e2e/portal.py does, from a checkout of the Portal) and
// is skipped otherwise:
//
//	EFPD_E2E_PORTAL   the Portal's address
//	EFPD_E2E_COOKIE   the cookie a signed-in browser sends it ("name=value")
//	EFPD_E2E_SEEN     a file in which the system behind the Jira connector
//	                  notes each call it was sent
//
// The Portal must offer a jira tool, and its member a Jira connector.
func TestAgainstARealPortal(t *testing.T) {
	portal := os.Getenv("EFPD_E2E_PORTAL")
	if portal == "" {
		t.Skip("no Portal to test against (EFPD_E2E_PORTAL)")
	}
	name, value, _ := strings.Cut(os.Getenv("EFPD_E2E_COOKIE"), "=")
	base, err := url.Parse(portal)
	if err != nil {
		t.Fatal(err)
	}

	// The member's browser: signed in to the Portal, it reads the approval
	// page, presses Allow, and goes where the Portal sends it.
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(base, []*http.Cookie{{Name: name, Value: value, Path: "/"}})
	web := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	field := func(page, name string) string {
		m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("the page has no field %q:\n%s", name, page)
		}
		return m[1]
	}
	read := func(resp *http.Response, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s answered %s:\n%s", resp.Request.URL, resp.Status, body)
		}
		return string(body)
	}
	var approval string
	browser := func(address string) error {
		go func() {
			page := read(web.Get(address))
			approval = page
			form := url.Values{"answer": {"allow"}}
			for _, name := range []string{"challenge", "state", "port", "name", "token"} {
				form.Set(name, field(page, name))
			}
			// The answer is a redirect to this PC, which the browser follows.
			read(web.PostForm(portal+"/desktop/authorize", form))
		}()
		return nil
	}

	// Without the browser's sign-in the Portal asks for it first, and takes
	// the request no further.
	anonymous := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := anonymous.Get(portal + "/desktop/authorize?challenge=" + strings.Repeat("a", 43) + "&state=12345678&port=50000&name=X")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if where := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || !strings.HasPrefix(where, "/login") || !strings.Contains(where, "next=%2Fdesktop%2Fauthorize") {
		t.Fatalf("a browser that is not signed in was answered %s, Location %q", resp.Status, where)
	}

	data, bin := t.TempDir(), t.TempDir()
	m := &hosttools.Manager{DataDir: data, BinDir: bin, OpenBrowser: browser, Lang: func() string { return "zh-Hans" }}
	m.Open(portal)
	t.Cleanup(m.Close)
	if err := m.SignIn(); err != nil {
		t.Fatalf("sign in: %v", err)
	}
	host, _ := os.Hostname()
	if !strings.Contains(approval, host) {
		t.Errorf("the approval page does not name this PC (%s)", host)
	}
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	st := m.Status()
	if !st.SignedIn || st.User == "" || len(st.Connectors) == 0 {
		t.Fatalf("after signing in: %+v", st)
	}
	t.Logf("signed in as %s; settings at %s", st.User, st.SettingsURL)
	var jira hosttools.ConnectorStatus
	for _, c := range st.Connectors {
		t.Logf("connector %-10s %-10s source=%-8s tools=%d  %s / %s", c.ID, c.State, c.Source, len(c.Tools), c.Title, c.About)
		if c.ID == "jira" {
			jira = c
		}
	}
	if jira.State != hosttools.ConnOff || jira.Source != "member" || len(jira.Tools) != 1 || jira.Size == 0 {
		t.Fatalf("jira before it is switched on: %+v", jira)
	}
	if regexp.MustCompile(`^[\x00-\x7f]*$`).MatchString(jira.About) {
		t.Errorf("the Portal did not answer in the app's language: %q", jira.About)
	}
	if _, err := m.Lookup("jira"); err == nil {
		t.Fatal("jira may run before its connector is switched on")
	}

	// Switching on downloads the tool from the Portal.
	if err := m.SetEnabled("jira", true); err != nil {
		t.Fatalf("switch on: %v", err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		for _, c := range m.Status().Connectors {
			if c.ID == "jira" {
				jira = c
			}
		}
		if jira.State == hosttools.ConnReady {
			break
		}
		if jira.State == hosttools.ConnFailed || time.Now().After(deadline) {
			t.Fatalf("jira is %s: %s", jira.State, jira.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// The real tool, with the configuration the Portal rendered and the
	// credential from its environment, calls the system behind the connector.
	launch, err := m.Lookup("jira")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	run := func(args ...string) map[string]any {
		t.Helper()
		cmd := exec.Command(launch.Path, args...)
		cmd.Env = launch.Env
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("jira %v: %v\n%s\n%s", args, err, out.String(), errOut.String())
		}
		var answer map[string]any
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			t.Fatalf("jira %v did not print JSON: %s", args, out.String())
		}
		if answer["ok"] != true {
			t.Fatalf("jira %v failed: %s", args, out.String())
		}
		return answer
	}
	t.Logf("jira version: %v", run("version", "--json")["data"])
	instances, _ := json.Marshal(run("instance", "list", "--json")["data"])
	t.Logf("jira instance list: %s", instances)
	if !bytes.Contains(instances, []byte("standin")) {
		t.Errorf("the tool does not see the instance the Portal rendered: %s", instances)
	}
	myself, _ := json.Marshal(run("myself", "--json")["data"])
	t.Logf("jira myself: %s", myself)
	if !bytes.Contains(myself, []byte("Alice From The Stand-in Jira")) {
		t.Errorf("the answer is not the stand-in Jira's: %s", myself)
	}
	if seen, err := os.ReadFile(os.Getenv("EFPD_E2E_SEEN")); err != nil {
		t.Errorf("what the stand-in Jira was sent: %v", err)
	} else if !bytes.Contains(seen, []byte("/rest/api/2/myself\tBearer ")) {
		t.Errorf("the stand-in Jira was not called as the Portal's sign-in rule says:\n%s", seen)
	}

	// The credential is in the tool's environment and in no file.
	var secret string
	for _, kv := range launch.Env {
		if strings.HasPrefix(kv, "EFPD_S1=") {
			secret = strings.TrimPrefix(kv, "EFPD_S1=")
		}
	}
	if secret == "" {
		t.Fatal("the tool was handed no credential")
	}
	for _, kv := range launch.Env {
		if strings.HasPrefix(kv, "EFP_CONFIG=") {
			file, err := os.ReadFile(strings.TrimPrefix(kv, "EFP_CONFIG="))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("the tool's configuration file: %s", file)
			if bytes.Contains(file, []byte(secret)) || !bytes.Contains(file, []byte("${EFPD_S1}")) {
				t.Errorf("the configuration file holds the credential itself")
			}
		}
	}

	// The member removes this PC on the Portal's own page: the app finds out
	// at its next call and signs itself out.
	devices := read(web.Get(portal + "/desktop/devices"))
	if !strings.Contains(devices, host) {
		t.Errorf("the Portal's list of computers does not name this PC:\n%s", devices)
	}
	id := regexp.MustCompile(`name="id" value="(\d+)"`).FindStringSubmatch(devices)
	if id == nil {
		t.Fatalf("the list has nothing to remove:\n%s", devices)
	}
	read(web.PostForm(portal+"/desktop/devices/remove", url.Values{"id": {id[1]}, "token": {field(devices, "token")}}))
	err = m.Refresh(context.Background())
	if st := m.Status(); st.SignedIn || len(st.Connectors) != 0 {
		t.Fatalf("after the PC was removed on the Portal (refresh: %v): %+v", err, st)
	}
	if _, err := m.Lookup("jira"); err == nil {
		t.Fatal("jira may still run after the sign-in ended")
	}
	fmt.Fprintln(os.Stderr, "end to end against the Portal's own code: passed")
}
