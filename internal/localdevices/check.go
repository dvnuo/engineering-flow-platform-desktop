package localdevices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/devices"
)

// Row is one thing a phone on this computer needs, as Check found it.
type Row struct {
	ID     string `json:"id"`     // adb, phones, sdk, java, node, appium, uiautomator2, xcode, xcuitest, simulators, server
	State  string `json:"state"`  // ok, missing, warning
	Detail string `json:"detail"` // a path, a version, a count: shown as it is
}

// Report is what Check found.
type Report struct {
	OS     string          `json:"os"` // windows, darwin, linux
	Rows   []Row           `json:"rows"`
	Phones []devices.Phone `json:"phones"`
	Appium Status          `json:"appium"`
}

const (
	rowOK      = "ok"
	rowMissing = "missing"
	rowWarning = "warning"
	rowOff     = "off"
)

// Check looks at what driving a phone on this computer needs: the member's
// adb and the phones it sees, the Android SDK and Java that Appium's Android
// driver needs, Node.js and Appium with its drivers, and on a Mac Xcode and
// its simulators. Each check has a time of its own; they run together.
func Check(ctx context.Context, a *Appium) Report {
	r := Report{OS: runtime.GOOS, Phones: []devices.Phone{}, Appium: a.Status()}
	type job struct {
		id  string
		run func(context.Context) Row
	}
	var program Program
	var programErr error
	find := a.Find
	if find == nil {
		find = FindAppium
	}
	program, programErr = find()
	var phones []devices.Phone
	jobs := []job{
		{"adb", func(context.Context) Row {
			p, err := devices.Find()
			if err != nil {
				return Row{State: rowMissing}
			}
			return Row{State: rowOK, Detail: p}
		}},
		{"phones", func(ctx context.Context) Row {
			list, err := (&devices.ADB{}).Phones(ctx)
			if err != nil {
				if errors.Is(err, devices.ErrNoADB) {
					return Row{State: rowMissing}
				}
				return Row{State: rowWarning, Detail: err.Error()}
			}
			phones = list
			return phonesRow(list)
		}},
		{"sdk", func(context.Context) Row {
			if dir := AndroidSDK(); dir != "" {
				return Row{State: rowOK, Detail: dir}
			}
			return Row{State: rowMissing}
		}},
		{"java", func(ctx context.Context) Row {
			home := JavaHome()
			if home == "" {
				return Row{State: rowMissing}
			}
			return Row{State: rowOK, Detail: javaVersion(ctx, home)}
		}},
		{"node", func(context.Context) Row {
			if program.Node != "" {
				return Row{State: rowOK, Detail: program.Node}
			}
			if n := findNode(""); n != "" {
				return Row{State: rowOK, Detail: n}
			}
			return Row{State: rowMissing}
		}},
		{"appium", func(ctx context.Context) Row {
			if programErr != nil {
				return Row{State: rowMissing, Detail: programErr.Error()}
			}
			v, err := say(ctx, program, 30*time.Second, "--version")
			if err != nil {
				return Row{State: rowWarning, Detail: err.Error()}
			}
			return Row{State: rowOK, Detail: lastLines(v, 1)}
		}},
	}
	drivers := []string{"uiautomator2"}
	if runtime.GOOS == "darwin" {
		drivers = append(drivers, "xcuitest")
		jobs = append(jobs,
			job{"xcode", func(ctx context.Context) Row {
				out, err := quiet(ctx, 15*time.Second, "xcode-select", "-p")
				if err != nil || !strings.Contains(out, "Xcode") {
					return Row{State: rowMissing, Detail: strings.TrimSpace(out)}
				}
				return Row{State: rowOK, Detail: strings.TrimSpace(out)}
			}},
			job{"simulators", func(ctx context.Context) Row {
				out, err := quiet(ctx, 30*time.Second, "xcrun", "simctl", "list", "devices", "available", "--json")
				if err != nil {
					return Row{State: rowMissing}
				}
				n, booted := countSimulators(out)
				if n == 0 {
					return Row{State: rowWarning, Detail: "0"}
				}
				return Row{State: rowOK, Detail: fmt.Sprintf("%d (%d booted)", n, booted)}
			}},
		)
	}
	var installed map[string]string
	var driversErr error
	var driversOnce sync.Once
	listDrivers := func(ctx context.Context) {
		driversOnce.Do(func() {
			if programErr != nil {
				driversErr = programErr
				return
			}
			out, err := say(ctx, program, 60*time.Second, "driver", "list", "--installed", "--json")
			if err != nil {
				driversErr = err
				return
			}
			installed, driversErr = parseDrivers(out)
		})
	}
	for _, d := range drivers {
		d := d
		jobs = append(jobs, job{d, func(ctx context.Context) Row {
			listDrivers(ctx)
			if programErr != nil {
				return Row{State: rowMissing}
			}
			if driversErr != nil {
				return Row{State: rowWarning, Detail: driversErr.Error()}
			}
			if v, ok := installed[d]; ok {
				return Row{State: rowOK, Detail: v}
			}
			return Row{State: rowMissing}
		}})
	}

	rows := make([]Row, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 90*time.Second)
			defer cancel()
			row := j.run(c)
			row.ID = j.id
			rows[i] = row
		}(i, j)
	}
	wg.Wait()
	server := Row{ID: "server", State: rowOK, Detail: r.Appium.URL}
	switch r.Appium.State {
	case failed:
		server.State, server.Detail = rowWarning, r.Appium.Error
	case stopped, "":
		server.State = rowOff
	case starting:
		server.State = "starting"
	}
	r.Rows = append(rows, server)
	if phones != nil {
		r.Phones = phones
	}
	return r
}

// phonesRow says how many phones adb sees and whether they can be used.
func phonesRow(list []devices.Phone) Row {
	if len(list) == 0 {
		return Row{State: rowWarning, Detail: "0"}
	}
	ready := 0
	for _, p := range list {
		if p.State == "device" {
			ready++
		}
	}
	if ready < len(list) {
		return Row{State: rowWarning, Detail: fmt.Sprintf("%d/%d", ready, len(list))}
	}
	return Row{State: rowOK, Detail: fmt.Sprint(len(list))}
}

// say runs Appium with args and returns what it printed, without its colours.
func say(ctx context.Context, p Program, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := p.Command(ctx, args...)
	cmd.Env = environment(p.Node)
	cmd.WaitDelay = 2 * time.Second
	out := &tail{max: 256 << 10}
	errOut := &tail{max: 16 << 10}
	cmd.Stdout, cmd.Stderr = out, errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("Appium did not answer within %s", timeout)
	}
	if err != nil {
		if line := lastLines(plain(errOut.String()+out.String()), 2); line != "" {
			return "", fmt.Errorf("%s", line)
		}
		return "", err
	}
	return plain(out.String()), nil
}

// quiet runs a program of the system and returns what it printed.
func quiet(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hide(cmd)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// javaVersion is the first line `java -version` prints (to stderr), or the
// folder when it says nothing.
func javaVersion(ctx context.Context, home string) string {
	out, err := quiet(ctx, 15*time.Second, javaIn(home), "-version")
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	if err != nil || line == "" {
		return home
	}
	return line + " — " + home
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// plain is what a program printed, without terminal colours.
func plain(s string) string { return ansi.ReplaceAllString(s, "") }

// parseDrivers reads `appium driver list --installed --json`: a map from
// each driver's name to what Appium knows of it.
func parseDrivers(out string) (map[string]string, error) {
	start := strings.Index(out, "{")
	if start < 0 {
		return nil, fmt.Errorf("Appium did not list its drivers")
	}
	var list map[string]struct {
		Version   string `json:"version"`
		Installed *bool  `json:"installed"`
	}
	if err := json.NewDecoder(strings.NewReader(out[start:])).Decode(&list); err != nil {
		return nil, fmt.Errorf("Appium did not list its drivers")
	}
	found := map[string]string{}
	for name, d := range list {
		if d.Installed != nil && !*d.Installed {
			continue
		}
		found[name] = d.Version
	}
	return found, nil
}

// countSimulators reads `xcrun simctl list devices available --json`.
func countSimulators(out string) (all, booted int) {
	var list struct {
		Devices map[string][]struct {
			State string `json:"state"`
		} `json:"devices"`
	}
	if json.Unmarshal([]byte(out), &list) != nil {
		return 0, 0
	}
	for name, ds := range list.Devices {
		if !strings.Contains(name, "iOS") {
			continue
		}
		for _, d := range ds {
			all++
			if d.State == "Booted" {
				booted++
			}
		}
	}
	return all, booted
}

// Drivers are the Appium drivers Doctor may be asked about.
var Drivers = map[string]bool{"uiautomator2": true, "xcuitest": true}

// Doctor runs Appium's own check of a driver's needs and returns what it
// said: it names what is missing in more detail than Check.
func Doctor(ctx context.Context, a *Appium, driver string) (string, error) {
	if !Drivers[driver] {
		return "", fmt.Errorf("unknown driver %q", driver)
	}
	find := a.Find
	if find == nil {
		find = FindAppium
	}
	program, err := find()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := program.Command(ctx, "driver", "doctor", driver)
	cmd.Env = environment(program.Node)
	cmd.WaitDelay = 2 * time.Second
	out := &tail{max: 256 << 10}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Run()
	if ctx.Err() != nil {
		return plain(out.String()), fmt.Errorf("Appium's check did not end within 3 minutes")
	}
	// The doctor ends with an error when it found something to fix: what it
	// said is the answer either way.
	said := plain(out.String())
	if err != nil && strings.TrimSpace(said) == "" {
		return "", err
	}
	return said, nil
}

// ADB is the adb mobile-auto should use: the one Spark found, "" for none.
func ADB() string {
	p, err := devices.Find()
	if err != nil {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
