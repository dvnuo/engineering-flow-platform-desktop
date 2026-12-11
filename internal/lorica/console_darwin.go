//go:build darwin

package lorica

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openTerminal makes a pseudo terminal: the app's end, and the end a program
// takes as its terminal. It is what a terminal window is made of, with no
// window.
func openTerminal() (ours, theirs *os.File, err error) {
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	ours = os.NewFile(uintptr(fd), "/dev/ptmx")
	defer func() {
		if err != nil {
			_ = ours.Close()
		}
	}()
	// The three steps of posix_openpt's companions: grantpt, unlockpt, ptsname.
	if err = unix.IoctlSetInt(fd, unix.TIOCPTYGRANT, 0); err != nil {
		return nil, nil, err
	}
	if err = unix.IoctlSetInt(fd, unix.TIOCPTYUNLK, 0); err != nil {
		return nil, nil, err
	}
	name := make([]byte, 128) // the size TIOCPTYGNAME writes
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(syscall.TIOCPTYGNAME), uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		err = errno
		return nil, nil, err
	}
	end := 0
	for end < len(name) && name[end] != 0 {
		end++
	}
	theirs, err = os.OpenFile(string(name[:end]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	// The size is given once both ends are open: the system clears it when the
	// terminal's own end is first opened, and lor refuses a terminal of 0x0.
	if err = unix.IoctlSetWinsize(int(theirs.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 120}); err != nil {
		_ = theirs.Close()
		return nil, nil, fmt.Errorf("give the terminal a size: %w", err)
	}
	return ours, theirs, nil
}

// runConsole runs lor attached to a pseudo terminal: a real terminal as far
// as lor can tell, with no window. `lor run` expects a person at a terminal
// and refuses to work through the pipes every other call uses; this is what
// lets the app create and start sandboxes by itself. What lor draws there is
// returned as text.
//
// settled, when given, is asked now and then whether the work is done. Once it
// says yes and lor still has not returned after settleGrace, the agent's own
// screen is taken to be open in the terminal; the terminal is hung up, as
// closing a terminal window would, and the call counts as a success.
func (c *Client) runConsole(ctx context.Context, args []string, settled func(context.Context) bool) (string, error) {
	ours, theirs, err := openTerminal()
	if err != nil {
		return "", fmt.Errorf("open a terminal for lor: %w", err)
	}
	cmd := exec.Command(c.Path, args...)
	cmd.Env = append(os.Environ(), c.Env...)
	if !names(cmd.Env, "TERM") {
		// An app started from the Dock has no TERM, and a program that draws needs one.
		cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, theirs, theirs
	// A session of its own, with the terminal as its controlling terminal:
	// hanging the terminal up then reaches lor and everything it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = theirs.Close()
		_ = ours.Close()
		return "", fmt.Errorf("start lor: %w", err)
	}
	_ = theirs.Close() // lor holds its own

	// Read it all the way, or lor blocks. The read ends when the last
	// program that has the terminal open is gone.
	var drawn tail
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		buf := make([]byte, 8<<10)
		for {
			n, err := ours.Read(buf)
			drawn.add(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	// The app's end is closed only once nothing reads it any more: closing a
	// file under a read that is still waiting would wait with it.
	go func() {
		<-drained
		_ = ours.Close()
	}()

	exited := make(chan int, 1)
	go func() {
		err := cmd.Wait()
		var failed *exec.ExitError
		switch {
		case err == nil:
			exited <- 0
		case errors.As(err, &failed):
			exited <- failed.ExitCode()
		default:
			exited <- 1
		}
	}()
	// hangUp does what closing a terminal window does to the programs in it,
	// and ends the ones that stay all the same.
	group := -cmd.Process.Pid
	hangUp := func() {
		_ = syscall.Kill(group, syscall.SIGHUP)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(group, syscall.SIGKILL)
			<-exited
		}
	}

	code := 0
	var up time.Time // when the work was first seen done
	left, running := false, true
	poll := time.NewTicker(settlePoll)
	defer poll.Stop()
	for running && !left {
		select {
		case code = <-exited:
			running = false
		case <-ctx.Done():
			hangUp()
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
	if running {
		hangUp()
	}
	// lor was the terminal's session leader: when it ends, the system itself
	// hangs up on whatever lor left attached to the terminal.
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

// names says whether an environment sets a variable.
func names(env []string, name string) bool {
	for _, entry := range env {
		if strings.HasPrefix(entry, name+"=") {
			return true
		}
	}
	return false
}
