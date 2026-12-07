"""Spark's terminal inside the sandbox: a shell on a terminal of its own.

Spark reaches the sandbox through lor exec, which passes on what this program
prints but gives it no standard input. So this gives the shell a real
terminal, in /workspace, and passes what the terminal draws out on standard
output, one message per line; what Spark sends comes in through a folder of
the project instead, as files named 1, 2, 3 and so on, each holding one or
more lines:

  in   d <base64>         what the member typed or pasted
       r <cols> <rows>    the terminal's new size
       k                  Spark is still there (every few seconds)
       q                  Spark closed the terminal
  out  o <base64>         what the terminal drew
       e <text>           why the terminal was hung up, when Spark did not ask
       x <code>           the shell ended with this exit code

Spark writes each file under another name and then renames it, so a file that
is there is whole. When Spark closes the terminal, the folder goes away, or
nothing comes for a minute (Spark is gone), the terminal is hung up, as
closing a terminal window would. Spark writes this file into the project's
.spark folder each time it opens a terminal; arguments: columns, rows, the
folder.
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

FAST = 0.02  # how often the folder is looked at while the terminal is in use
SLOW = 0.1  # and when nothing happened for a while
BUSY = 10  # seconds after something happened that the terminal counts as in use
QUIET = 60  # seconds with no message after which Spark is taken to be gone
SLEPT = 5  # a pause this long in the loop is the computer having slept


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


def tell(line):
    try:
        send(line)
    except OSError:  # Spark is gone
        pass


class Inbox:
    """The folder Spark's messages come through."""

    def __init__(self, path):
        self.path = path
        self.next = 1
        self.failed = 0  # looks at the next message that could not read it

    def take(self):
        """What came since the last look, in order."""
        got = b""
        while True:
            name = os.path.join(self.path, str(self.next))
            try:
                with open(name, "rb") as f:
                    got += f.read()
            except FileNotFoundError:
                return got
            except OSError:
                # There but not readable: perhaps a moment later. One that
                # stays so is passed over, not left to hold up the rest.
                self.failed += 1
                if self.failed < 50:
                    return got
                self.failed = 0
                self.next += 1
                continue
            self.failed = 0
            try:
                os.unlink(name)
            except OSError:
                pass
            self.next += 1

    def there(self):
        return os.path.isdir(self.path)

    def clear(self):
        """Takes the folder away, with what is left in it."""
        try:
            for name in os.listdir(self.path):
                try:
                    os.unlink(os.path.join(self.path, name))
                except OSError:
                    pass
            os.rmdir(self.path)
        except OSError:
            pass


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
    args = sys.argv[1:] + ["80", "24", ""][len(sys.argv) - 1:]
    inbox = Inbox(args[2])
    # Spark makes the folder just before it starts this; the sandbox may see
    # it a moment later.
    deadline = time.monotonic() + 5
    while args[2] and not inbox.there() and time.monotonic() < deadline:
        time.sleep(0.05)
    if not args[2] or not inbox.there():
        tell(b"e the terminal's folder " + args[2].encode() + b" was not found in the sandbox")
        return 1
    try:
        code = run(args[0], args[1], inbox)
    finally:
        inbox.clear()
    return code


def run(cols, rows, inbox):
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
        set_size(fd, cols, rows)
    except (OSError, ValueError):
        pass
    fcntl.fcntl(fd, fcntl.F_SETFL, fcntl.fcntl(fd, fcntl.F_GETFL) | os.O_NONBLOCK)
    typed = b""  # what the member typed that the terminal has not taken yet
    pending = b""  # a message line not complete yet
    status = None
    now = time.monotonic()
    heard = active = looked = checked = before = now
    while status is None:
        wait = FAST if now - active < BUSY else SLOW
        readers, writers, _ = select.select([fd], [fd] if typed else [], [], max(0.0, looked + wait - now))
        now = time.monotonic()
        if now - before > SLEPT:  # the computer slept: Spark could not write
            heard = now
        before = now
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
                active = now
                try:
                    send(b"o " + base64.b64encode(data))
                except OSError:  # Spark is gone
                    return end(pid, fd)
            elif data == b"":  # EIO: nothing holds the terminal any more
                status = exit_code(os.waitpid(pid, 0)[1])
                break
        if now >= looked + wait - 0.002:
            looked = now
            came = inbox.take()
            if came:
                heard = now
                pending += came
            why = None
            while b"\n" in pending:
                line, pending = pending.split(b"\n", 1)
                line = line.strip()
                if line.startswith(b"d "):
                    active = now
                    try:
                        typed += base64.b64decode(line[2:])
                    except (binascii.Error, ValueError):
                        pass
                elif line.startswith(b"r "):
                    active = now
                    size = line[2:].split()
                    if len(size) == 2:
                        try:
                            set_size(fd, size[0], size[1])
                        except (OSError, ValueError):
                            pass
                elif line == b"q":
                    why = b""
            if why is None and now - checked >= 1:
                checked = now
                if not inbox.there():
                    why = b"the terminal's folder in the project was taken away"
            if why is None and now - heard > QUIET:
                why = b"nothing came from Spark for a minute"
            if why is not None:
                code = end(pid, fd)
                if why:
                    tell(b"e " + why)
                tell(b"x %d" % code)
                return code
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
    tell(b"x %d" % status)
    return status


if __name__ == "__main__":
    sys.exit(main())
