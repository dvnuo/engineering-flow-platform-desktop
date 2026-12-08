package desktop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
)

// runPhone runs efp phone against the demo's phones, from the project's top.
func runPhone(t *testing.T, bridge devices.Bridge, workspace string, args ...string) (string, error) {
	t.Helper()
	return phoneCommand(context.Background(), bridge, hosttools.BuiltinCall{
		Args: args, Dir: workspace, Workspace: workspace,
		Stdin: strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
	})
}

func TestEfpPhoneListsCopiesAndShoots(t *testing.T) {
	demo := &devices.Demo{}
	project := t.TempDir()

	out, err := runPhone(t, demo, project, "list")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"demo-phone  Android", "demo-harmony  HarmonyOS", "demo-iphone  iPhone"} {
		if !strings.Contains(strings.Join(strings.Fields(out), "  "), strings.Join(strings.Fields(want), "  ")) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}

	// Three phones: which one is for the member's assistant to say.
	if _, err := runPhone(t, demo, project, "media"); err == nil || !strings.Contains(err.Error(), "--phone") {
		t.Fatalf("media with three phones: %v", err)
	}
	out, err = runPhone(t, demo, project, "media", "--phone", "demo-iphone", "--limit", "2")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "TAKEN (HONG KONG)") || !strings.Contains(lines[3], "more, older") {
		t.Fatalf("media:\n%s", out)
	}
	for _, bad := range [][]string{{"media", "--limit", "0", "--phone", "demo-iphone"}, {"media", "x", "--phone", "demo-iphone"}, {"media", "--phone", "nope"}} {
		if _, err := runPhone(t, demo, project, bad...); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}

	// Pulled by the paths media lists, into /workspace/phone, at the size the phone has.
	list, _ := demo.Media(context.Background(), "demo-iphone")
	out, err = runPhone(t, demo, project, "pull", list[0].Path, list[1].Path, "--phone", "demo-iphone")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list[:2] {
		info, err := os.Stat(filepath.Join(project, "phone", m.Name))
		if err != nil || info.Size() != m.Size || !info.ModTime().Equal(m.Modified) {
			t.Errorf("%s: %v %v", m.Name, info, err)
		}
		if !strings.Contains(out, m.Path+" -> /workspace/phone/"+m.Name) {
			t.Errorf("pull said:\n%s", out)
		}
	}
	// Again: the names are taken, and the copies are numbered.
	if out, err = runPhone(t, demo, project, "pull", list[0].Path, "--phone", "demo-iphone"); err != nil || !strings.Contains(out, "-2.") {
		t.Fatalf("pulled again: %q %v", out, err)
	}
	if _, err := runPhone(t, demo, project, "pull", "/DCIM/100APPLE/IMG_9999.PNG", "--phone", "demo-iphone"); err == nil || !strings.Contains(err.Error(), "efp phone media") {
		t.Fatalf("a file media does not list: %v", err)
	}
	if _, err := runPhone(t, demo, project, "pull", list[0].Path, "--phone", "demo-iphone", "--to", "/etc"); err == nil || !strings.Contains(err.Error(), "not in /workspace") {
		t.Fatalf("out of the project: %v", err)
	}

	// A screenshot where it was named, or none from an iPhone.
	if out, err = runPhone(t, demo, project, "shot", "--phone", "demo-harmony", "now.png"); err != nil || out != "/workspace/now.png" {
		t.Fatalf("shot: %q %v", out, err)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "now.png")); !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatal("the shot is not a PNG")
	}
	if _, err := runPhone(t, demo, project, "shot", "--phone", "demo-iphone"); err == nil {
		t.Fatal("an iPhone took a screenshot")
	}
	if _, err := runPhone(t, demo, project, "remove", list[0].Path); err == nil {
		t.Fatal("efp phone removed a file")
	}
}

func TestEfpPhoneIsTheMembersToSwitchOff(t *testing.T) {
	a, _ := terminalApp(t)
	b := a.phoneBuiltin("demo")
	if b.Off() {
		t.Fatal("off before the member switched it off")
	}
	s := a.main.Settings()
	s.NoPhones = true
	if err := a.main.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if !b.Off() {
		t.Fatal("still on")
	}
	var out bytes.Buffer
	if code := b.Run(context.Background(), hosttools.BuiltinCall{Args: []string{"--help"}, Stdout: &out, Stderr: &out}); code != 0 || !strings.Contains(out.String(), "efp phone pull") {
		t.Fatalf("help: %d %s", code, out.String())
	}
}
