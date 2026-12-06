package hosttools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Spark apps are pages that run inside Spark, on the member's own computer.
// The Portal keeps each one's files as a zip, its bundle, and lists the ones
// the member may open now (docs/DESKTOP_CONTRACT.md, section 11 of the
// Portal). This is the Portal's side of them: the list, a bundle, an icon, and
// the one way an app reaches past its own pages to the member's tools,
// RunConnector.

// SparkApp is one Spark app the member may open now.
type SparkApp struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Owner       string   `json:"owner"`
	Mine        bool     `json:"mine"`
	Version     string   `json:"version"` // the start of the commit it runs
	Entry       string   `json:"entry"`   // the page it opens with, inside the bundle
	Permissions []string `json:"permissions"`
	Bundle      struct {
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
		URL    string `json:"url"`
	} `json:"bundle"`
	Icon string `json:"icon"` // an address on the Portal; "" for none
	Page string `json:"page"` // its page on the Portal
}

// SparkApps is the Portal's list.
type SparkApps struct {
	Enabled bool       `json:"enabled"` // false: this Portal has no apps
	Page    string     `json:"page"`    // the Portal's own list
	Apps    []SparkApp `json:"apps"`
}

// The most one app's files may be: what the Portal itself allows a bundle.
const (
	MaxBundleBytes = 24 << 20 // the zip; its files are at most 20 MB together
	MaxBundleFiles = 1000
	maxIconBytes   = 256 << 10
)

var (
	appID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Apps asks the Portal for the Spark apps the member may open now. An app
// the list leaves out is one Spark must no longer open.
func (m *Manager) Apps(ctx context.Context) (SparkApps, error) {
	list := SparkApps{Apps: []SparkApp{}}
	portal, err := m.read(ctx, "/api/desktop/apps", &list)
	if err != nil {
		return SparkApps{Apps: []SparkApp{}}, err
	}
	kept := []SparkApp{}
	for _, app := range list.Apps {
		// Only what can be checked and kept: an id that is a folder name, a bundle with its digest.
		if !appID.MatchString(app.ID) || !hexSHA256.MatchString(app.Bundle.SHA256) || app.Bundle.Size <= 0 || app.Bundle.Size > MaxBundleBytes {
			continue
		}
		if app.Permissions == nil {
			app.Permissions = []string{}
		}
		app.Page = onPortal(portal, app.Page)
		kept = append(kept, app)
	}
	list.Apps = kept
	list.Page = onPortal(portal, list.Page)
	return list, nil
}

// fetchPortal reads one address of the Portal that answers with a file, at most limit bytes of it.
func (m *Manager) fetchPortal(ctx context.Context, address string, limit int64) ([]byte, string, error) {
	m.mu.Lock()
	s := m.sess
	m.mu.Unlock()
	if s.Token == "" {
		return nil, "", errors.New("Spark is not signed in to the EFP Portal, which is where apps come from")
	}
	if !strings.HasPrefix(address, "/api/desktop/apps/") {
		return nil, "", errors.New("that is not an address of an app on the EFP Portal")
	}
	ask, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := portalRequest(ask, s, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := m.client().Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, "", ErrSignedOut
	case http.StatusUpgradeRequired:
		return nil, "", ErrTooOld
	case http.StatusNotFound:
		return nil, "", ErrAppGone
	default:
		return nil, "", problemOf(resp)
	}
	// One byte more than allowed is read, so that a larger answer is noticed.
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", fmt.Errorf("the download from the EFP Portal broke off: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, "", errors.New("the EFP Portal's download is larger than it said")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// ErrAppGone is the Portal saying the member may no longer open the app.
var ErrAppGone = errors.New("this app is no longer available to you on the EFP Portal")

// AppBundle downloads the app's bundle and checks it against the list: its
// size and SHA-256 must be the ones the list named.
func (m *Manager) AppBundle(ctx context.Context, app SparkApp) ([]byte, error) {
	if !appID.MatchString(app.ID) || !hexSHA256.MatchString(app.Bundle.SHA256) {
		return nil, errors.New("that is not an app of the EFP Portal's list")
	}
	data, _, err := m.fetchPortal(ctx, "/api/desktop/apps/"+url.PathEscape(app.ID)+"/bundle", app.Bundle.Size)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != app.Bundle.Size || hex.EncodeToString(sum[:]) != app.Bundle.SHA256 {
		return nil, errors.New("the app's files from the EFP Portal are not the ones it listed; nothing of them was opened")
	}
	return data, nil
}

// AppIcon downloads the app's icon: a PNG, JPEG, GIF or WebP image, never markup.
func (m *Manager) AppIcon(ctx context.Context, app SparkApp) ([]byte, string, error) {
	if !appID.MatchString(app.ID) || app.Icon == "" {
		return nil, "", errors.New("this app has no icon")
	}
	data, _, err := m.fetchPortal(ctx, "/api/desktop/apps/"+url.PathEscape(app.ID)+"/icon", maxIconBytes)
	if err != nil {
		return nil, "", err
	}
	kind := http.DetectContentType(data)
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return data, kind, nil
	}
	return nil, "", errors.New("the app's icon is not a picture Spark shows")
}

// ConnectorRun is one run of a connector's tool for an app.
type ConnectorRun struct {
	App       string   // the app's name, for the log
	Connector string   // the connector, whose tool of the same name runs
	Args      []string // the tool's arguments
	Stdin     string   // what the tool reads, when it reads anything
	Dir       string   // the folder it runs in: the app's own, empty but for what the app put there
	// Allowed are the folders a path among the arguments may lead into: Dir
	// and the folders the member picked for the app. Any other path is refused.
	Allowed   []string
	Timeout   time.Duration // 5 minutes when zero
	MaxOutput int           // bytes of output and of errors each; 4 MiB when zero
}

// ConnectorResult is what the tool printed and how it ended.
type ConnectorResult struct {
	Out       string `json:"out"`
	Err       string `json:"err"`
	Exit      int    `json:"exit"`
	Truncated bool   `json:"truncated"` // it printed more than an app is given
}

// capped keeps the first max bytes written to it and counts the rest.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
			c.over = true
		} else {
			c.buf.Write(p)
		}
	} else if len(p) > 0 {
		c.over = true
	}
	return len(p), nil
}

// RunConnector runs the main tool of one of the member's connectors for an
// app, the way an agent's request runs it (Lookup), with an app's limits: no
// hidden tool, nothing but the tool named after the connector, every argument
// read as a path that must stay inside the allowed folders, the output kept
// in memory and capped, and a shorter time limit. Every run is logged.
func (m *Manager) RunConnector(ctx context.Context, run ConnectorRun) (ConnectorResult, error) {
	tool := run.Connector
	if !safeName(tool) || !m.connectorTool(tool) {
		return ConnectorResult{}, fmt.Errorf("%s is not a connector an app can use", tool)
	}
	if run.Dir == "" {
		return ConnectorResult{}, errors.New("the app has no folder to run the tool in")
	}
	if place := pathOutside(run.Args, run.Dir, run.Allowed); place != "" {
		return ConnectorResult{}, fmt.Errorf("%q leads outside the folders this app may use; put the text in the tool's input instead", place)
	}
	launch, err := m.Lookup(tool)
	if err != nil {
		return ConnectorResult{}, err
	}
	if launch.Cleanup != nil {
		defer launch.Cleanup()
	}
	timeout := run.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	limit := run.MaxOutput
	if limit <= 0 {
		limit = 4 << 20
	}
	rec := Record{Time: time.Now(), Agent: "app:" + run.App, Tool: tool, Args: clip(run.Args), Dir: run.Dir}
	started := time.Now()
	defer func() {
		rec.Millis = time.Since(started).Milliseconds()
		m.Log(rec)
	}()

	out := &capped{max: limit}
	errOut := &capped{max: limit}
	cmd := exec.Command(launch.Path, run.Args...)
	cmd.Dir, cmd.Env = run.Dir, launch.Env
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.Stdin = strings.NewReader(run.Stdin)
	proc, err := start(cmd)
	if err != nil {
		rec.Exit, rec.Note = ExitRefused, "could not be started: "+err.Error()
		return ConnectorResult{}, fmt.Errorf("%s could not be started: %w", tool, err)
	}
	defer proc.release()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	result := func(exit int) ConnectorResult {
		rec.Exit = exit
		return ConnectorResult{Out: out.buf.String(), Err: errOut.buf.String(), Exit: exit, Truncated: out.over || errOut.over}
	}
	select {
	case err := <-done:
		var exit *exec.ExitError
		switch {
		case err == nil:
			return result(0), nil
		case errors.As(err, &exit):
			return result(exit.ExitCode()), nil
		default:
			rec.Note = err.Error()
			return result(1), nil
		}
	case <-ctx.Done():
		proc.kill()
		<-done
		rec.Note = "stopped: the app was closed"
		return result(ExitCancelled), nil
	case <-deadline.C:
		proc.kill()
		<-done
		rec.Note = fmt.Sprintf("stopped: %s ran longer than %s", tool, timeout)
		return result(ExitTimedOut), nil
	}
}

// connectorTool says whether the member's profile has a connector of this id
// whose own, shown tool carries the same name: the only tool an app may run.
func (m *Manager) connectorTool(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.profile == nil {
		return false
	}
	for _, c := range m.profile.Connectors {
		if c.ID != id {
			continue
		}
		for _, t := range m.offered(c) {
			if t.Name == id && !t.Hidden {
				return true
			}
		}
	}
	return false
}

// pathOutside names the first argument that, read as a path from dir, leads
// outside every allowed folder, or "" when there is none. As for gh
// (ghOutside), every argument is read as a path, so that no option of a tool
// that takes a file can reach one the member did not give the app; text that
// is not a path stays inside dir and is no path at all. The value of
// --option=value and what follows an @ count as paths too.
func pathOutside(args []string, dir string, allowed []string) string {
	for _, arg := range args {
		candidates := []string{arg}
		if strings.HasPrefix(arg, "-") {
			candidates = nil
			if _, value, ok := strings.Cut(arg, "="); ok {
				candidates = append(candidates, value)
			}
		}
		for _, c := range append([]string(nil), candidates...) {
			if _, file, ok := strings.Cut(c, "@"); ok {
				candidates = append(candidates, file)
			}
		}
		for _, c := range candidates {
			if c == "" {
				continue
			}
			place := ghPlace(c, dir)
			inside := false
			for _, folder := range allowed {
				if folder != "" && within(place, filepath.Clean(folder)) {
					inside = true
					break
				}
			}
			if !inside {
				return arg
			}
		}
	}
	return ""
}

// AppFolder makes sure an app's own folder exists and is empty of anything
// but what the app keeps there; it is where its tools run.
func AppFolder(path string) error {
	return os.MkdirAll(path, 0o700)
}
