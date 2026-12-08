package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"engineering-flow-platform-spark/internal/attach"
	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
)

// The phones plugged into the member's computer: Spark's apps reach them
// with the device permission (internal/apps), and assistants with efp phone,
// which lists them, their screenshots and recordings, copies those into the
// project and takes a screenshot. Removing a phone's files is left to the
// member, in an app or on the phone.

// phones is how Spark reaches the phones plugged in: the demo's made-up ones
// in demo mode, the member's of every kind otherwise. One is kept for each,
// so that what a listing found serves the next call.
func (a *App) phones() devices.Bridge {
	a.phoneMu.Lock()
	defer a.phoneMu.Unlock()
	if a.main.Settings().Demo {
		if a.phoneDemo == nil {
			a.phoneDemo = &devices.Demo{}
		}
		return a.phoneDemo
	}
	if a.phoneEvery == nil {
		a.phoneEvery = devices.NewEvery()
	}
	return a.phoneEvery
}

// phonesOff says whether the member switched efp phone off.
func (a *App) phonesOff() bool { return a.main.Settings().NoPhones }

// phonesSwitched takes efp phone away from the assistants, or gives it back, at once.
func (a *App) phonesSwitched() {
	a.mu.Lock()
	hubs := make([]interface{ RefreshTools() }, 0, len(a.hubs))
	for _, h := range a.hubs {
		hubs = append(hubs, h)
	}
	a.mu.Unlock()
	for _, h := range hubs {
		h.RefreshTools()
	}
}

const phoneHelp = `efp phone: the phones plugged into the member's computer by USB
(Android through adb, HarmonyOS through hdc, iPhones through Apple's service).

  efp phone list                     the phones: serial, kind, state and name
  efp phone media [--phone <serial>] [--limit <n>]
                                     its screenshots and screen recordings, the
                                     newest first (20 unless --limit, 500 at most)
  efp phone pull <path>... [--phone <serial>] [--to <folder>]
                                     copy them into /workspace/phone (or a folder
                                     of /workspace) by the paths media lists
  efp phone shot [--phone <serial>] [<name>.png]
                                     a picture of what the phone shows now, put in
                                     /workspace/<name>.png or .spark/shots (not on
                                     an iPhone: it takes one only by its buttons)

--phone may be left out when one phone is plugged in. Times are Hong Kong time.
Removing files from a phone is the member's to do, in an app or on the phone.`

// phoneBuiltin is efp phone for an assistant.
func (a *App) phoneBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "phone", ViaEntry: true,
			About: "the phones plugged into the member's computer (Android, HarmonyOS, iPhone): list them, their screenshots and " +
				"screen recordings, copy those into /workspace, take a screenshot (`efp phone --help`)",
		},
		Off: a.phonesOff,
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			if len(call.Args) == 0 || call.Args[0] == "help" || call.Args[0] == "--help" || call.Args[0] == "-h" {
				_, _ = io.WriteString(call.Stdout, phoneHelp+"\n")
				return 0
			}
			if _, ok := a.data().Agent(agent); !ok {
				_, _ = io.WriteString(call.Stderr, "efp phone: the assistant is gone\n")
				return 1
			}
			out, err := phoneCommand(ctx, a.phones(), call)
			if out != "" {
				if !strings.HasSuffix(out, "\n") {
					out += "\n"
				}
				_, _ = io.WriteString(call.Stdout, out)
			}
			if err != nil {
				fmt.Fprintf(call.Stderr, "efp phone %s: %v\n", call.Args[0], err)
				return 1
			}
			return 0
		},
	}
}

// phoneCommand carries out one efp phone command.
func phoneCommand(ctx context.Context, bridge devices.Bridge, call hosttools.BuiltinCall) (string, error) {
	switch call.Args[0] {
	case "list":
		p, err := parseScheduleArgs(call.Args[1:], nil, nil)
		if err != nil {
			return "", err
		}
		if len(p.words) > 0 {
			return "", errors.New("list takes nothing more")
		}
		phones, err := bridge.Phones(ctx)
		if err != nil {
			return "", err
		}
		if len(phones) == 0 {
			return "No phone is plugged in.", nil
		}
		var b strings.Builder
		w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "SERIAL\tKIND\tSTATE\tNAME")
		for _, ph := range phones {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", ph.Serial, phoneKind(ph.Platform), ph.State, ph.Model)
		}
		w.Flush()
		return b.String(), nil
	case "media":
		p, err := parseScheduleArgs(call.Args[1:], []string{"--phone", "--limit"}, nil)
		if err != nil {
			return "", err
		}
		if len(p.words) > 0 {
			return "", errors.New("media takes only --phone and --limit")
		}
		limit := 20
		if v := p.one("--limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 500 {
				return "", errors.New("--limit is a number from 1 to 500")
			}
			limit = n
		}
		serial, err := phoneSerial(ctx, bridge, p.one("--phone"))
		if err != nil {
			return "", err
		}
		list, err := bridge.Media(ctx, serial)
		if err != nil {
			return "", err
		}
		if len(list) == 0 {
			return "The phone has no screenshots or screen recordings.", nil
		}
		var b strings.Builder
		w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "TAKEN (HONG KONG)\tSIZE\tKIND\tPATH")
		for i, m := range list {
			if i == limit {
				break
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", hongKongTime(m.Modified), sizeWords(m.Size), m.Kind, m.Path)
		}
		w.Flush()
		if len(list) > limit {
			fmt.Fprintf(&b, "%d more, older: --limit shows more\n", len(list)-limit)
		}
		return b.String(), nil
	case "pull":
		p, err := parseScheduleArgs(call.Args[1:], []string{"--phone", "--to"}, nil)
		if err != nil {
			return "", err
		}
		if len(p.words) == 0 || len(p.words) > 100 {
			return "", errors.New("name 1 to 100 of the paths efp phone media lists")
		}
		to := "/workspace/phone"
		if v := p.one("--to"); v != "" {
			to = v
		}
		dir, ok := call.Host(to)
		if !ok {
			return "", fmt.Errorf("%s is not in /workspace", to)
		}
		serial, err := phoneSerial(ctx, bridge, p.one("--phone"))
		if err != nil {
			return "", err
		}
		list, err := bridge.Media(ctx, serial)
		if err != nil {
			return "", err
		}
		var named []devices.Media
		for _, file := range p.words {
			m, ok := devices.Listed(list, file)
			if !ok {
				return "", fmt.Errorf("%s is not among the phone's screenshots and recordings now (efp phone media lists them)", file)
			}
			named = append(named, m)
		}
		if err := attach.MakeDir(call.Workspace, dir); err != nil {
			return "", err
		}
		var b strings.Builder
		for _, m := range named {
			saved, err := pullOne(ctx, bridge, serial, m, dir)
			if err != nil {
				return b.String(), err
			}
			fmt.Fprintf(&b, "%s -> %s\n", m.Path, call.Guest(filepath.Join(dir, saved)))
		}
		return b.String(), nil
	case "shot":
		p, err := parseScheduleArgs(call.Args[1:], []string{"--phone"}, nil)
		if err != nil {
			return "", err
		}
		if len(p.words) > 1 {
			return "", errors.New("shot takes one name at most")
		}
		serial, err := phoneSerial(ctx, bridge, p.one("--phone"))
		if err != nil {
			return "", err
		}
		var buf bytes.Buffer
		if err := bridge.Screenshot(ctx, serial, &buf); err != nil {
			return "", err
		}
		if !bytes.HasPrefix(buf.Bytes(), []byte("\x89PNG")) {
			return "", errors.New("the phone did not send a picture: ask the member to unlock it")
		}
		name := ""
		if len(p.words) == 1 {
			name = p.words[0]
		}
		saved, err := call.SaveShot(name, "phone-", buf.Bytes())
		if err != nil {
			return "", err
		}
		return saved, nil
	}
	return "", fmt.Errorf("there is no such command: efp phone --help lists them")
}

// pullOne copies a phone's file into dir under its name, or a numbered one
// when the name is taken, and says the name.
func pullOne(ctx context.Context, bridge devices.Bridge, serial string, m devices.Media, dir string) (string, error) {
	r, w := io.Pipe()
	counted := make(chan int64, 1)
	go func() {
		c := &countingWriter{w: w}
		err := bridge.Copy(ctx, serial, m.Path, c)
		counted <- c.n
		_ = w.CloseWithError(err)
	}()
	saved, err := attach.Write(dir, phoneFileName(m.Name), r)
	_ = r.Close()
	n := <-counted
	if err == nil && n != m.Size {
		err = fmt.Errorf("the copy of %s came to %d bytes, and the phone has %d: try again", m.Name, n, m.Size)
	}
	if err != nil {
		if saved != "" {
			_ = os.Remove(filepath.Join(dir, saved))
		}
		return "", err
	}
	if !m.Modified.IsZero() {
		_ = os.Chtimes(filepath.Join(dir, saved), m.Modified, m.Modified)
	}
	return saved, nil
}

// countingWriter counts what goes through it.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// phoneFileName is a phone's file name as one this computer can write.
func phoneFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, ". ")
	if name == "" || strings.HasPrefix(name, ".") {
		name = "file" + name
	}
	return name
}

// phoneSerial is the phone a command is for: the one named, or the only one
// that can be used.
func phoneSerial(ctx context.Context, bridge devices.Bridge, named string) (string, error) {
	phones, err := bridge.Phones(ctx)
	if err != nil {
		return "", err
	}
	if named != "" {
		for _, p := range phones {
			if p.Serial == named {
				if p.State != "device" {
					return "", fmt.Errorf("the phone %s is %s: ask the member to unlock it and allow this computer", named, p.State)
				}
				return named, nil
			}
		}
		return "", fmt.Errorf("no phone %s is plugged in (efp phone list)", named)
	}
	var ready []devices.Phone
	for _, p := range phones {
		if p.State == "device" {
			ready = append(ready, p)
		}
	}
	switch len(ready) {
	case 1:
		return ready[0].Serial, nil
	case 0:
		if len(phones) > 0 {
			return "", fmt.Errorf("the phone %s is %s: ask the member to unlock it and allow this computer", phones[0].Serial, phones[0].State)
		}
		return "", errors.New("no phone is plugged in")
	}
	return "", errors.New("more than one phone is plugged in: name one with --phone (efp phone list)")
}

// phoneKind is a kind of phone in words.
func phoneKind(platform string) string {
	switch platform {
	case devices.Harmony:
		return "HarmonyOS"
	case devices.IPhone:
		return "iPhone"
	}
	return "Android"
}

// hongKongTime is a time as members read it.
func hongKongTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(time.FixedZone("HKT", 8*3600)).Format("2006-01-02 15:04:05")
}

// sizeWords is a number of bytes in words.
func sizeWords(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
