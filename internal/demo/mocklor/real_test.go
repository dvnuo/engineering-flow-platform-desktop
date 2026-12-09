package mocklor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
