package hosttools

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Answer is what a tool returned.
type Answer struct {
	Out  string
	Err  string
	Exit int
}

// ErrNoAnswer says nothing picked the request up: the app is not running, or
// the agent is not connected.
var ErrNoAnswer = errors.New("EFP Desktop is not answering")

// Call asks for a tool the way the sandbox's command does, and waits for the
// answer. It is that command in Go: the stand-in sandbox of the demo mode and
// the tests use it. folder is the app's folder in the project, dir the
// directory as the sandbox names it.
func Call(ctx context.Context, folder string, argv []string, dir string, stdin []byte) (Answer, error) {
	if len(argv) == 0 {
		return Answer{}, errors.New("no tool was named")
	}
	random := make([]byte, 4)
	_, _ = rand.Read(random)
	id := fmt.Sprintf("%d-%d-%s", time.Now().Unix(), os.Getpid(), hex.EncodeToString(random))
	requests := filepath.Join(folder, RequestsDir)
	tmp, req := filepath.Join(requests, "."+id), filepath.Join(requests, id)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return Answer{}, err
	}
	var args bytes.Buffer
	for _, a := range argv {
		args.WriteString(a)
		args.WriteByte(0)
	}
	if err := os.WriteFile(filepath.Join(tmp, "argv"), args.Bytes(), 0o644); err != nil {
		return Answer{}, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "cwd"), []byte(dir+"\n"), 0o644); err != nil {
		return Answer{}, err
	}
	if stdin != nil {
		if err := os.WriteFile(filepath.Join(tmp, "stdin"), stdin, 0o644); err != nil {
			return Answer{}, err
		}
	}
	if err := os.Rename(tmp, req); err != nil {
		return Answer{}, err
	}
	defer os.RemoveAll(req)

	asked := time.Now()
	var gaveUp time.Time // when ctx ended; the tool gets a moment to stop
	for beat := 0; ; beat++ {
		if beat%10 == 0 {
			_ = os.WriteFile(filepath.Join(req, "alive"), []byte(strconv.Itoa(beat)+"\n"), 0o644)
		}
		if data, err := os.ReadFile(filepath.Join(req, "exit")); err == nil {
			if code, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				out, _ := os.ReadFile(filepath.Join(req, "out"))
				errOut, _ := os.ReadFile(filepath.Join(req, "err"))
				return Answer{Out: string(out), Err: string(errOut), Exit: code}, ctx.Err()
			}
		}
		if !gaveUp.IsZero() {
			if time.Since(gaveUp) > 5*time.Second {
				return Answer{}, ctx.Err()
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if _, err := os.Stat(filepath.Join(req, "ack")); err != nil && time.Since(asked) > 15*time.Second {
			return Answer{}, ErrNoAnswer
		}
		select {
		case <-ctx.Done():
			_ = os.WriteFile(filepath.Join(req, "cancel"), nil, 0o644)
			gaveUp = time.Now()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
