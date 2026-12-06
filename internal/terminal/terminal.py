"""Spark's terminal inside the sandbox: a shell on a terminal of its own.

Spark reaches the sandbox through plain pipes (lor exec), which are no
terminal. This gives the shell a real one, in /workspace, and passes what goes
in and out as one line of text per message each way:

  in   d <base64>         what the member typed or pasted
       r <cols> <rows>    the terminal's new size
  out  o <base64>         what the terminal drew
       x <code>           the shell ended with this exit code

When Spark goes away (its end of the input closes), the terminal is hung up,
as closing a terminal window would. Spark writes this file into the project's
.spark folder each time it opens a terminal; arguments: columns, rows.
"""

import base64
import binascii
import errno
import fcntl
import os
import pty
import select
import shutil
import signal
import struct
import sys
import termios
import time
import tty


def set_size(fd, cols, rows):
    cols = max(2, min(int(cols), 1000))
    rows = max(1, min(int(rows), 1000))
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))


def exit_code(status):
    if os.WIFEXITED(status):
        return os.WEXITSTATUS(status)
    if os.WIFSIGNALED(status):
        return 128 + os.WTERMSIG(status)
    return 1


def send(line):
    out = sys.stdout.buffer
    out.write(line + b"\n")
    out.flush()


def end(pid, fd):
    """Hangs the terminal up and gives the shell a moment to go."""
    try:
        os.close(fd)  # the shell and what runs on its terminal get SIGHUP
    except OSError:
        pass
    deadline = time.time() + 3
    while time.time() < deadline:
        done, status = os.waitpid(pid, os.WNOHANG)
        if done:
            return exit_code(status)
        time.sleep(0.05)
    try:
        os.killpg(pid, signal.SIGKILL)
    except OSError:
        pass
    return exit_code(os.waitpid(pid, 0)[1])


def main():
    args = sys.argv[1:] + ["80", "24"]
    shell = shutil.which("bash") or "/bin/sh"
    pid, fd = pty.fork()
    if pid == 0:  # the shell's side
        try:
            os.chdir("/workspace")
        except OSError:
            pass
        env = dict(os.environ, TERM="xterm-256color", COLORTERM="truecolor")
        try:
            os.execvpe(shell, [shell, "-l"], env)
        finally:
            os._exit(127)

    try:
        set_size(fd, args[0], args[1])
    except (OSError, ValueError):
        pass
    if os.isatty(0):
        # lor gave this program a terminal after all: no echo of the lines
        # Spark sends, no keys read as signals there.
        tty.setraw(0)
    fcntl.fcntl(fd, fcntl.F_SETFL, fcntl.fcntl(fd, fcntl.F_GETFL) | os.O_NONBLOCK)
    typed = b""  # what the member typed that the terminal has not taken yet
    pending = b""  # an input line not complete yet
    status = None
    while status is None:
        readers, writers, _ = select.select([0, fd], [fd] if typed else [], [], 0.5)
        if fd in writers:
            try:
                typed = typed[os.write(fd, typed):]
            except OSError as e:
                if e.errno not in (errno.EAGAIN, errno.EINTR):
                    typed = b""
        if fd in readers:
            try:
                data = os.read(fd, 65536)
            except OSError as e:
                data = None if e.errno in (errno.EAGAIN, errno.EINTR) else b""
            if data:
                try:
                    send(b"o " + base64.b64encode(data))
                except OSError:  # Spark is gone
                    return end(pid, fd)
            elif data == b"":  # EIO: nothing holds the terminal any more
                status = exit_code(os.waitpid(pid, 0)[1])
                break
        if 0 in readers:
            chunk = os.read(0, 65536)
            if not chunk:  # Spark closed the terminal
                code = end(pid, fd)
                try:
                    send(b"x %d" % code)
                except OSError:
                    pass
                return code
            pending += chunk
            while b"\n" in pending:
                line, pending = pending.split(b"\n", 1)
                line = line.strip()
                if line.startswith(b"d "):
                    try:
                        typed += base64.b64decode(line[2:])
                    except (binascii.Error, ValueError):
                        pass
                elif line.startswith(b"r "):
                    size = line[2:].split()
                    if len(size) == 2:
                        try:
                            set_size(fd, size[0], size[1])
                        except (OSError, ValueError):
                            pass
        if status is None:
            done, raw = os.waitpid(pid, os.WNOHANG)
            if done:
                status = exit_code(raw)
                # What the shell drew last, before it went. A job it left
                # behind may hold the terminal and go on writing: a few reads.
                for _ in range(64):
                    try:
                        data = os.read(fd, 65536)
                        if not data:
                            break
                        send(b"o " + base64.b64encode(data))
                    except OSError:
                        break
    try:
        os.close(fd)
    except OSError:
        pass
    try:
        send(b"x %d" % status)
    except OSError:
        pass
    return status


if __name__ == "__main__":
    sys.exit(main())
