package hosttools_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/hosttools"
)

func TestInspectImageGetsAConfigurationOfItsOwnForEachRun(t *testing.T) {
	// The member's own inspect-image settings are not the agent's.
	t.Setenv("INSPECT_IMAGE_CONFIG", filepath.Join(t.TempDir(), "members-own.yaml"))
	d := newDesk(t)

	// A copy a run left when the app ended under it goes when the app starts.
	leftover := filepath.Join(d.data, "tools", "inspect-image", "run-left")
	if err := os.MkdirAll(leftover, 0o700); err != nil {
		t.Fatal(err)
	}
	d.open()
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("the leftover copy is still there (%v)", err)
	}

	d.signIn()
	row := d.switchOn("image_analysis")
	if len(row.Tools) != 1 || row.Tools[0].Command != "inspect-image" || !strings.Contains(commands(d.m), "inspect-image") {
		t.Fatalf("%+v; commands %q", row, commands(d.m))
	}

	launch, err := d.m.Lookup("inspect-image")
	if err != nil {
		t.Fatal(err)
	}
	path := env(launch, "EFP_CONFIG")
	if filepath.Base(path) != "config.yaml" || !strings.HasPrefix(path, filepath.Join(d.data, "tools", "inspect-image", "run-")) {
		t.Fatalf("EFP_CONFIG = %q", path)
	}
	var config struct {
		InspectImage struct {
			Provider string `json:"provider"`
		} `json:"inspect_image"`
		AIPlatform struct {
			Auth map[string]string `json:"auth"`
		} `json:"ai_platform"`
		Copilot struct {
			Auth map[string]string `json:"auth"`
		} `json:"copilot"`
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &config) != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	auth := config.AIPlatform.Auth
	token := auth["token_file"]
	if config.InspectImage.Provider != "ai_platform" || auth["password"] != "${EFPD_S1}" || auth["username"] != "demo" ||
		filepath.Dir(token) != filepath.Join(d.data, "tools", "state", "image_analysis") {
		t.Fatalf("the copy:\n%s", data)
	}
	if got := config.Copilot.Auth["copilot_token_file"]; !strings.HasPrefix(got, filepath.Dir(path)) {
		t.Errorf("copilot_token_file = %q, want one of this run's", got)
	}
	if env(launch, "EFPD_S1") != "made-up-ai-platform-password" || env(launch, "INSPECT_IMAGE_CONFIG") != "" {
		t.Errorf("EFPD_S1 %q, INSPECT_IMAGE_CONFIG %q", env(launch, "EFPD_S1"), env(launch, "INSPECT_IMAGE_CONFIG"))
	}
	launch.Cleanup()
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("the copy outlived the run (%v)", err)
	}

	// Through the runner: the tool rewrites its copy and keeps its token, and
	// the copy is gone after the run.
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)
	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"inspect-image", "renew"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 || !strings.Contains(answer.Out, "renewed") || strings.Contains(answer.Out, "made-up-ai-platform-password") {
		t.Fatalf("%v, %+v", err, answer)
	}
	if kept, err := os.ReadFile(token); err != nil || string(kept) != "token: made-up-jwt\n" {
		t.Fatalf("the token (%v): %q", err, kept)
	}
	if left, _ := os.ReadDir(filepath.Join(d.data, "tools", "inspect-image")); len(left) != 0 {
		t.Fatalf("runs left %d folders behind", len(left))
	}

	// What is not run, and files outside the project folder.
	for _, args := range [][]string{
		{"inspect-image", "auth", "login"},
		{"inspect-image", "inspect", "--config", "/workspace/mine.yaml", "--image", "/workspace/a.png"},
		{"inspect-image", "inspect", "--image", "/home/sandbox/a.png", "--prompt", "what is it"},
		{"inspect-image", "inspect", "--image", "/workspace/a.png", "--out", "/workspace/../out.json"},
	} {
		answer, _ := hosttools.Call(context.Background(), runner.Folder, args, "/workspace", nil)
		if answer.Exit != hosttools.ExitRefused || !strings.Contains(answer.Err, "inspect-image") {
			t.Errorf("%s: %+v", strings.Join(args, " "), answer)
		}
	}

	// The token goes with the settings it was made with: a changed account
	// on the Portal, and the connector switched off.
	d.portal.Reconfigure("image_analysis", map[string]any{"version": 1,
		"inspect_image": map[string]any{"provider": "ai_platform"},
		"ai_platform": map[string]any{
			"chat": map[string]any{"host": "https://aip.demo.example"}, "ib2b": map[string]any{"host": "https://sts.demo.example"},
			"auth": map[string]any{"username": "someone-else", "password": "${EFPD_S1}", "usercase": "efp-demo"},
		}}, map[string]any{"EFPD_S1": "another-password"})
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(token); !os.IsNotExist(err) {
		t.Fatalf("the token outlived the account it was made for (%v)", err)
	}
	if err := os.MkdirAll(filepath.Dir(token), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("token: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.m.SetEnabled("image_analysis", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(token); !os.IsNotExist(err) {
		t.Fatalf("the token outlived the switch (%v)", err)
	}
}

// TestARealInspectImage runs the real inspect-image, not a stand-in, the way
// the app runs it, against a stand-in for AI Platform. It needs a build of it
// and is skipped otherwise:
//
//	EFPD_E2E_INSPECT_IMAGE   the program (go build ./cmd/inspect-image in the tools repository)
func TestARealInspectImage(t *testing.T) {
	path := os.Getenv("EFPD_E2E_INSPECT_IMAGE")
	if path == "" {
		t.Skip("no inspect-image to run (EFPD_E2E_INSPECT_IMAGE)")
	}
	program, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const header = "X-Demo-Trust-Token"
	var exchanges, answers atomic.Int32
	aip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/ib2b":
			given, _ := body["input_token_state"].(map[string]any)
			if given["username"] != "demo" || given["password"] != "made-up-ai-platform-password" {
				http.Error(w, `{"error": "wrong account"}`, http.StatusUnauthorized)
				return
			}
			exchanges.Add(1)
			_, _ = w.Write([]byte(`{"issued_token": "made-up-jwt"}`))
		case "/chat":
			if r.Header.Get(header) != "made-up-jwt" || body["user"] != "efp-demo" || body["model"] != "gpt-5.4" {
				http.Error(w, `{"error": "not signed in"}`, http.StatusUnauthorized)
				return
			}
			answers.Add(1)
			_, _ = w.Write([]byte(`{"choices": [{"message": {"role": "assistant", "content": "{\"answer\": \"One red dot.\", \"visible_text\": \"\"}"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(aip.Close)

	d := newDesk(t)
	d.portal.SetFile(fakeportal.File{Name: "inspect-image", About: "Image analysis", Config: true, Data: program})
	d.portal.Reconfigure("image_analysis", map[string]any{"version": 1,
		"inspect_image": map[string]any{"provider": "ai_platform", "defaults": map[string]any{"model": "gpt-5.4"}, "limits": map[string]any{"max_image_bytes": 25 << 20}},
		"ai_platform": map[string]any{
			"chat": map[string]any{"host": aip.URL, "uri": "/chat"},
			"ib2b": map[string]any{"host": aip.URL, "uri": "/ib2b"},
			"auth": map[string]any{"username": "demo", "password": "${EFPD_S1}", "usercase": "efp-demo", "trust_token_header": header},
		}}, map[string]any{"EFPD_S1": "made-up-ai-platform-password"})
	d.m.Stand = "" // the real program, not the test's stand-in
	d.signIn()
	d.switchOn("image_analysis")

	workspace := t.TempDir()
	picture := image.NewRGBA(image.Rect(0, 0, 4, 4))
	picture.Set(1, 1, color.RGBA{R: 255, A: 255})
	var shot bytes.Buffer
	if err := png.Encode(&shot, picture); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "dot.png"), shot.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)

	// Twice: the first run signs in, the second uses the token the first kept.
	for run := 1; run <= 2; run++ {
		answer, err := hosttools.Call(context.Background(), runner.Folder,
			[]string{"inspect-image", "inspect", "--image", "/workspace/dot.png", "--prompt", "What is in it?", "--json"}, "/workspace", nil)
		if err != nil || answer.Exit != 0 || !strings.Contains(answer.Out, "One red dot.") {
			t.Fatalf("run %d: %v, %+v", run, err, answer)
		}
		if strings.Contains(answer.Out+answer.Err, "made-up-ai-platform-password") || strings.Contains(answer.Out+answer.Err, "made-up-jwt") {
			t.Fatalf("run %d printed a credential: %+v", run, answer)
		}
	}
	if exchanges.Load() != 1 || answers.Load() != 2 {
		t.Fatalf("%d sign-ins and %d answers, want 1 and 2", exchanges.Load(), answers.Load())
	}
	kept, _ := filepath.Glob(filepath.Join(d.data, "tools", "state", "image_analysis", "ai_platform_token-*"))
	if len(kept) != 1 {
		t.Fatalf("tokens kept: %v", kept)
	}
	if token, err := os.ReadFile(kept[0]); err != nil || !strings.Contains(string(token), "made-up-jwt") {
		t.Fatalf("the token (%v): %q", err, token)
	}
	if left, _ := os.ReadDir(filepath.Join(d.data, "tools", "inspect-image")); len(left) != 0 {
		t.Fatalf("runs left %d folders behind", len(left))
	}
}
