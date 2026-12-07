package lorica_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/mocklor"
	"engineering-flow-platform-spark/internal/lorica"
)

// The test binary doubles as the lor executable: started with this variable
// set, it behaves as the stand-in and never reaches the tests.
func TestMain(m *testing.M) {
	if os.Getenv("EFP_TEST_MOCKLOR") == "1" {
		os.Exit(mocklor.Main(os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func standIn(t *testing.T, env ...string) (*lorica.Client, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	workspace := filepath.Join(dir, "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	lor := &lorica.Client{Path: self, Env: append([]string{
		"EFP_TEST_MOCKLOR=1", "MOCKLOR_HOME=" + filepath.Join(dir, "lor"), "MOCKLOR_NEED_CONSOLE=1"}, env...)}
	return lor, workspace
}

func state(t *testing.T, lor *lorica.Client, name string) string {
	t.Helper()
	list, err := lor.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, sb := range list {
		if sb.Name == name {
			return sb.State
		}
	}
	return "missing"
}

// `lor run` refuses to work through pipes. Create and Start give it a console,
// so a sandbox can be made and started again with no terminal open.
func TestCreateAndStartWithoutATerminal(t *testing.T) {
	lor, workspace := standIn(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if runtime.GOOS == "windows" {
		args := lorica.CreateArgs(lorica.CreateOptions{Name: "piped", Workspace: workspace})
		if _, err := lor.Output(ctx, args...); err == nil || !strings.Contains(err.Error(), "console") {
			t.Fatalf("through pipes, run should be refused for want of a console; got %v", err)
		}
		if got := state(t, lor, "piped"); got != "missing" {
			t.Fatalf("the refused run left a sandbox behind: %s", got)
		}
	}

	out, err := lor.Create(ctx, lorica.CreateOptions{Name: "demo", Workspace: workspace})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.Contains(out, "1.19.3-demo") {
		t.Errorf("what lor printed in the console was not read back: %q", out)
	}
	if strings.ContainsAny(out, "\x1b\x07\r") {
		t.Errorf("console escapes left in the text: %q", out)
	}
	if got := state(t, lor, "demo"); got != "running" {
		t.Fatalf("after create the sandbox is %s", got)
	}

	if err := lor.Stop(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, lor, "demo"); got != "stopped" {
		t.Fatalf("after stop the sandbox is %s", got)
	}
	if err := lor.Start(ctx, "demo"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if got := state(t, lor, "demo"); got != "running" {
		t.Fatalf("after start the sandbox is %s", got)
	}
}

// What lor says when it fails comes back as readable text.
func TestStartFailureCarriesLorsWords(t *testing.T) {
	lor, _ := standIn(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := lor.Start(ctx, "nobody")
	if err == nil || !strings.Contains(err.Error(), `no agent or sandbox named "nobody"`) {
		t.Fatalf("got %v", err)
	}
}

// A lor that opens the agent's full screen anyway never returns. Once the
// sandbox shows as running, the call ends and closes the console.
func TestStartReturnsWhenTheAgentScreenStaysOpen(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the hidden console exists on Windows only")
	}
	defer lorica.Settle(100*time.Millisecond, 300*time.Millisecond)()
	lor, workspace := standIn(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := lor.Create(ctx, lorica.CreateOptions{Name: "demo", Workspace: workspace}); err != nil {
		t.Fatal(err)
	}
	if err := lor.Stop(ctx, "demo"); err != nil {
		t.Fatal(err)
	}

	lor.Env = append(lor.Env, "MOCKLOR_RUN_STAYS=1")
	began := time.Now()
	if err := lor.Start(ctx, "demo"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("start took %s", took)
	}
	if got := state(t, lor, "demo"); got != "running" {
		t.Fatalf("after start the sandbox is %s", got)
	}
}
