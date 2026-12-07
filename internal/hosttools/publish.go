package hosttools

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// Publishing an app made in Spark: the Portal's side of it (its
// DESKTOP_CONTRACT.md, section 11.3). Spark pushes the app's folder to a
// repository of the member's with their GitHub connector (internal/apppublish),
// then asks the Portal here to deploy it, and manages it here after.

// ErrNoPublishing says the Portal has no address for publishing from Spark:
// it is older than this Spark, or its apps are off.
var ErrNoPublishing = errors.New("this EFP Portal does not take apps from Spark: its apps are off, or it needs a newer version")

// GitHubAccount is the host and token of the member's GitHub connector, for
// Spark's own use: an app made in Spark is published with them. The token
// stays in Spark: it is never given to a sandbox or a page.
func (m *Manager) GitHubAccount() (host, token string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.sess.Token == "":
		return "", "", errors.New("sign in to the EFP Portal first, under Connectors")
	case m.outdated:
		return "", "", ErrTooOld
	}
	c, ok := m.connector("github")
	if !ok || !c.Configured || !c.hasConfig() {
		return "", "", errors.New("the GitHub connector is not set up for you on the EFP Portal; an app is published with it. Set it up under Connectors")
	}
	return ghSignIn(c)
}

// PublishInfo is what Spark needs before it pushes an app.
type PublishInfo struct {
	GitHubHost     string   `json:"githubHost"`     // the GitHub the Portal reads apps from
	ServiceAccount string   `json:"serviceAccount"` // the account to invite to read the repository
	Owner          string   `json:"owner"`          // the member's Portal username, which the app's manifest lists under owners
	Visibilities   []string `json:"visibilities"`   // who may open an app: private, public (the group), platform (every member)
}

// ManagedApp is one of the member's own Spark apps, as its owner manages it.
type ManagedApp struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
	Repo        string `json:"repo"` // the repository's page
	Ref         string `json:"ref"`
	Enabled     bool   `json:"enabled"`
	Deployed    bool   `json:"deployed"`
	Commit      string `json:"commit"`    // what it runs now; "" before its first release
	Deploying   string `json:"deploying"` // a release still running; "" for none
	CanRollBack bool   `json:"canRollBack"`
}

type managedAnswer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
	Repo        string `json:"repo"`
	Ref         string `json:"ref"`
	Enabled     bool   `json:"enabled"`
	Deployed    bool   `json:"deployed"`
	Commit      string `json:"commit"`
	Deploying   string `json:"deploying"`
	CanRollBack bool   `json:"can_roll_back"`
}

func (a managedAnswer) app() ManagedApp {
	return ManagedApp{
		ID: a.ID, Name: a.Name, Description: a.Description, Visibility: a.Visibility, Repo: a.Repo, Ref: a.Ref,
		Enabled: a.Enabled, Deployed: a.Deployed, Commit: a.Commit, Deploying: a.Deploying, CanRollBack: a.CanRollBack,
	}
}

// AppRelease is one deployment or rollback of an app.
type AppRelease struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"`   // deploy or rollback
	Status   string        `json:"status"` // queued, running, succeeded or failed
	Commit   string        `json:"commit"`
	Message  string        `json:"message"` // the commit's first line
	By       string        `json:"by"`
	Started  string        `json:"started"` // UTC
	Finished string        `json:"finished"`
	Current  bool          `json:"current"` // the app runs it now
	Error    string        `json:"error"`
	Steps    []ReleaseStep `json:"steps"`
}

// ReleaseStep is a step of a release and how it went.
type ReleaseStep struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Final says whether a release has ended, one way or the other.
func (r AppRelease) Final() bool { return r.Status == "succeeded" || r.Status == "failed" }

func (r AppRelease) tidy() AppRelease {
	if r.Steps == nil {
		r.Steps = []ReleaseStep{}
	}
	return r
}

// ManagedView is an app with its latest releases, newest first.
type ManagedView struct {
	App      ManagedApp   `json:"app"`
	Releases []AppRelease `json:"releases"`
}

func appPath(id string) string { return "/api/desktop/apps/" + url.PathEscape(id) }

// publishing makes one call about publishing; a 404 is the Portal's own
// meaning of it: no publishing at all, or no such app of the member's.
func (m *Manager) publishing(ctx context.Context, method, path string, body, out any, app bool) error {
	_, err := m.send(ctx, method, path, body, out)
	if errors.Is(err, ErrNoSupport) {
		if app {
			return ErrAppGone
		}
		return ErrNoPublishing
	}
	return err
}

// PublishInfo asks the Portal where apps go and who reads them.
func (m *Manager) PublishInfo(ctx context.Context) (PublishInfo, error) {
	var answer struct {
		GitHubHost     string   `json:"github_host"`
		ServiceAccount string   `json:"service_account"`
		Owner          string   `json:"owner"`
		Visibilities   []string `json:"visibilities"`
	}
	if err := m.publishing(ctx, http.MethodGet, "/api/desktop/apps/publishing", nil, &answer, false); err != nil {
		return PublishInfo{}, err
	}
	if answer.Visibilities == nil {
		answer.Visibilities = []string{}
	}
	return PublishInfo{GitHubHost: answer.GitHubHost, ServiceAccount: answer.ServiceAccount, Owner: answer.Owner, Visibilities: answer.Visibilities}, nil
}

// PublishApp registers a directory of a repository as the member's Spark
// app, or finds the one it is already, and starts its deployment.
func (m *Manager) PublishApp(ctx context.Context, repoURL, ref, visibility string) (ManagedApp, AppRelease, error) {
	var answer struct {
		App     managedAnswer `json:"app"`
		Release AppRelease    `json:"release"`
	}
	body := map[string]string{"repo_url": repoURL, "ref": ref, "entry_dir": "", "visibility": visibility}
	if err := m.publishing(ctx, http.MethodPost, "/api/desktop/apps", body, &answer, false); err != nil {
		return ManagedApp{}, AppRelease{}, err
	}
	return answer.App.app(), answer.Release.tidy(), nil
}

// MyApps lists the member's own Spark apps, deployed or not, newest first.
func (m *Manager) MyApps(ctx context.Context) ([]ManagedApp, error) {
	var answer struct {
		Apps []managedAnswer `json:"apps"`
	}
	if err := m.publishing(ctx, http.MethodGet, "/api/desktop/apps/mine", nil, &answer, false); err != nil {
		return nil, err
	}
	out := []ManagedApp{}
	for _, a := range answer.Apps {
		out = append(out, a.app())
	}
	return out, nil
}

// ManageApp reads one of the member's apps with its latest releases.
func (m *Manager) ManageApp(ctx context.Context, id string) (ManagedView, error) {
	var answer struct {
		App      managedAnswer `json:"app"`
		Releases []AppRelease  `json:"releases"`
	}
	if err := m.publishing(ctx, http.MethodGet, appPath(id)+"/manage", nil, &answer, true); err != nil {
		return ManagedView{}, err
	}
	view := ManagedView{App: answer.App.app(), Releases: []AppRelease{}}
	for _, r := range answer.Releases {
		view.Releases = append(view.Releases, r.tidy())
	}
	return view, nil
}

// SetAppVisibility changes who may open the app.
func (m *Manager) SetAppVisibility(ctx context.Context, id, visibility string) (ManagedApp, error) {
	var answer struct {
		App managedAnswer `json:"app"`
	}
	if err := m.publishing(ctx, http.MethodPatch, appPath(id), map[string]string{"visibility": visibility}, &answer, true); err != nil {
		return ManagedApp{}, err
	}
	return answer.App.app(), nil
}

// DeployApp deploys what was pushed last to the branch the app follows.
func (m *Manager) DeployApp(ctx context.Context, id string) (AppRelease, error) {
	var answer struct {
		Release AppRelease `json:"release"`
	}
	if err := m.publishing(ctx, http.MethodPost, appPath(id)+"/deploy", nil, &answer, true); err != nil {
		return AppRelease{}, err
	}
	return answer.Release.tidy(), nil
}

// RollBackApp returns the app to the release before the current one.
func (m *Manager) RollBackApp(ctx context.Context, id string) (AppRelease, error) {
	var answer struct {
		Release AppRelease `json:"release"`
	}
	if err := m.publishing(ctx, http.MethodPost, appPath(id)+"/rollback", nil, &answer, true); err != nil {
		return AppRelease{}, err
	}
	return answer.Release.tidy(), nil
}

// ReleaseOf reads a release as it goes, with the app as it is meanwhile.
func (m *Manager) ReleaseOf(ctx context.Context, id, release string) (ManagedApp, AppRelease, error) {
	var answer struct {
		App     managedAnswer `json:"app"`
		Release AppRelease    `json:"release"`
	}
	if err := m.publishing(ctx, http.MethodGet, appPath(id)+"/releases/"+url.PathEscape(release), nil, &answer, true); err != nil {
		return ManagedApp{}, AppRelease{}, err
	}
	return answer.App.app(), answer.Release.tidy(), nil
}

// DeleteApp deletes the app on the Portal; its repository stays.
func (m *Manager) DeleteApp(ctx context.Context, id string) error {
	return m.publishing(ctx, http.MethodDelete, appPath(id), nil, nil, true)
}
