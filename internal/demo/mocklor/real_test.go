package mocklor

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestARealServerReadsSparksConfigurationAsThisMachineHasIt(t *testing.T) {
	workspace := t.TempDir()
	folder := filepath.Join(workspace, ".spark")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	// As Spark writes it for a sandbox (internal/chat/hub.go).
	written := `{"instructions": ["/workspace/.spark/TOOLS.md", "/workspace/.spark/kit/instructions/*.md"],
		"skills": {"paths": ["/workspace/.spark/kit/skills"]}}`
	if err := os.WriteFile(filepath.Join(folder, "opencode.json"), []byte(written), 0o644); err != nil {
		t.Fatal(err)
	}
	over := filepath.Join(t.TempDir(), "over.json")
	laid := `{"model": "stub/stub-1", "instructions": ["/etc/more.md"], "skills": {"urls": []},
		"provider": {"stub": {"options": {"baseURL": "http://127.0.0.1:1/v1"}}}}`
	if err := os.WriteFile(over, []byte(laid), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOCKLOR_OPENCODE_CONFIG", over)

	data, err := realConfig(folder, workspace)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		// The sandbox's paths are places in the project folder; what is laid over follows them.
		"instructions": []any{
			filepath.Join(folder, "TOOLS.md"), filepath.Join(folder, "kit", "instructions", "*.md"), "/etc/more.md",
		},
		"skills":   map[string]any{"paths": []any{filepath.Join(folder, "kit", "skills")}, "urls": []any{}},
		"model":    "stub/stub-1",
		"provider": map[string]any{"stub": map[string]any{"options": map[string]any{"baseURL": "http://127.0.0.1:1/v1"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the server is given\n%v\nand should be given\n%v", got, want)
	}

	// With nothing written and nothing laid over, it starts with OpenCode's own.
	t.Setenv("MOCKLOR_OPENCODE_CONFIG", "")
	if data, err := realConfig(t.TempDir(), workspace); err != nil || string(data) != "{}" {
		t.Fatalf("with no configuration: %q, %v", data, err)
	}
}

func TestARealServerIsGivenACopyOfASignIn(t *testing.T) {
	from := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(from, []byte(`{"openai":{"type":"oauth"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(t.TempDir(), "data")
	if err := signIn(from, data); err != nil {
		t.Fatal(err)
	}
	// Where OpenCode looks for it under the data folder it is started with.
	got, err := os.ReadFile(filepath.Join(data, "opencode", "auth.json"))
	if err != nil || string(got) != `{"openai":{"type":"oauth"}}` {
		t.Fatalf("the server's copy: %q, %v", got, err)
	}
	if err := signIn(filepath.Join(t.TempDir(), "none.json"), data); err == nil {
		t.Fatal("a sign-in that is not there was given")
	}
}

// MOCKLOR_OPENCODE_HIDE takes away paths inside the project folder and
// nothing else: an empty entry is none, and a path that is absolute, or that
// is the project folder or leads out of it, is refused before anything is
// taken away.
func TestOnlyPathsInsideTheProjectAreHidden(t *testing.T) {
	above := t.TempDir()
	workspace := filepath.Join(above, "project")
	for _, name := range []string{"a/SKILL.md", "b/c/SKILL.md", "kept.txt"} {
		path := filepath.Join(workspace, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	beside := filepath.Join(above, "beside.txt")
	if err := os.WriteFile(beside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	there := func(name string) bool {
		_, err := os.Stat(filepath.Join(workspace, filepath.FromSlash(name)))
		return err == nil
	}
	sep := string(os.PathListSeparator)

	if err := hide(workspace, "a"+sep+sep+" "+sep+"b/c"+sep); err != nil {
		t.Fatal(err)
	}
	if there("a") || there("b/c") || !there("b") || !there("kept.txt") {
		t.Fatalf("after a, b/c and empty entries were hidden: a %v, b/c %v, b %v, kept.txt %v", there("a"), there("b/c"), there("b"), there("kept.txt"))
	}
	for _, bad := range []string{"..", ".", "b/..", "b/../..", "../beside.txt", filepath.Join(above, "beside.txt"), "/kept.txt"} {
		if err := hide(workspace, "b"+sep+bad); err == nil {
			t.Errorf("%q was taken for a path in the project folder", bad)
		}
		if !there("b") || !there("kept.txt") {
			t.Fatalf("with %q refused, something was taken away", bad)
		}
	}
	if _, err := os.Stat(beside); err != nil {
		t.Fatalf("the file beside the project folder: %v", err)
	}
}

// The other agents' skills are offered only by a server whose project folder
// is a repository's top: OpenCode then looks no further up.
func TestOnlyARepositorysTopHasNothingAboveItLookedAt(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	top := t.TempDir()
	inside := filepath.Join(top, "inside")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if gitTop(top) || gitTop(inside) {
		t.Fatal("a folder outside a repository is taken for a repository's top")
	}
	if out, err := exec.Command("git", "init", "-q", top).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, strings.TrimSpace(string(out)))
	}
	if !gitTop(top) {
		t.Error("the top of a repository is not taken for one")
	}
	if gitTop(inside) {
		t.Error("a folder inside a repository is taken for its top")
	}
}
