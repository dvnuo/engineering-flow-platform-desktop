package hosttools

// What a failed run of a connector's tool leaves on this computer. A run fails
// when its exit code is not 0, or when its JSON envelope says ok:false. Its
// whole output then goes into a file of its own, logs/runs/<id>.log in
// Spark's data folder, after the facts of this computer that a sign-in or a
// request depends on: the AWS region, the certificate authorities the tool
// was given, the proxy, which adfs-assume and saml2aws the tool would start,
// and the builds of Spark and of the tool. A tool such as aws-auth,
// mobile-auto or browser writes its own full log of a command that fails into
// the folder EFP_TOOL_LOG_DIR names (aws-auth reads AWS_AUTH_LOG_DIR first);
// what the tool that ran wrote there during the run is added at the end, and
// makes a log of the run even when the run ended well (a sign-in AWS did not
// confirm, one account of login --all that failed).
//
// The file stays on this computer. The member hands it to whoever helps them:
// a connector card's Copy details copies one (RunLog), and Export
// diagnostics in Settings → Help puts them all in a zip
// (internal/desktop/diagnostics.go).
//
// No credential goes into the file. Every credential of the connector, and
// the password of a proxy in the tool's environment, is taken out of the
// whole text in each form a tool prints one in: as it is, URL-escaped and in
// base64 (credentialForms). Of the environment, the file gives the value of
// a few variables only, a proxy as scheme://host:port, and the names of the
// rest.
//
// Writing the file never changes the run: whatever goes wrong with it, the
// run ends as it would have, and there is no file.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"engineering-flow-platform-spark/internal/version"
)

const (
	runLogMax   = 2 << 20 // the most one run log holds
	runLogsKept = 50      // the newest run logs that are kept
	// CopyMax is the most of one run log that Copy details hands over.
	CopyMax = 200 << 10
	// toolLogVar names the folder where a tool writes its own full log of each
	// command that fails. The tools read it as that folder, not as a setting.
	toolLogVar = "EFP_TOOL_LOG_DIR"
	// awsAuthLogVar names the same folder for aws-auth, which reads it before
	// toolLogVar. A tools build older than toolLogVar reads only this one.
	awsAuthLogVar = "AWS_AUTH_LOG_DIR"
	// credentialMark stands where a credential was taken out.
	credentialMark = "••••••"
	// shortestCredential is the shortest value that is taken out: a shorter
	// one would take letters out of every answer.
	shortestCredential = 6
	// envelopeLook is how much of a run's output is read to see whether a
	// run that ended with 0 said ok:false: an envelope that says so is short.
	envelopeLook = 64 << 10
)

var hongKong = time.FixedZone("HKT", 8*3600)

// runLogName is the name of a run log's file, which is also its id: the time
// in UTC to the millisecond, the tool, and six hex digits.
var runLogName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}\.[0-9]{3}Z-[A-Za-z0-9_-]{1,64}-[0-9a-f]{6}\.log$`)

// runLogMu lets one run log be written, and the folder be pruned, at a time.
var runLogMu sync.Mutex

// runFacts is what Lookup knows of a tool's run that the log of a failed one
// says besides what the run itself tells.
type runFacts struct {
	logs      string   // the folder of the run logs
	connector string   // the connector's id
	title     string   // and its name
	build     string   // the build of the tool on this computer: the start of its checksum
	offered   string   // the build the EFP Portal offers
	secrets   []string // the connector's credentials, which never go into the file
	tool      string   // the tool that runs, whose own logs are read
	toolLogs  string   // the folder of the tools' own logs; "" when it cannot be made
	// logsBefore are the tool's own logs as they were before the run: a log
	// that is not among them, or that changed, was written during it.
	logsBefore map[string]toolLogStamp
}

// toolLogStamp is how one of a tool's own logs stood.
type toolLogStamp struct {
	modified time.Time
	size     int64
}

// runLogsDir is the folder of the run logs.
func (m *Manager) runLogsDir() string { return filepath.Join(m.DataDir, "logs", "runs") }

// factsLocked notes on a launch what the log of a failed run of t says
// (runlog.go), and the folder of the tools' own logs: every tool writes
// there, each under its own name (toolLogName).
func (m *Manager) factsLocked(c Connector, t Tool, launch *Launch) {
	f := &runFacts{logs: m.runLogsDir(), connector: c.ID, title: c.Title, offered: t.version(),
		build: buildOf(m.BinDir, t.Name, m.paths[t.Name]), tool: t.Name}
	for _, value := range c.Secrets {
		f.secrets = append(f.secrets, value)
	}
	// The folder keeps the name it had when only aws-auth wrote there.
	dir := m.dir("state", "aws-auth-logs")
	if os.MkdirAll(dir, 0o700) == nil {
		f.toolLogs = dir
		f.logsBefore = toolLogStamps(dir, t.Name)
	}
	launch.facts = f
}

// withToolLogs points the tool at the folder of the tools' own logs. It comes
// after the tool's own environment, which for mobile-auto and gh starts
// afresh (mobileauto.go, gh.go).
func (l *Launch) withToolLogs() {
	if l.facts == nil || l.facts.toolLogs == "" {
		return
	}
	dir := l.facts.toolLogs
	l.Env = append(withoutVars(l.Env, toolLogVar, awsAuthLogVar), toolLogVar+"="+dir)
	if l.facts.tool == awsAuthTool {
		l.Env = append(l.Env, awsAuthLogVar+"="+dir)
	}
}

// buildOf is the build of a tool's program on disk: the name of its folder
// under the tool's own, the start of its checksum (install.go).
func buildOf(bin, tool, program string) string {
	if program == "" {
		return ""
	}
	rel, err := filepath.Rel(filepath.Join(bin, tool), program)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	build, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	return build
}

// ToolBuilds names the build of each tool on this computer, for a summary of
// it: the start of the tool's checksum, as its folder is named.
func (m *Manager) ToolBuilds() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	builds := map[string]string{}
	for name, path := range m.paths {
		if build := buildOf(m.BinDir, name, path); build != "" {
			builds[name] = build
		}
	}
	return builds
}

// HideCredentials takes every credential of the member's connectors out of
// text, in each form a run log leaves out (credentialForms).
func (m *Manager) HideCredentials(text string) string {
	m.mu.Lock()
	forms := m.credentialFormsLocked()
	m.mu.Unlock()
	return hideForms(text, forms)
}

// HideCredentialsOfTail is HideCredentials of the end of a longer text: what
// is left at its start of a credential cut in two is taken off too.
func (m *Manager) HideCredentialsOfTail(text string) string {
	m.mu.Lock()
	forms := m.credentialFormsLocked()
	m.mu.Unlock()
	return hideForms(text[endOfForm(text, forms):], forms)
}

// CredentialsKnown says whether Spark has the member's connectors, and so the
// credentials HideCredentials takes out: not while it is signed out.
func (m *Manager) CredentialsKnown() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profile != nil
}

// credentialFormsLocked are the forms of every credential of the member's
// connectors (credentialForms).
func (m *Manager) credentialFormsLocked() []string {
	if m.profile == nil {
		return nil
	}
	var values []string
	for _, c := range m.profile.Connectors {
		for _, value := range c.Secrets {
			values = append(values, value)
		}
	}
	return credentialForms(values)
}

// keptRun is one run as it ended.
type keptRun struct {
	agent, tool, path, dir, note string
	args, env                    []string
	started                      time.Time
	exit                         int
	out, err                     []byte
	outCut, errCut               bool     // the run kept only the start of what the tool printed there
	hide                         []string // the forms of the proxy's password the run was handed (Launch.Hide)
	pid                          int      // the tool's process; 0 when it did not start
	failed                       bool     // the run failed whatever it answered: a card's Test said so
}

// keepCaptured keeps the log of a run of captured that failed, from the
// output it kept in memory; it returns the log's id, "" for none, and a way
// to keep it all the same when what it answered is taken for a failure
// (a card's Test), with the reason.
func (l Launch) keepCaptured(tool string, args []string, dir string, rec *Record, out, errOut *capped, pid int) (string, func(why string) string) {
	run := keptRun{agent: rec.Agent, tool: tool, path: l.Path, dir: dir, note: rec.Note, args: args, env: l.Env,
		started: rec.Time, exit: rec.Exit, out: out.buf.Bytes(), err: errOut.buf.Bytes(),
		outCut: out.over, errCut: errOut.over, hide: l.Hide, pid: pid}
	return l.facts.keep(run), func(why string) string {
		run.failed = true
		run.note = strings.TrimSpace(run.note + " " + why)
		return l.facts.keep(run)
	}
}

// keepAnswer keeps the log of an agent's request that failed, from the answer
// the runner wrote. It is read before the exit code is written: the sandbox
// removes the request's folder once it has read that.
func (l Launch) keepAnswer(req, tool string, args []string, dir string, rec *Record, exit int, note string, pid int) {
	if l.facts == nil {
		return
	}
	outPath, errPath := filepath.Join(req, "out"), filepath.Join(req, "err")
	if exit == 0 && len(l.facts.newToolLogs(pid)) == 0 {
		// Most runs go well: the start of the answer says whether this one did.
		out, _ := readHead(outPath, envelopeLook)
		errOut, _ := readHead(errPath, envelopeLook)
		if !failedRun(tool, 0, out, errOut) {
			return
		}
	}
	forms := l.facts.forms(l.Env, l.Hide)
	out, errOut := readEnds(outPath, runLogMax, forms), readEnds(errPath, runLogMax, forms)
	l.facts.keep(keptRun{agent: rec.Agent, tool: tool, path: l.Path, dir: dir, note: note, args: args, env: l.Env,
		started: rec.Time, exit: exit, out: out, err: errOut, hide: l.Hide, pid: pid})
}

// failedRun says whether a run of tool failed: its exit code is not 0, its
// JSON envelope says ok:false, or aws-auth says AWS did not confirm a sign-in
// (verified: false). Of an output, only the start is read: an envelope that
// says ok:false is short.
func failedRun(tool string, exit int, out, errOut []byte) bool {
	if exit != 0 {
		return true
	}
	env, ok := readEnvelope(string(out[:min(len(out), envelopeLook)]))
	if !ok {
		env, ok = readEnvelope(string(errOut[:min(len(errOut), envelopeLook)]))
	}
	return ok && (!env.OK || tool == awsAuthTool && env.Data["verified"] == false)
}

// keep writes the log of a run that failed and returns its id; "" for a run
// that went well, or a log that could not be written. A run whose tool wrote
// a log of its own failed too, whatever it answered.
func (f *runFacts) keep(run keptRun) (id string) {
	if f == nil {
		return ""
	}
	defer func() {
		if recover() != nil {
			id = ""
		}
	}()
	written := f.newToolLogs(run.pid)
	if !run.failed && !failedRun(run.tool, run.exit, run.out, run.err) && len(written) == 0 {
		return ""
	}
	forms := f.forms(run.env, run.hide)
	// A credential the run's cut went through leaves no start of it.
	if run.outCut {
		run.out = clearAfter(run.out, forms)
	}
	if run.errCut {
		run.err = clearAfter(run.err, forms)
	}
	text := f.text(run, forms) + toolLogsText(f.tool, f.toolLogs, written, forms)
	text = clipMiddle(hideForms(text, forms), runLogMax)
	return writeRunLog(f.logs, run.tool, []byte(text))
}

// forms are what a run's log takes out: the connector's credentials, a
// proxy's user and password in the environment, and every form of the
// proxy's password the run was handed; the longest first.
func (f *runFacts) forms(env, hide []string) []string {
	forms := credentialForms(append(slices.Clone(f.secrets), proxyCredentials(env)...))
	forms = append(forms, hide...)
	slices.SortStableFunc(forms, func(a, b string) int { return len(b) - len(a) })
	return forms
}

// clearAfter is the start of a longer text without what is left at its end
// of a form cut in two.
func clearAfter(head []byte, forms []string) []byte {
	return head[:len(head)-startOfForm(string(head), forms)]
}

// text is the log of a run: what ran, where and how it ended, the facts of
// the environment, and everything the tool printed.
func (f *runFacts) text(run keptRun, forms []string) string {
	var b strings.Builder
	line := func(label, value string) { fmt.Fprintf(&b, "%-12s %s\n", label+":", value) }
	b.WriteString("Spark: a connector's tool that failed\n\n")
	line("Time", run.started.In(hongKong).Format("2006-01-02 15:04:05.000")+" Hong Kong (UTC+8)")
	line("Spark", version.Number)
	line("Tool build", f.buildText(run.tool))
	line("OS", runtime.GOOS+"/"+runtime.GOARCH)
	line("Assistant", run.agent)
	line("Connector", f.connector+" ("+f.title+")")
	line("Tool", run.path)
	quoted := make([]string, len(run.args))
	for i, a := range run.args {
		quoted[i] = strconv.Quote(hideForms(a, forms)) // quoted, a form would no longer be the same
	}
	line("Args", strings.Join(quoted, " "))
	line("Folder", run.dir)
	line("Exit code", strconv.Itoa(run.exit))
	line("Duration", fmt.Sprintf("%.3f s", time.Since(run.started).Seconds()))
	if run.note != "" {
		line("Note", run.note)
	}
	b.WriteString("\n")
	b.WriteString(environmentFacts(run.env))
	printed := func(what string, data []byte) {
		if len(data) == 0 {
			fmt.Fprintf(&b, "\n--- %s: nothing ---\n", what)
			return
		}
		fmt.Fprintf(&b, "\n--- %s (%d bytes) ---\n", what, len(data))
		b.Write(data)
		if data[len(data)-1] != '\n' {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "--- end of %s ---\n", strings.ToLower(what))
	}
	printed("Standard output", run.out)
	printed("Standard error", run.err)
	if run.outCut || run.errCut {
		b.WriteString("\nThe tool printed more than the run keeps: the output above is its start.\n")
	}
	return b.String()
}

// buildText says which build of the tool ran, next to the one the EFP Portal offers.
func (f *runFacts) buildText(tool string) string {
	switch {
	case f.build == "":
		return "not known"
	case f.offered == "" || f.build == f.offered:
		return tool + " " + f.build + ", the build the EFP Portal offers"
	}
	return tool + " " + f.build + "; the EFP Portal offers " + f.offered
}

// environmentFacts says what a tool's environment held: the values a sign-in
// or a request depends on, a proxy without its user name and password, the
// programs aws-auth starts as the tool's PATH finds them, and the names of
// the other variables, without their values.
func environmentFacts(env []string) string {
	key := func(name string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(name) // Windows reads a variable's name in any case
		}
		return name
	}
	values := map[string]string{}
	var names []string
	for _, pair := range env {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "" {
			continue
		}
		if _, seen := values[key(name)]; !seen {
			names = append(names, name)
		}
		values[key(name)] = value // the last one counts, as for the process
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToUpper(names[i]) < strings.ToUpper(names[j]) })

	var b strings.Builder
	b.WriteString("Environment (values of these only):\n")
	// A name in another case is the same variable on Windows and another one
	// elsewhere, where the tools read both: each that is set is shown.
	given := map[string]func(string) string{
		"AWS_DEFAULT_REGION": func(v string) string { return v },
		"AWS_REGION":         func(v string) string { return v },
		"AWS_CA_BUNDLE":      fileFacts,
		"HTTPS_PROXY":        proxyShown,
		"HTTP_PROXY":         proxyShown,
		"ALL_PROXY":          proxyShown,
		"NO_PROXY":           noProxyShown,
	}
	for _, want := range []string{"AWS_DEFAULT_REGION", "AWS_REGION", "AWS_CA_BUNDLE", "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"} {
		set := false
		for _, name := range names {
			if strings.ToUpper(name) == want {
				set = true
				fmt.Fprintf(&b, "  %s=%s\n", name, given[want](values[key(name)]))
			}
		}
		if !set && want != "ALL_PROXY" {
			fmt.Fprintf(&b, "  %s is not set\n", want)
		}
	}
	var others []string
	for _, name := range names {
		if given[strings.ToUpper(name)] == nil {
			others = append(others, name)
		}
	}
	for _, program := range []string{"adfs-assume", "saml2aws"} {
		if found := findOnPath(program, values[key("PATH")], values[key("PATHEXT")]); found != "" {
			fmt.Fprintf(&b, "  %s on the tool's PATH: %s\n", program, found)
		} else {
			fmt.Fprintf(&b, "  %s on the tool's PATH: not found\n", program)
		}
	}
	b.WriteString("Other variables (names only):\n")
	b.WriteString(wrapped(others, "  ", 100))
	return b.String()
}

// fileFacts says where a file is, how large it is and what its checksum is.
func fileFacts(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return path + " (cannot be read: " + reasonOf(err) + ")"
	}
	defer file.Close()
	sum := sha256.New()
	size, err := io.Copy(sum, file)
	if err != nil {
		return path + " (cannot be read: " + reasonOf(err) + ")"
	}
	return fmt.Sprintf("%s (%d bytes, sha256 %x)", path, size, sum.Sum(nil))
}

// reasonOf is why a file could not be read, without the path, which is said already.
func reasonOf(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// proxyShown is a proxy's address as scheme://host:port: never its user name
// or password.
func proxyShown(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "(empty)"
	}
	if u, err := url.Parse(value); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	// Without a scheme, which the tools read as http://.
	if u, err := url.Parse("http://" + value); err == nil && u.Host != "" {
		return u.Host + " (no scheme)"
	}
	return "(set, but not an address)"
}

// noProxyShown is the list of addresses reached directly, without anything
// in one of them that could be a user name or password.
func noProxyShown(value string) string {
	var hosts []string
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if i := strings.LastIndex(entry, "@"); i >= 0 {
			entry = entry[i+1:]
		}
		if entry != "" {
			hosts = append(hosts, entry)
		}
	}
	return strings.Join(hosts, ",")
}

// proxyCredentials are the user names and passwords of the proxies in a
// tool's environment, together, and the passwords alone: what a tool that
// prints its environment or a verbose request would show.
func proxyCredentials(env []string) []string {
	var values []string
	for _, pair := range env {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(name) {
		case "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY":
		default:
			continue
		}
		u, err := url.Parse(strings.TrimSpace(value))
		if (err != nil || u.Host == "") && !strings.Contains(value, "://") {
			u, err = url.Parse("http://" + strings.TrimSpace(value))
		}
		if err != nil || u.User == nil {
			continue
		}
		password, has := u.User.Password()
		if !has || password == "" {
			continue
		}
		user := u.User.Username()
		values = append(values, password, user+":"+password, u.User.String())
	}
	return values
}

// findOnPath is the program of that name the tool would start: the first one
// in the folders of its PATH, with the endings of PATHEXT on Windows.
func findOnPath(name, path, pathext string) string {
	endings := []string{""}
	if runtime.GOOS == "windows" {
		if pathext == "" {
			pathext = ".COM;.EXE;.BAT;.CMD"
		}
		endings = nil
		for _, e := range strings.Split(pathext, ";") {
			if e = strings.TrimSpace(e); e != "" {
				endings = append(endings, strings.ToLower(e))
			}
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		for _, ending := range endings {
			candidate := filepath.Join(dir, name+ending)
			info, err := os.Stat(candidate)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
				continue
			}
			return candidate
		}
	}
	return ""
}

// wrapped lists names separated by commas, in lines of about width characters.
func wrapped(names []string, indent string, width int) string {
	if len(names) == 0 {
		return indent + "(none)\n"
	}
	var b strings.Builder
	line := indent
	for i, name := range names {
		item := name
		if i < len(names)-1 {
			item += ","
		}
		if len(line) > len(indent) && len(line)+1+len(item) > width {
			b.WriteString(line + "\n")
			line = indent
		}
		if len(line) > len(indent) {
			line += " "
		}
		line += item
	}
	b.WriteString(line + "\n")
	return b.String()
}

// toolLogStamps are tool's own logs in dir as they stand.
func toolLogStamps(dir, tool string) map[string]toolLogStamp {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	stamps := map[string]toolLogStamp{}
	for _, e := range entries {
		if _, ok := toolLogPid(tool, e.Name()); !ok {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			stamps[e.Name()] = toolLogStamp{modified: info.ModTime(), size: info.Size()}
		}
	}
	return stamps
}

// toolLogName is the name of one of a tool's own logs:
// <tool>-<UTC time>-<command>-<pid>.log, with -2 and on before .log when the
// name was taken, so that they sort oldest first. Each tool keeps its newest
// few itself. The time right after the tool's name tells aws's logs from
// aws-auth's.
var toolLogName = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*?)-[0-9]{8}T[0-9]{6}\.[0-9]{3}Z-.+?-([0-9]+)(?:-[0-9]+)?\.log$`)

// toolLogPid finds the process id in the name of one of tool's own logs; ok
// is false for a name that is not one.
func toolLogPid(tool, name string) (pid string, ok bool) {
	m := toolLogName.FindStringSubmatch(name)
	if m == nil || m[1] != tool {
		return "", false
	}
	return m[2], true
}

// newToolLogs are the names of the logs of its own that the run's tool wrote
// as process pid, oldest first: its full log of each command that failed.
// Another run of the tool that ran meanwhile wrote under its own pid, and
// another tool under its own name. A tool from before EFP_TOOL_LOG_DIR
// writes none, aws-auth from before AWS_AUTH_LOG_DIR none either.
func (f *runFacts) newToolLogs(pid int) []string {
	if f == nil || f.toolLogs == "" || pid <= 0 {
		return nil
	}
	var names []string
	for name, now := range toolLogStamps(f.toolLogs, f.tool) {
		if p, _ := toolLogPid(f.tool, name); p != strconv.Itoa(pid) {
			continue
		}
		if before, ok := f.logsBefore[name]; !ok || !before.modified.Equal(now.modified) || before.size != now.size {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// toolLogsText is tool's own logs of the run, each whole up to runLogMax
// bytes, to go after what the run printed.
func toolLogsText(tool, dir string, names []string, forms []string) string {
	var b strings.Builder
	for _, name := range names {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		data, err := readHead(path, runLogMax)
		if err != nil {
			continue
		}
		if int64(len(data)) < info.Size() {
			data = clearAfter(data, forms)
		}
		fmt.Fprintf(&b, "\n--- %s's own log: %s (%d bytes) ---\n", tool, name, info.Size())
		b.Write(data)
		if len(data) > 0 && data[len(data)-1] != '\n' {
			b.WriteString("\n")
		}
		if int64(len(data)) < info.Size() {
			fmt.Fprintf(&b, "[... the last %d bytes of this file are left out ...]\n", info.Size()-int64(len(data)))
		}
		fmt.Fprintf(&b, "--- end of %s ---\n", name)
	}
	return b.String()
}

// readHead reads at most n bytes from the start of a file.
func readHead(path string, n int) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, int64(n)))
}

// credentialForms are the ways the given credentials show in what a tool
// prints, longest first: each value of shortestCredential bytes or more in
// the forms the proxy's password is taken out in (aloneForms in redact.go:
// as it is, URL-escaped, in a URL's user info, JSON- and %q-escaped), every
// %XX also as %xx, and in base64. Base64 is written for the value alone and
// for the value inside a longer text, such as a Basic sign-in of
// user:token, at each of the three places a value can start in it.
func credentialForms(values []string) []string {
	var forms []string
	for _, value := range values {
		if len(value) < shortestCredential {
			continue
		}
		forms = append(forms, aloneForms(value)...)
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
			forms = append(forms, enc.EncodeToString([]byte(value)))
		}
		for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			for shift := 0; shift < 3; shift++ {
				if inside := base64Inside(enc, value, shift); len(inside) >= 8 {
					forms = append(forms, inside)
				}
			}
		}
	}
	return withLowerEscapes(forms)
}

// base64Inside is the part of a value's base64 that is the same wherever in
// a longer text the value starts, shift bytes after a multiple of three: the
// characters that hold a bit of the bytes around it are left out.
func base64Inside(enc *base64.Encoding, value string, shift int) string {
	encoded := enc.EncodeToString(append(make([]byte, shift), value...))
	// The bits of the bytes before the value end in the first characters.
	skip := []int{0, 2, 3}[shift]
	end := len(encoded)
	if (shift+len(value))%3 != 0 {
		end-- // and the last character holds bits of the byte after it
	}
	if skip >= end {
		return ""
	}
	return encoded[skip:end]
}

// hideForms is text with every one of forms put out of sight.
func hideForms(text string, forms []string) string {
	for _, form := range forms {
		if strings.Contains(text, form) {
			text = strings.ReplaceAll(text, form, credentialMark)
		}
	}
	return text
}

// clipMiddle keeps the start and the end of a text longer than max bytes,
// with a line between them that says how much was cut.
func clipMiddle(text string, max int) string {
	if len(text) <= max {
		return text
	}
	room := max - len(cutNote) - 20
	head := room / 2
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	start := len(text) - (room - room/2)
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[:head] + fmt.Sprintf(cutNote, start-head) + text[start:]
}

// cutNote stands where the middle of a text was cut out.
const cutNote = "\n\n[... %d bytes cut here: the start and the end are kept ...]\n\n"

// readEnds reads a file whole when it is max bytes or less, and otherwise
// its start and its end, max bytes in all, with a note of what was cut:
// what a tool printed may be far more than a log keeps. A form cut in two
// leaves no part of it at either side of the cut.
func readEnds(path string, max int, forms []string) []byte {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() <= int64(max) {
		data, _ := io.ReadAll(io.LimitReader(file, int64(max)))
		return data
	}
	head := make([]byte, max/2)
	n, _ := io.ReadFull(file, head)
	tail := make([]byte, max-max/2)
	k, _ := file.ReadAt(tail, info.Size()-int64(len(tail)))
	kept, end := clearAfter(head[:n], forms), tail[endOfForm(string(tail[:k]), forms):k]
	cut := fmt.Sprintf(cutNote, info.Size()-int64(len(kept))-int64(len(end)))
	return slices.Concat(kept, []byte(cut), end)
}

// writeRunLog writes one run log, readable by the member alone, and keeps the
// newest runLogsKept; it returns the log's id, "" when it could not be written.
func writeRunLog(dir, tool string, data []byte) string {
	runLogMu.Lock()
	defer runLogMu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	_ = os.Chmod(dir, 0o700)
	if !safeName(tool) {
		tool = "tool"
	}
	var random [3]byte
	_, _ = rand.Read(random[:])
	id := time.Now().UTC().Format("20060102T150405.000Z") + "-" + tool + "-" + hex.EncodeToString(random[:]) + ".log"
	path := filepath.Join(dir, id)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ""
	}
	_, werr := file.Write(data)
	if cerr := file.Close(); werr != nil || cerr != nil {
		_ = os.Remove(path)
		return ""
	}
	pruneRunLogs(dir, runLogsKept)
	return id
}

// pruneRunLogs removes all but the newest keep run logs. Their names start
// with the time, so the newest sort last. Any other file is left alone.
func pruneRunLogs(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var logs []string
	for _, e := range entries {
		if e.Type().IsRegular() && runLogName.MatchString(e.Name()) {
			logs = append(logs, e.Name())
		}
	}
	if len(logs) <= keep {
		return
	}
	sort.Strings(logs)
	for _, name := range logs[:len(logs)-keep] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

// runLogPath is the file of the run log of that id: a file of the run logs'
// folder alone, never one elsewhere.
func runLogPath(dir, id string) (string, error) {
	if !runLogName.MatchString(id) || filepath.Base(id) != id || filepath.IsAbs(id) {
		return "", errors.New("that is not the log of a run")
	}
	path := filepath.Join(dir, id)
	if filepath.Dir(path) != filepath.Clean(dir) {
		return "", errors.New("that is not the log of a run")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", errors.New("the log of that run is no longer on this computer: Spark keeps the newest 50")
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("that is not the log of a run")
	}
	return path, nil
}

// RunLog is the text of the log of a failed run, by its id, as Copy details
// hands it over: CopyMax bytes at most, its start and its end.
func (m *Manager) RunLog(id string) (string, error) {
	path, err := runLogPath(m.runLogsDir(), id)
	if err != nil {
		return "", err
	}
	data, err := readHead(path, runLogMax+(64<<10))
	if err != nil {
		return "", err
	}
	return clipMiddle(string(data), CopyMax), nil
}
