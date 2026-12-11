package desktop

// Diagnostics: what a member hands to whoever helps them when a connector's
// tool fails. The logs of the failed runs are kept by hosttools (runlog.go);
// here are the two ways they leave Spark, both by the member's own hand. A
// connector card's Copy details puts one on the clipboard (the page does, with
// the text RunLog gives), and Export diagnostics in Settings → Help saves them
// all in a zip, where the member says.
//
// The zip holds Spark's own logs and a summary of this computer, and nothing
// else: never a credential, the profile the EFP Portal sent, the sealed
// secrets, the browser's profiles, a conversation or a file of a project
// folder. Every credential of the member's connectors is taken out of each
// file again on its way in.

import (
	"archive/zip"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/schedule"
)

// exportedMost is the most of one log that goes into the zip: its end, which
// is where the failure is. Spark's own logs are smaller than this.
const exportedMost = 8 << 20

// ownLog is a log of Spark's own directly under logs/: tools.log and its
// older half tools.log.1, appium.log.
var ownLog = regexp.MustCompile(`^[A-Za-z0-9_-]+\.log(\.[0-9]+)?$`)

// RunLog is the text of the log of a connector's run that failed, by the id
// its card's Test gave, for Copy details: its start and its end, about 200 KB
// at most. Only a log of logs/runs is read.
func (a *App) RunLog(id string) (string, error) { return a.toolbox().RunLog(id) }

// ExportDiagnostics asks where to save Spark's diagnostics and writes them
// there as a zip. It returns where the file is; "" when the member cancelled.
func (a *App) ExportDiagnostics() (string, error) {
	m := a.toolbox()
	now := time.Now()
	to, err := saveWhere(a.ctx, "Spark-diagnostics-"+now.In(schedule.Zone).Format("2006-01-02")+".zip")
	if err != nil || to == "" {
		return "", err
	}
	read, write := io.Pipe()
	go func() { write.CloseWithError(writeDiagnostics(write, m, a.main.Settings().Demo, now)) }()
	if err := writeFile(to, read, time.Time{}); err != nil {
		read.CloseWithError(err) // the zip is not written further
		return "", err
	}
	return to, nil
}

// diagnosticFile is one file of the zip: its name there and where it is.
type diagnosticFile struct{ name, path string }

// diagnosticFiles are the logs that go into the zip: the logs of the failed
// runs, and Spark's own logs beside them. Only a file is taken, never a link,
// and nothing outside logs/.
func diagnosticFiles(logs string) []diagnosticFile {
	var files []diagnosticFile
	take := func(dir, prefix string, wanted func(string) bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.Type().IsRegular() && wanted(e.Name()) {
				files = append(files, diagnosticFile{name: prefix + e.Name(), path: filepath.Join(dir, e.Name())})
			}
		}
	}
	take(logs, "logs/", ownLog.MatchString)
	take(filepath.Join(logs, "runs"), "logs/runs/", func(name string) bool { return strings.HasSuffix(name, ".log") })
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	return files
}

// writeDiagnostics writes the zip: the logs, each without the member's
// credentials, and summary.txt. Signed out, Spark does not have the
// credentials to take out, so only the run logs go in, which were written
// without them.
func writeDiagnostics(w io.Writer, m *hosttools.Manager, demo bool, now time.Time) error {
	z := zip.NewWriter(w)
	known := m.CredentialsKnown()
	for _, file := range diagnosticFiles(filepath.Join(m.DataDir, "logs")) {
		if !known && !strings.HasPrefix(file.name, "logs/runs/") {
			continue
		}
		lead, text, modified, err := exportedLog(file.path)
		if err != nil {
			continue // gone meanwhile (an older run log, a log rotated)
		}
		if lead != "" {
			text = lead + m.HideCredentialsOfTail(text)
		}
		entry, err := z.CreateHeader(&zip.FileHeader{Name: file.name, Method: zip.Deflate, Modified: modified})
		if err != nil {
			return err
		}
		if _, err := io.WriteString(entry, m.HideCredentials(text)); err != nil {
			return err
		}
	}
	entry, err := z.CreateHeader(&zip.FileHeader{Name: "summary.txt", Method: zip.Deflate, Modified: now})
	if err != nil {
		return err
	}
	summary := diagnosticsSummary(m, demo, now)
	if !known {
		summary += "\nSpark is signed out, so only the logs of the runs that failed are here: sign in to\ninclude tools.log and Spark's other logs.\n"
	}
	if _, err := io.WriteString(entry, m.HideCredentials(summary)); err != nil {
		return err
	}
	return z.Close()
}

// exportedLog is a log's text, its end alone when it is longer than
// exportedMost, and when it was last written. lead, when the start was left
// out, is the line that says so.
func exportedLog(path string) (lead, text string, modified time.Time, err error) {
	file, err := os.Open(path)
	if err != nil {
		return "", "", time.Time{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", "", time.Time{}, err
	}
	if over := info.Size() - exportedMost; over > 0 {
		if _, err := file.Seek(over, io.SeekStart); err != nil {
			return "", "", time.Time{}, err
		}
		lead = fmt.Sprintf("[... the first %d bytes of this file are left out ...]\n", over)
	}
	data, err := io.ReadAll(io.LimitReader(file, exportedMost))
	if err != nil {
		return "", "", time.Time{}, err
	}
	return lead, string(data), info.ModTime(), nil
}

// diagnosticsSummary says what Spark and this computer are: the versions, the
// EFP Portal by its host alone, whether Spark is signed in to it, and each
// connector, switched on or off, and how it stands.
func diagnosticsSummary(m *hosttools.Manager, demo bool, now time.Time) string {
	st := m.Status()
	var b strings.Builder
	line := func(label, value string) { fmt.Fprintf(&b, "%-12s %s\n", label+":", value) }
	b.WriteString("Spark diagnostics\n\n")
	line("Made", now.In(schedule.Zone).Format("2006-01-02 15:04:05")+" Hong Kong (UTC+8)")
	line("Spark", Version)
	if demo {
		line("Mode", "demo: the EFP Portal and the tools are stand-ins")
	}
	line("OS", runtime.GOOS+"/"+runtime.GOARCH)
	builds := m.ToolBuilds()
	var tools []string
	for name, build := range builds {
		tools = append(tools, name+" "+build)
	}
	sort.Strings(tools)
	if len(tools) == 0 {
		tools = []string{"none on this computer"}
	}
	line("Tools", strings.Join(tools, ", "))
	host := "not set"
	if u, err := url.Parse(st.Portal); err == nil && u.Host != "" {
		host = u.Host
	}
	line("EFP Portal", host)
	signedIn := "no"
	if st.SignedIn {
		signedIn = "yes"
	}
	line("Signed in", signedIn)
	b.WriteString("Connectors:\n")
	if len(st.Connectors) == 0 {
		b.WriteString("  none known\n")
	}
	for _, c := range st.Connectors {
		on := "off"
		if c.On {
			on = "on"
		}
		fmt.Fprintf(&b, "  %s (%s): %s, %s\n", c.ID, c.Title, on, c.State)
	}
	return b.String()
}
