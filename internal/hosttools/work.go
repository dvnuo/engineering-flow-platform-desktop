package hosttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"engineering-flow-platform-desktop/internal/archive"
)

// What a signed-in member gets from the Portal besides connectors and tools:
// the assistant types with their instructions and skills, and a look at
// their apps and tasks. The app shows the last two and opens them in the
// browser; it starts nothing on the Portal.

// AssistantType is a preset the Portal's administrators keep for one kind of
// work: instructions and skills an agent is started with.
type AssistantType struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

// The most a kit may be: what the Portal itself allows one to hold.
const (
	maxKitDownload = 128 << 20
	maxKitFiles    = 5000
	maxKitBytes    = 128 << 20
)

var kitID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,80}$`)

// assistantTypesLocked is the types of the Portal's last answer.
func (m *Manager) assistantTypesLocked() []AssistantType {
	list := []AssistantType{}
	if m.profile != nil {
		for _, t := range m.profile.AssistantTypes {
			if kitID.MatchString(t.ID) && strings.TrimSpace(t.Name) != "" {
				list = append(list, t)
			}
		}
	}
	return list
}

// AssistantType finds one type the Portal offers.
func (m *Manager) AssistantType(id string) (AssistantType, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.assistantTypesLocked() {
		if t.ID == id {
			return t, true
		}
	}
	return AssistantType{}, false
}

// problemOf reads why the Portal refused, in its own words when it gave any.
func problemOf(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var problem struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(data, &problem) == nil {
		if text, ok := problem.Detail.(string); ok && text != "" {
			return errors.New(text)
		}
	}
	return fmt.Errorf("the EFP Portal answered %s", resp.Status)
}

// KitFolder returns a folder on this machine that holds the instructions and
// skills of an assistant type, laid out as the Portal hands them out. It asks
// the Portal whether it has a newer set and fetches that. When the Portal
// cannot be asked, or refuses, the copy from last time is returned together
// with the reason; with no copy the folder is empty.
func (m *Manager) KitFolder(ctx context.Context, id string) (string, error) {
	if !kitID.MatchString(id) {
		return "", errors.New("that is not an assistant type")
	}
	m.kitMu.Lock() // one at a time: two agents of one type would write the same folder
	defer m.kitMu.Unlock()

	base := m.dir("kits", id)
	files := filepath.Join(base, "files")
	known := ""
	if data, err := os.ReadFile(filepath.Join(base, "etag")); err == nil {
		if info, err := os.Stat(files); err == nil && info.IsDir() {
			known = strings.TrimSpace(string(data))
		}
	}
	have := func(reason error) (string, error) {
		if known != "" {
			return files, reason
		}
		return "", reason
	}

	m.mu.Lock()
	s := m.sess
	m.mu.Unlock()
	if s.Token == "" {
		return have(errors.New("EFP Desktop is not signed in to the EFP Portal, which is where an assistant type's instructions and skills come from"))
	}
	ask, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := portalRequest(ask, s, http.MethodGet, "/api/desktop/kits/"+url.PathEscape(id), nil)
	if err != nil {
		return have(err)
	}
	req.Header.Set("Accept", "application/zip, application/json")
	if known != "" {
		req.Header.Set("If-None-Match", known)
	}
	resp, err := m.client().Do(req)
	if err != nil {
		return have(fmt.Errorf("the EFP Portal cannot be reached: %w", err))
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return files, nil
	case http.StatusOK:
	case http.StatusUnauthorized:
		return have(ErrSignedOut)
	case http.StatusUpgradeRequired:
		return have(ErrTooOld)
	case http.StatusNotFound:
		return have(errors.New("the EFP Portal no longer offers this assistant type"))
	default:
		return have(problemOf(resp))
	}

	if err := os.MkdirAll(base, 0o700); err != nil {
		return have(err)
	}
	packed := filepath.Join(base, "kit.zip.part")
	defer os.Remove(packed)
	out, err := os.Create(packed)
	if err != nil {
		return have(err)
	}
	// One byte more than allowed is read, so that a larger file is noticed.
	n, err := io.Copy(out, io.LimitReader(resp.Body, maxKitDownload+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	switch {
	case err != nil:
		return have(fmt.Errorf("the download from the EFP Portal broke off: %w", err))
	case n > maxKitDownload:
		return have(errors.New("the EFP Portal's download for this assistant type is too large"))
	}
	fresh := files + ".new"
	_ = os.RemoveAll(fresh)
	defer os.RemoveAll(fresh)
	if _, err := archive.Unzip(packed, fresh, archive.Limits{Entries: maxKitFiles, Bytes: maxKitBytes}, nil); err != nil {
		return have(err)
	}
	// An archive with nothing in it is no kit, and no reason to give up the
	// copy from last time.
	if entries, err := os.ReadDir(fresh); err != nil || len(entries) == 0 {
		return have(errors.New("the EFP Portal's download for this assistant type holds nothing"))
	}
	// The mark goes first and comes back last: a folder without it is fetched again.
	_ = os.Remove(filepath.Join(base, "etag"))
	if err := os.RemoveAll(files); err != nil {
		known = ""
		return "", err
	}
	if err := os.Rename(fresh, files); err != nil {
		known = ""
		return "", err
	}
	if etag := strings.TrimSpace(resp.Header.Get("ETag")); etag != "" {
		_ = writeFile(filepath.Join(base, "etag"), []byte(etag+"\n"), 0o600)
	}
	return files, nil
}

// PortalApp is one app on the Portal the member can open.
type PortalApp struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Owner       string `json:"owner"`
	Mine        bool   `json:"mine"`
	Ready       bool   `json:"ready"` // opening it leads somewhere now
	URL         string `json:"url"`   // the app itself
	Page        string `json:"page"`  // its page on the Portal
}

// PortalApps is the member's apps and the ones shared with them.
type PortalApps struct {
	Enabled bool        `json:"enabled"` // false: this Portal has no apps
	Page    string      `json:"page"`    // the Portal's own list
	Apps    []PortalApp `json:"apps"`
}

// PortalTask is one of the member's tasks on the Portal.
type PortalTask struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Assistant string `json:"assistant"`
	Created   string `json:"created"` // UTC, as the Portal writes a time
	Updated   string `json:"updated"`
	Page      string `json:"page"`
}

// PortalTasks is the member's own tasks, newest first.
type PortalTasks struct {
	Page  string       `json:"page"`
	Tasks []PortalTask `json:"tasks"`
}

// onPortal makes an address the Portal gave one a browser can open: a path is
// on the Portal, and anything else has to be a web address.
func onPortal(portal, address string) string {
	switch {
	case strings.HasPrefix(address, "/"):
		return portal + address
	case strings.HasPrefix(address, "https://"), strings.HasPrefix(address, "http://"):
		return address
	}
	return ""
}

func (m *Manager) read(ctx context.Context, path string, out any) (portal string, err error) {
	m.mu.Lock()
	s := m.sess
	m.mu.Unlock()
	if s.Token == "" {
		return "", errors.New("sign in to the EFP Portal first")
	}
	ask, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := portalRequest(ask, s, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	if m.Lang != nil {
		if lang := m.Lang(); lang != "" {
			req.Header.Set("Accept-Language", lang)
		}
	}
	err = call(m.client(), req, out)
	switch {
	case errors.Is(err, ErrSignedOut), errors.Is(err, ErrTooOld):
		_ = m.Refresh(ctx) // the same answer there, which is where the app takes note of it
	case errors.Is(err, ErrNoSupport):
		err = errors.New("this EFP Portal does not offer that to EFP Desktop yet (it answered 404)")
	}
	return s.Portal, err
}

// Apps asks the Portal for the member's apps.
func (m *Manager) Apps(ctx context.Context) (PortalApps, error) {
	list := PortalApps{Apps: []PortalApp{}}
	portal, err := m.read(ctx, "/api/desktop/apps", &list)
	if err != nil {
		return PortalApps{Apps: []PortalApp{}}, err
	}
	if list.Apps == nil {
		list.Apps = []PortalApp{}
	}
	list.Page = onPortal(portal, list.Page)
	for i := range list.Apps {
		list.Apps[i].URL = onPortal(portal, list.Apps[i].URL)
		list.Apps[i].Page = onPortal(portal, list.Apps[i].Page)
	}
	return list, nil
}

// Tasks asks the Portal for the member's tasks.
func (m *Manager) Tasks(ctx context.Context) (PortalTasks, error) {
	list := PortalTasks{Tasks: []PortalTask{}}
	portal, err := m.read(ctx, "/api/desktop/tasks", &list)
	if err != nil {
		return PortalTasks{Tasks: []PortalTask{}}, err
	}
	if list.Tasks == nil {
		list.Tasks = []PortalTask{}
	}
	list.Page = onPortal(portal, list.Page)
	for i := range list.Tasks {
		list.Tasks[i].Page = onPortal(portal, list.Tasks[i].Page)
	}
	return list, nil
}
