package localdevices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/devices"
)

// The test binary stands in for Appium when FAKE_APPIUM is set: it answers
// --version, driver list, and as a server /status and /appium/sessions.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_APPIUM"); mode != "" {
		fakeAppium(mode, os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func fakeAppium(mode string, args []string) {
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if os.Getenv("EFP_SECRET") != "" {
		fmt.Println("saw Spark's settings")
		os.Exit(3)
	}
	switch {
	case len(args) > 0 && args[0] == "--version":
		fmt.Println("3.1.0")
		return
	case len(args) > 2 && args[0] == "driver" && args[1] == "list":
		fmt.Println("\x1b[33m- Listing installed drivers\x1b[0m")
		fmt.Println(`{"uiautomator2":{"version":"4.2.0","installed":true}}`)
		return
	case len(args) > 2 && args[0] == "driver" && args[1] == "doctor":
		fmt.Println("\x1b[31m✖ ANDROID_HOME is NOT set\x1b[0m")
		os.Exit(1)
	}
	if mode == "fail" {
		fmt.Fprintln(os.Stderr, "Error: boom, the driver is broken")
		os.Exit(1)
	}
	port := ""
	for i, a := range args {
		if a == "--port" && i+1 < len(args) {
			port = args[i+1]
		}
	}
	if mode == "taken" && os.Getenv("FAKE_TAKEN_ONCE") != "" {
		if _, err := os.Stat(os.Getenv("FAKE_TAKEN_ONCE")); err != nil {
			_ = os.WriteFile(os.Getenv("FAKE_TAKEN_ONCE"), []byte("x"), 0o600)
			fmt.Println("Error: listen EADDRINUSE: address already in use 127.0.0.1:" + port)
			os.Exit(1)
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		fmt.Println("Error: listen EADDRINUSE")
		os.Exit(1)
	}
	if f := os.Getenv("FAKE_STARTS"); f != "" {
		fh, _ := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(fh, port)
		fh.Close()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value":{"ready":true,"build":{"version":"3.1.0"}}}`)
	})
	mux.HandleFunc("/appium/sessions", func(w http.ResponseWriter, r *http.Request) {
		if mode == "busy" {
			fmt.Fprint(w, `{"value":[{"id":"abc"}]}`)
			return
		}
		fmt.Fprint(w, `{"value":[]}`)
	})
	_ = http.Serve(l, mux)
}

func fakeProgram(t *testing.T, mode string) func() (Program, error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_APPIUM", mode)
	return func() (Program, error) {
		return Program{Path: exe, Args: []string{"-test.run=^$", "--"}}, nil
	}
}

func newAppium(t *testing.T, mode string) *Appium {
	a := &Appium{LogDir: t.TempDir(), Find: fakeProgram(t, mode)}
	t.Cleanup(a.Stop)
	return a
}

func TestEnsureStartsOnceAndStops(t *testing.T) {
	starts := filepath.Join(t.TempDir(), "starts")
	t.Setenv("FAKE_STARTS", starts)
	t.Setenv("EFP_SECRET", "x") // Appium must not see it
	a := newAppium(t, "ok")
	want := a.URL()
	var wg sync.WaitGroup
	urls := make([]string, 3)
	errs := make([]error, 3)
	for i := range urls {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			urls[i], errs[i] = a.Ensure(context.Background())
		}(i)
	}
	wg.Wait()
	for i := range urls {
		if errs[i] != nil || urls[i] != want {
			t.Fatalf("Ensure %d = %q, %v; want %q", i, urls[i], errs[i], want)
		}
	}
	if data, _ := os.ReadFile(starts); strings.Count(string(data), "\n") != 1 {
		t.Fatalf("Appium started %q times, want once", data)
	}
	st := a.Status()
	if st.State != running || st.Version != "3.1.0" || st.URL != want {
		t.Fatalf("status = %+v", st)
	}
	a.Stop()
	if st := a.Status(); st.State != stopped {
		t.Fatalf("after Stop: %+v", st)
	}
	for i := 0; ; i++ {
		resp, err := http.Get(want + "/status")
		if err != nil {
			break
		}
		resp.Body.Close()
		if i == 40 {
			t.Fatal("Appium still answers after Stop")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if url, err := a.Ensure(context.Background()); err != nil || url != want {
		t.Fatalf("Ensure after Stop = %q, %v; want the same port again", url, err)
	}
}

func TestEnsureSaysWhyAppiumFailed(t *testing.T) {
	a := newAppium(t, "fail")
	_, err := a.Ensure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom, the driver is broken") {
		t.Fatalf("Ensure = %v, want Appium's own words", err)
	}
	if st := a.Status(); st.State != failed || !strings.Contains(st.Error, "boom") {
		t.Fatalf("status = %+v", st)
	}
}

func TestEnsureWithoutAppium(t *testing.T) {
	a := &Appium{LogDir: t.TempDir(), Find: func() (Program, error) { return Program{}, ErrNoAppium }}
	if _, err := a.Ensure(context.Background()); !errors.Is(err, ErrNoAppium) {
		t.Fatalf("Ensure = %v", err)
	}
	if st := a.Status(); st.State != failed {
		t.Fatalf("status = %+v", st)
	}
}

func TestEnsureMovesOffATakenPort(t *testing.T) {
	t.Setenv("FAKE_TAKEN_ONCE", filepath.Join(t.TempDir(), "taken"))
	a := newAppium(t, "taken")
	first := a.URL()
	url, err := a.Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if url == first {
		t.Fatalf("still on %s after EADDRINUSE", url)
	}
}

func TestIdleAppiumStops(t *testing.T) {
	a := newAppium(t, "ok")
	a.IdleAfter = time.Millisecond
	a.checkEvery = 50 * time.Millisecond
	if _, err := a.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.Status().State != stopped {
		if time.Now().After(deadline) {
			t.Fatal("idle Appium was not stopped")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAppiumWithASessionKeepsRunning(t *testing.T) {
	a := newAppium(t, "busy")
	a.IdleAfter = time.Millisecond
	a.checkEvery = 30 * time.Millisecond
	if _, err := a.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if st := a.Status(); st.State != running {
		t.Fatalf("Appium with an open session was stopped: %+v", st)
	}
}

func TestCheckFindsAppiumAndDriver(t *testing.T) {
	a := newAppium(t, "ok")
	r := Check(context.Background(), a)
	rows := map[string]Row{}
	for _, row := range r.Rows {
		rows[row.ID] = row
	}
	if rows["appium"].State != rowOK || rows["appium"].Detail != "3.1.0" {
		t.Fatalf("appium row = %+v", rows["appium"])
	}
	if rows["uiautomator2"].State != rowOK || rows["uiautomator2"].Detail != "4.2.0" {
		t.Fatalf("uiautomator2 row = %+v", rows["uiautomator2"])
	}
	if rows["server"].State != rowOff {
		t.Fatalf("server row = %+v", rows["server"])
	}
	if runtime.GOOS == "darwin" {
		if rows["xcuitest"].State != rowMissing {
			t.Fatalf("xcuitest row = %+v", rows["xcuitest"])
		}
	} else if _, ok := rows["xcuitest"]; ok {
		t.Fatal("xcuitest is checked only on a Mac")
	}
	for _, id := range []string{"adb", "phones", "sdk", "java", "node"} {
		if _, ok := rows[id]; !ok {
			t.Fatalf("no %s row in %+v", id, r.Rows)
		}
	}
}

func TestCheckWithoutAppium(t *testing.T) {
	a := &Appium{LogDir: t.TempDir(), Find: func() (Program, error) { return Program{}, ErrNoAppium }}
	r := Check(context.Background(), a)
	for _, row := range r.Rows {
		if (row.ID == "appium" || row.ID == "uiautomator2") && row.State != rowMissing {
			t.Fatalf("%s row = %+v", row.ID, row)
		}
	}
}

func TestDoctorReturnsWhatAppiumSaid(t *testing.T) {
	a := newAppium(t, "ok")
	said, err := Doctor(context.Background(), a, "uiautomator2")
	if err != nil || !strings.Contains(said, "ANDROID_HOME is NOT set") || strings.Contains(said, "\x1b") {
		t.Fatalf("Doctor = %q, %v", said, err)
	}
	if _, err := Doctor(context.Background(), a, "espresso; rm"); err == nil {
		t.Fatal("Doctor ran an unknown driver")
	}
}

func TestParseDrivers(t *testing.T) {
	got, err := parseDrivers("✔ Listing installed drivers\n" +
		`{"uiautomator2":{"version":"4.2.0","installed":true},"xcuitest":{"installed":false},"espresso":{"version":"3.0.0"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["uiautomator2"] != "4.2.0" || got["espresso"] != "3.0.0" {
		t.Fatalf("drivers = %v", got)
	}
	if _, ok := got["xcuitest"]; ok {
		t.Fatalf("a driver not installed was listed: %v", got)
	}
	if _, err := parseDrivers("nothing here"); err == nil {
		t.Fatal("no error for no list")
	}
}

func TestCountSimulators(t *testing.T) {
	list := map[string]any{"devices": map[string]any{
		"com.apple.CoreSimulator.SimRuntime.iOS-18-0":   []map[string]string{{"state": "Booted"}, {"state": "Shutdown"}},
		"com.apple.CoreSimulator.SimRuntime.watchOS-11": []map[string]string{{"state": "Shutdown"}},
	}}
	data, _ := json.Marshal(list)
	if all, booted := countSimulators(string(data)); all != 2 || booted != 1 {
		t.Fatalf("countSimulators = %d, %d", all, booted)
	}
}

func TestPhonesRow(t *testing.T) {
	if r := phonesRow(nil); r.State != rowWarning || r.Detail != "0" {
		t.Fatalf("no phones: %+v", r)
	}
	r := phonesRow([]devices.Phone{{Serial: "a", State: "device"}, {Serial: "b", State: "unauthorized"}})
	if r.State != rowWarning || r.Detail != "1/2" {
		t.Fatalf("one unauthorized: %+v", r)
	}
	if r := phonesRow([]devices.Phone{{Serial: "a", State: "device"}}); r.State != rowOK {
		t.Fatalf("one ready: %+v", r)
	}
}

func TestProgramAtRunsAppiumsScriptWithNode(t *testing.T) {
	dir := t.TempDir()
	node := "node"
	shim := "appium"
	if runtime.GOOS == "windows" {
		node, shim = "node.exe", "appium.cmd"
	}
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, shim), "@echo off")
	write(filepath.Join(dir, node), "")
	write(filepath.Join(dir, "node_modules", "appium", "package.json"), `{"name":"appium","bin":{"appium":"./index.js"}}`)
	write(filepath.Join(dir, "node_modules", "appium", "index.js"), "")
	t.Setenv("PATH", t.TempDir())
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("findNode looks in fixed folders first on Linux")
	}
	p, err := programAt(filepath.Join(dir, shim))
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != filepath.Join(dir, node) || len(p.Args) != 1 || p.Args[0] != filepath.Join(dir, "node_modules", "appium", "index.js") {
		t.Fatalf("program = %+v", p)
	}
}

func TestProgramAtRefusesALoneShim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("npm's .cmd shims are Windows'")
	}
	dir := t.TempDir()
	shim := filepath.Join(dir, "appium.cmd")
	if err := os.WriteFile(shim, []byte("@echo off"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := programAt(shim); !errors.Is(err, ErrNoAppium) {
		t.Fatalf("programAt = %v", err)
	}
}

func TestEnvironmentDropsSparksSettings(t *testing.T) {
	t.Setenv("EFP_CONFIG", "secret")
	t.Setenv("EFPD_THING", "x")
	t.Setenv("KEEP_ME", "1")
	env := environment(filepath.Join("some", "node", "node"))
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "EFP_CONFIG=") || strings.Contains(joined, "EFPD_THING=") || !strings.Contains(joined, "KEEP_ME=1") {
		t.Fatalf("environment = %v", env)
	}
	var path string
	for _, pair := range env {
		if strings.HasPrefix(strings.ToUpper(pair), "PATH=") {
			path = pair[5:]
		}
	}
	if !strings.HasPrefix(path, filepath.Join("some", "node")+string(os.PathListSeparator)) {
		t.Fatalf("node's folder is not first on the PATH: %q", path)
	}
}

func TestLastLinesAndPlain(t *testing.T) {
	if got := lastLines("a\r\n\r\nb\nc\n", 2); got != "b / c" {
		t.Fatalf("lastLines = %q", got)
	}
	if got := plain("\x1b[31mred\x1b[0m"); got != "red" {
		t.Fatalf("plain = %q", got)
	}
}
