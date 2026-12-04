package lorica

import (
	"reflect"
	"testing"
)

func TestParseList(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want map[string]string // sandbox name -> state
	}{
		{"plain columns", "NAME                 STATE     AGENT      WORKSPACE\n" +
			"opencode-lor-work    running   opencode   C:\\workspace\\lor-work\n" +
			"opencode-billing     stopped   opencode   C:\\workspace\\billing\n",
			map[string]string{"opencode-lor-work": "running", "opencode-billing": "stopped"}},
		{"other headers and CRLF", "SANDBOX      AGENT     STATUS          CREATED\r\n" +
			"work         opencode  Running (2h)    3 days ago\r\n" +
			"old_one      opencode  Stopped         2 weeks ago\r\n",
			map[string]string{"work": "running", "old_one": "stopped"}},
		{"box drawing", "┌──────────┬─────────┐\n│ NAME     │ STATE   │\n├──────────┼─────────┤\n│ alpha    │ running │\n│ beta     │ exited  │\n└──────────┴─────────┘\n",
			map[string]string{"alpha": "running", "beta": "unknown"}},
		{"no header", "alpha running\nbeta stopped\n", map[string]string{"alpha": "running", "beta": "stopped"}},
		{"an empty cell keeps later columns in place", "NAME     AGENT      STATE\nalpha               stopped\n",
			map[string]string{"alpha": "stopped"}},
		{"empty", "\n", map[string]string{}},
		{"only a header", "NAME   STATE\n", map[string]string{}},
		{"a message instead of a table", "No sandboxes found. Run `lor run` to create one.\n", map[string]string{}},
	}
	for _, c := range cases {
		got := map[string]string{}
		for _, sb := range ParseList(c.out) {
			got[sb.Name] = sb.State
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseListKeepsColumns(t *testing.T) {
	list := ParseList("NAME    STATE     WORKSPACE\nalpha   running   C:\\workspace\\my project\n")
	if len(list) != 1 || list[0].Fields["workspace"] != `C:\workspace\my project` {
		t.Fatalf("got %+v", list)
	}
}

func TestCreateArgs(t *testing.T) {
	got := CreateArgs(CreateOptions{Name: "a-1", Workspace: `C:\workspace\a`, Memory: "8g", CPUs: 4, KitDir: `C:\workspace\.kit`})
	want := []string{"run", "opencode", "-w", `C:\workspace\a`, "--name", "a-1", "-m", "8g", "--cpus", "4",
		"--mount", `src=C:\workspace\.kit,dst=/mnt/efp,ro`, "--", "--version"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestPlain(t *testing.T) {
	drawn := "\x1b[?25l\x1b[2J\x1b[m\x1b[H\x1b]0;lor run\x07" +
		"Pulling template  10%\rPulling template 100%\r\n" +
		"\x1b[32mStarting sandbox\x1b[0m   \r\n\r\n" +
		"\x1b(B1.19.3\x1b[K\r\n\x1b]0;done\x1b\\\x1b[?25h"
	want := "Pulling template 100%\nStarting sandbox\n1.19.3"
	if got := plain(drawn); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{"a": true, "opencode-lor_work2": true, "": false, "a b": false, "a;rm": false, "名字": false} {
		if ValidName(name) != want {
			t.Errorf("ValidName(%q) != %v", name, want)
		}
	}
}
