package mocklor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The test executable stands in for mocklor, a launcher and its actual
// server. Killing mocklor must close the server even without running defers.
func TestServerEndsWithMockLor(t *testing.T) {
	file := os.Getenv("SPARK_TEST_SERVER_PID")
	child := func(role string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestServerEndsWithMockLor$")
		cmd.Env = append(os.Environ(), "SPARK_TEST_SERVER_PID="+file, "SPARK_TEST_SERVER_ROLE="+role)
		return cmd
	}
	switch os.Getenv("SPARK_TEST_SERVER_ROLE") {
	case "mock":
		cmd := child("launcher")
		if err := apart(cmd); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "launcher":
		if err := child("server").Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "server":
		if err := os.WriteFile(file, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Second)
		return
	}
	file = filepath.Join(t.TempDir(), "server.pid")
	mock := child("mock")
	if err := mock.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mock.Process.Kill(); _ = mock.Wait() }()
	var pid int
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); {
		data, _ := os.ReadFile(file)
		if pid, _ = strconv.Atoi(string(data)); pid > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("server did not start")
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if err := mock.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if result, err := windows.WaitForSingleObject(handle, 3000); err != nil || result != windows.WAIT_OBJECT_0 {
		_ = windows.TerminateProcess(handle, 1)
		t.Fatalf("server outlived mocklor: wait=%d, %v", result, err)
	}
}
