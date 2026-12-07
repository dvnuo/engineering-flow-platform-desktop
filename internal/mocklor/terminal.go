package mocklor

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// helperArgs finds the terminal helper's run in `bash -c <launcher> name
// helper cols rows inbox` (internal/terminal): its size and its inbox.
func helperArgs(argv []string) (cols, rows int, inbox string, ok bool) {
	for i, a := range argv {
		if strings.HasSuffix(a, "/terminal.py") && i+3 < len(argv) {
			cols, _ = strconv.Atoi(argv[i+1])
			rows, _ = strconv.Atoi(argv[i+2])
			return cols, rows, argv[i+3], true
		}
	}
	return 0, 0, "", false
}

// demoShell stands in for the terminal helper and the shell it runs: a
// pretend shell with a few commands over the folder of the sandbox, speaking
// the helper's lines (see internal/terminal). It answers what a member is
// likely to try first, and says it is a demo for the rest.
type demoShell struct {
	sb         *sandbox
	name       string
	out        io.Writer
	cwd        string // in the sandbox
	line       []rune
	cols, rows int
	escape     int // bytes of an escape sequence still to skip; -1 inside a CSI
}

// terminal runs the demo shell. Like the real lor, a plain `lor exec` gives
// the program no standard input, so the demo shell, like the helper, takes
// what is typed from the files Spark puts in its inbox folder: 1, 2, 3...
func terminal(name string, sb *sandbox, cols, rows int, inbox string, stdout io.Writer) int {
	dir, ok := hostPath(sb, inbox)
	if !ok || !isDir(dir) {
		fmt.Fprintf(stdout, "e the terminal's folder %s was not found in the sandbox\n", inbox)
		return 1
	}
	defer os.RemoveAll(dir)
	sh := &demoShell{sb: sb, name: name, out: stdout, cwd: "/workspace", cols: cols, rows: rows}
	sh.print("\x1b[2mSpark demo terminal: a pretend shell. Try ls, cd, cat, pwd, echo, clear, exit.\x1b[0m\r\n")
	sh.prompt()
	var pending string
	for next := 1; ; {
		file := filepath.Join(dir, strconv.Itoa(next))
		data, err := os.ReadFile(file)
		if err != nil {
			if !isDir(dir) {
				fmt.Fprintln(stdout, "e the terminal's folder in the project was taken away")
				fmt.Fprintln(stdout, "x 129")
				return 129
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		_ = os.Remove(file)
		next++
		pending += string(data)
		for {
			line, rest, found := strings.Cut(pending, "\n")
			if !found {
				break
			}
			pending = rest
			kind, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
			switch kind {
			case "r":
				if size := strings.Fields(rest); len(size) == 2 {
					sh.cols, _ = strconv.Atoi(size[0])
					sh.rows, _ = strconv.Atoi(size[1])
				}
			case "d":
				data, err := base64.StdEncoding.DecodeString(rest)
				if err != nil {
					continue
				}
				if code, done := sh.typed(data); done {
					fmt.Fprintf(stdout, "x %d\n", code)
					return code
				}
			case "q": // Spark closed the terminal: hung up
				fmt.Fprintln(stdout, "x 129")
				return 129
			}
		}
	}
}

func (sh *demoShell) print(text string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	fmt.Fprintf(sh.out, "o %s\n", base64.StdEncoding.EncodeToString([]byte(text)))
}

func (sh *demoShell) prompt() {
	sh.print(fmt.Sprintf("\x1b[32mdemo@%s\x1b[0m:\x1b[34m%s\x1b[0m$ ", sh.name, sh.cwd))
}

// typed takes keys in; done when the shell exits, with its code.
func (sh *demoShell) typed(data []byte) (code int, done bool) {
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		switch {
		case sh.escape == -1: // inside ESC [ ...: up to its final byte
			if r >= 0x40 && r <= 0x7e {
				sh.escape = 0
			}
		case sh.escape > 0:
			sh.escape--
			switch r {
			case '[':
				sh.escape = -1
			case 'O':
				sh.escape = 1 // ESC O A: an arrow key in application mode
			}
		case r == 0x1b:
			sh.escape = 1 // arrows and the like: not in the demo
		case r == '\r' || r == '\n':
			sh.print("\r\n")
			text := strings.TrimSpace(string(sh.line))
			sh.line = sh.line[:0]
			if code, done := sh.run(text); done {
				return code, true
			}
			sh.prompt()
		case r == 0x7f || r == 0x08:
			if len(sh.line) > 0 {
				sh.line = sh.line[:len(sh.line)-1]
				sh.print("\b \b")
			}
		case r == 0x03:
			sh.line = sh.line[:0]
			sh.print("^C\r\n")
			sh.prompt()
		case r == 0x04:
			if len(sh.line) == 0 {
				sh.print("exit\r\n")
				return 0, true
			}
		case r == 0x0c:
			sh.print("\x1b[2J\x1b[H")
			sh.prompt()
			sh.print(string(sh.line))
		case r >= ' ':
			sh.line = append(sh.line, r)
			sh.print(string(r))
		}
	}
	return 0, false
}

// guest resolves a path the member typed against the shell's folder.
func (sh *demoShell) guest(p string) string {
	if !strings.HasPrefix(p, "/") {
		p = sh.cwd + "/" + p
	}
	return path.Clean(p)
}

func (sh *demoShell) run(text string) (int, bool) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return 0, false
	}
	arg := func() string {
		if len(words) > 1 {
			return words[1]
		}
		return ""
	}
	switch words[0] {
	case "exit":
		code, _ := strconv.Atoi(arg())
		return code, true
	case "pwd":
		sh.print(sh.cwd + "\n")
	case "whoami":
		sh.print("demo\n")
	case "date":
		sh.print(time.Now().Format("Mon Jan  2 15:04:05 MST 2006") + "\n")
	case "uname":
		sh.print("Linux sandbox 6.6.0-demo x86_64 GNU/Linux\n")
	case "echo":
		sh.print(strings.Join(words[1:], " ") + "\n")
	case "clear":
		sh.print("\x1b[2J\x1b[H")
	case "stty":
		sh.print(fmt.Sprintf("%d %d\n", sh.rows, sh.cols))
	case "help":
		sh.print("This is Spark's demo: ls, cd, cat, pwd, echo, whoami, date, uname, stty size, clear, exit.\n")
	case "cd":
		to := sh.guest(arg())
		if arg() == "" {
			to = "/workspace"
		}
		if host, ok := hostPath(sh.sb, to); !ok || !isDir(host) {
			sh.print("bash: cd: " + arg() + ": No such file or directory\n")
		} else {
			sh.cwd = to
		}
	case "ls":
		sh.list(sh.guest(arg()))
	case "cat":
		for _, name := range words[1:] {
			host, ok := hostPath(sh.sb, sh.guest(name))
			data, err := os.ReadFile(host)
			if !ok || err != nil {
				sh.print("cat: " + name + ": No such file or directory\n")
				continue
			}
			if len(data) > 64<<10 {
				data = data[:64<<10]
			}
			text := string(data)
			if !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			sh.print(text)
		}
	default:
		sh.print("bash: " + words[0] + ": command not found (demo terminal)\n")
		return 0, false
	}
	return 0, false
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func (sh *demoShell) list(guest string) {
	host, ok := hostPath(sh.sb, guest)
	entries, err := os.ReadDir(host)
	if !ok || err != nil {
		sh.print("ls: cannot access '" + guest + "': No such file or directory\n")
		return
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var names []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			name = "\x1b[1;34m" + name + "\x1b[0m"
		}
		names = append(names, name)
	}
	if len(names) > 0 {
		sh.print(strings.Join(names, "  ") + "\n")
	}
}
