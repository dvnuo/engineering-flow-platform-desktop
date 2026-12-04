//go:build windows

package lorica

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// tail keeps the end of what a program printed.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) add(p []byte) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - 256<<10; extra > 0 {
		t.buf = t.buf[extra:]
	}
	t.mu.Unlock()
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// environment builds the block CreateProcess takes: NAME=value entries, each
// ended by a zero, the block by one more. A later entry replaces an earlier
// one with the same name.
func environment(vars []string) []uint16 {
	at := map[string]int{}
	var kept []string
	for _, entry := range vars {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			continue
		}
		key := strings.ToUpper(name)
		if i, seen := at[key]; seen {
			kept[i] = entry
			continue
		}
		at[key] = len(kept)
		kept = append(kept, entry)
	}
	var block []uint16
	for _, entry := range kept {
		block = append(block, utf16.Encode([]rune(entry))...)
		block = append(block, 0)
	}
	return append(block, 0)
}

// runConsole runs lor attached to a pseudo console: a real console as far as
// lor can tell, with no window. `lor run` expects a person at a terminal and
// refuses to work through the pipes every other call uses; this is what lets
// the app create and start sandboxes by itself. What lor draws there is
// returned as text.
//
// settled, when given, is asked now and then whether the work is done. Once it
// says yes and lor still has not returned after settleGrace, the agent's own
// screen is taken to be open in the console; the console is closed, as closing
// a terminal window would, and the call counts as a success.
func (c *Client) runConsole(ctx context.Context, args []string, settled func(context.Context) bool) (string, error) {
	if windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find() != nil {
		return c.Output(ctx, args...) // a Windows older than 10 1809
	}

	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return "", fmt.Errorf("console pipe: %w", err)
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return "", fmt.Errorf("console pipe: %w", err)
	}
	var console windows.Handle
	err := windows.CreatePseudoConsole(windows.Coord{X: 120, Y: 40}, inRead, outWrite, 0, &console)
	windows.CloseHandle(inRead) // the console holds its own copies of these two ends
	windows.CloseHandle(outWrite)
	defer windows.CloseHandle(inWrite)
	out := os.NewFile(uintptr(outRead), "console")
	defer out.Close()
	if err != nil {
		return "", fmt.Errorf("create a console for lor: %w", err)
	}

	// The console writes into a pipe: read it all the way, or lor blocks.
	var drawn tail
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		buf := make([]byte, 8<<10)
		for {
			n, err := out.Read(buf)
			drawn.add(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	closed := false
	closeConsole := func() {
		if !closed {
			closed = true
			windows.ClosePseudoConsole(console)
		}
	}
	defer closeConsole()

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return "", fmt.Errorf("start lor: %w", err)
	}
	defer attrs.Delete()
	// The attribute's value is the console handle itself, passed as a pointer.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return "", fmt.Errorf("start lor: %w", err)
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	// Empty standard handles make the child take the console's. Without the
	// flag it would be handed this process's own, which may be pipes.
	si.Flags = windows.STARTF_USESTDHANDLES
	program, err := windows.UTF16PtrFromString(c.Path)
	if err != nil {
		return "", err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{c.Path}, args...)))
	if err != nil {
		return "", err
	}
	env := environment(append(os.Environ(), c.Env...))
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(program, line, nil, nil, false, flags, &env[0], nil, &si.StartupInfo, &pi); err != nil {
		return "", fmt.Errorf("start lor: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	exited := make(chan uint32, 1)
	go func() {
		_, _ = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		var code uint32
		_ = windows.GetExitCodeProcess(pi.Process, &code)
		exited <- code
	}()

	var code uint32
	var up time.Time // when the work was first seen done
	left, running := false, true
	poll := time.NewTicker(settlePoll)
	defer poll.Stop()
	for running && !left {
		select {
		case code = <-exited:
			running = false
		case <-ctx.Done():
			_ = windows.TerminateProcess(pi.Process, 1)
			<-exited
			running = false
		case <-poll.C:
			switch {
			case settled == nil:
			case up.IsZero():
				if settled(ctx) {
					up = time.Now()
				}
			case time.Since(up) > settleGrace:
				left = true
			}
		}
	}

	closeConsole() // ends whatever is still attached to the console
	if running {
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			_ = windows.TerminateProcess(pi.Process, 1)
			<-exited
		}
	}
	windows.CloseHandle(pi.Process)
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
	}

	text := plain(drawn.String())
	switch {
	case ctx.Err() != nil:
		return text, ctx.Err()
	case left || code == 0:
		return text, nil
	}
	return text, &Error{Verb: args[0], Err: fmt.Errorf("exit status %d", code), Output: text}
}
