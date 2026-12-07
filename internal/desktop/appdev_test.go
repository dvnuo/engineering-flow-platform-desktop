package desktop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/appdev"
	"engineering-flow-platform-spark/internal/hosttools"
)

// efp app opens the apps the assistant makes in Spark, and the one tried
// last beside its conversation.
func TestEfpAppKnowsTheAppsTheAssistantMakes(t *testing.T) {
	a, project := demoApp(t)
	one, err := a.AppNew("demo", "One", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AppNew("demo", "Two", ""); err != nil {
		t.Fatal(err)
	}
	var asked []appdev.Ask
	a.appDev().Send = func(ask appdev.Ask) error {
		asked = append(asked, ask)
		go a.AppDevAnswer(ask.ID, `{"name":"One","shown":true}`, "")
		return nil
	}
	open := func() (string, int) {
		var out, errOut bytes.Buffer
		code := a.appDev().Builtin("demo").Run(context.Background(), hosttools.BuiltinCall{Args: []string{"open"}, Dir: project, Workspace: project, Stdout: &out, Stderr: &errOut})
		return out.String() + errOut.String(), code
	}
	if out, code := open(); code != 1 || !strings.Contains(out, "/workspace/apps/one") || !strings.Contains(out, "/workspace/apps/two") {
		t.Fatalf("two apps: %d %q", code, out)
	}
	if _, err := a.AppTry("demo", one.Folder); err != nil {
		t.Fatal(err)
	}
	if out, code := open(); code != 0 || len(asked) != 1 || asked[0].Args["folder"] != one.Folder {
		t.Fatalf("tried last: %d %q %+v", code, out, asked)
	}
}

func TestAnAppIsTriedOnlyFromItsAssistantsProject(t *testing.T) {
	a, project := demoApp(t)
	made, err := a.AppNew("demo", "Mine", "")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := a.AppTry("demo", made.Folder)
	if err != nil || opened.Ask || opened.Session == "" || !opened.App.Local {
		t.Fatalf("tried: %+v %v", opened, err)
	}
	h, _ := a.appsHost()
	sess, ok := h.server.Session(opened.Session)
	if !ok || !sess.Dev {
		t.Fatal("a tried app does not get Spark's helper")
	}
	// From a folder on this computer, as before, it asks first and gets no helper.
	plain, err := a.AppOpenFolder(made.Folder)
	if err != nil || !plain.Ask {
		t.Fatalf("from a folder: %+v %v", plain, err)
	}
	if err := a.AppAllow(plain.App.ID); err != nil {
		t.Fatal(err)
	}
	if plain, err = a.AppOpenFolder(made.Folder); err != nil || plain.Session == "" {
		t.Fatalf("from a folder, allowed: %+v %v", plain, err)
	}
	if sess, ok := h.server.Session(plain.Session); !ok || sess.Dev {
		t.Fatal("an app opened from a folder got the helper")
	}

	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "efp-app.json"), []byte(`{"type":"spark","name":"Other","entry":"index.html"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AppTry("demo", elsewhere); err == nil || !strings.Contains(err.Error(), "not inside the project folder") {
		t.Fatalf("outside the project: %v", err)
	}
	if _, err := a.AppTry("nobody", made.Folder); err == nil {
		t.Fatal("an assistant that does not exist tried an app")
	}
	_ = project
}
