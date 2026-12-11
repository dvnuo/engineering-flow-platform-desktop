package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"engineering-flow-platform-spark/docs"
	exampleapps "engineering-flow-platform-spark/examples/apps"
	"engineering-flow-platform-spark/internal/apppublish"
	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/portalapi"
)

// Making and publishing Spark apps in Spark, with no visit to the Portal's
// pages (the Portal's DESKTOP_CONTRACT.md, section 11.3). A new app is a
// folder of an assistant's project, which the assistant writes. Publishing it
// sends the folder to a private repository of the member's, made with their
// GitHub connector, invites the account the Portal reads apps with, and asks
// the Portal to deploy it; then it is managed here too: who may open it, its
// versions, a rollback, its removal.

// appsGuide is docs/APPS.md, put in a new app's folder for the assistant.
var appsGuide = docs.AppsGuide

// evPublish carries a PublishStep to the UI while an app is published.
const evPublish = "apps:publish"

// releasePoll is how often a deployment under way is looked at.
var releasePoll = 1500 * time.Millisecond

// drafts are the apps being made with this toolbox's data: the demo keeps its own.
func (a *App) drafts() *apppublish.Drafts {
	return apppublish.OpenDrafts(filepath.Join(a.toolbox().DataDir, "apps", "drafts.json"))
}

// AppDraft is an app being made on this computer, as the Apps view shows it.
type AppDraft struct {
	ID          string `json:"id"`
	Agent       string `json:"agent"`
	Folder      string `json:"folder"` // on this computer
	Path        string `json:"path"`   // in the assistant's sandbox: /workspace/apps/...
	Name        string `json:"name"`   // what its efp-app.json says now
	Description string `json:"description"`
	Problem     string `json:"problem"` // why it does not open as it is; "" when it does
	Missing     bool   `json:"missing"` // its folder is gone
	Repo        string `json:"repo"`    // owner/name, once published
	AppID       string `json:"appId"`   // its app on the Portal, once published
	Created     int64  `json:"created"` // Unix milliseconds
	Published   int64  `json:"published"`
}

func (a *App) draftView(d apppublish.Draft) AppDraft {
	view := AppDraft{
		ID: d.ID, Agent: d.Agent, Folder: d.Folder, Name: d.Name, Repo: d.Repo, AppID: d.AppID,
		Created: d.Created.UnixMilli(),
	}
	if !d.Published.IsZero() {
		view.Published = d.Published.UnixMilli()
	}
	if agent, ok := a.data().Agent(d.Agent); ok {
		view.Path = apppublish.SandboxPath(agent.Workspace, d.Folder)
	}
	if !exists(d.Folder) {
		view.Missing, view.Problem = true, "its folder is gone"
		return view
	}
	// The manifest only: the whole folder is read when it is published.
	manifest, err := a.draftManifest(d)
	if err != nil {
		view.Problem = err.Error()
		return view
	}
	view.Name, view.Description = manifest.Name, manifest.Description
	return view
}

// draftManifest reads the manifest of an app being made, once its folder is
// known to be in its assistant's project with no link on the way: the sandbox
// writes the project, and Spark reads it on this computer.
func (a *App) draftManifest(d apppublish.Draft) (apps.Manifest, error) {
	agent, ok := a.data().Agent(d.Agent)
	if !ok {
		return apps.Manifest{}, fmt.Errorf("the assistant %s this app was made with is gone", d.Agent)
	}
	if err := apppublish.Within(agent.Workspace, d.Folder); err != nil {
		return apps.Manifest{}, err
	}
	return apps.ReadManifest(os.DirFS(d.Folder))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// AppDrafts lists the apps being made on this computer, newest first.
func (a *App) AppDrafts() ([]AppDraft, error) {
	list, err := a.drafts().List()
	if err != nil {
		return nil, err
	}
	out := []AppDraft{}
	for _, d := range list {
		out = append(out, a.draftView(d))
	}
	return out, nil
}

// AppNew makes a new app in the project of an assistant, which then writes
// it: a folder of its own under apps/, with a page that opens already, and
// Spark's guide to writing an app in the project's .spark folder.
func (a *App) AppNew(agent, name, description string) (AppDraft, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return AppDraft{}, fmt.Errorf("no assistant named %q", agent)
	}
	folder, err := apppublish.Make(info.Workspace, name, description, apppublish.Guide{Text: appsGuide, Example: exampleapps.Hello()})
	if err != nil {
		return AppDraft{}, err
	}
	d, err := a.drafts().Add(apppublish.Draft{Agent: agent, Folder: folder, Name: strings.TrimSpace(name)})
	if err != nil {
		return AppDraft{}, err
	}
	return a.draftView(d), nil
}

// AppDraftForget takes an app off the list of those being made. Its folder,
// its repository and its app on the Portal stay.
func (a *App) AppDraftForget(id string) error { return a.drafts().Remove(id) }

// PublishReady is whether an app can be published from here, and where it goes.
type PublishReady struct {
	Ready          bool     `json:"ready"`
	Problem        string   `json:"problem"` // why not; "" when it can
	GitHubHost     string   `json:"githubHost"`
	Account        string   `json:"account"`        // the member's account there, which owns the repositories
	ServiceAccount string   `json:"serviceAccount"` // invited to read them
	Visibilities   []string `json:"visibilities"`
}

// publisher is everything a publication needs: the Portal's side, and the
// member's GitHub with the account they are there.
type publisher struct {
	tools   *hosttools.Manager
	info    portalapi.PublishInfo
	github  *apppublish.GitHub
	account string
}

func (a *App) publisher(ctx context.Context) (publisher, error) {
	m := a.toolbox()
	host, token, err := m.GitHubAccount()
	if err != nil {
		return publisher{}, err
	}
	info, err := m.Portal().PublishInfo(ctx)
	if err != nil {
		return publisher{}, err
	}
	if !strings.EqualFold(host, info.GitHubHost) {
		return publisher{}, fmt.Errorf("your GitHub connector is set up for %s, but the EFP Portal reads apps from %s. Set the connector up for %s on the EFP Portal", host, info.GitHubHost, info.GitHubHost)
	}
	if info.ServiceAccount == "" {
		return publisher{}, errors.New("the EFP Portal does not say which account reads app repositories, so it could not read this one. An administrator can check the Portal's apps settings")
	}
	// GitHub is the GitHub connector's: it is reached the way the connector's gh would be.
	g := &apppublish.GitHub{Host: host, Token: token, API: a.githubAPI(host), HTTP: connectorClient(m)}
	account, err := g.Login(ctx)
	if err != nil {
		return publisher{}, err
	}
	return publisher{tools: m, info: info, github: g, account: account}, nil
}

// githubAPI is the REST API of the member's GitHub; the demo's is a stand-in.
func (a *App) githubAPI(host string) string {
	if a.main.Settings().Demo {
		a.toolbox() // starts the demo's Portal, and with it its GitHub
		return a.demoGitHubAPI
	}
	return apppublish.APIOf(host)
}

// AppPublishReady says whether an app can be published now, and where it would go.
func (a *App) AppPublishReady() PublishReady {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := a.publisher(ctx)
	if err != nil {
		return PublishReady{Problem: err.Error(), Visibilities: []string{}}
	}
	return PublishReady{
		Ready: true, GitHubHost: p.info.GitHubHost, Account: p.account, ServiceAccount: p.info.ServiceAccount,
		Visibilities: p.info.Visibilities,
	}
}

// PublishStep is how one step of a publication goes, for the UI.
type PublishStep struct {
	Draft string `json:"draft"`
	Step  string `json:"step"`  // check, repository, push, invite, register, deploy
	State string `json:"state"` // running, done, failed
	Note  string `json:"note"`
}

// Published is what a publication ended with.
type Published struct {
	App     portalapi.ManagedApp `json:"app"`
	Release portalapi.AppRelease `json:"release"`
}

func (a *App) beginPublish(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.publishing == nil {
		a.publishing = map[string]bool{}
	}
	if a.publishing[id] {
		return false
	}
	a.publishing[id] = true
	return true
}

func (a *App) endPublish(id string) {
	a.mu.Lock()
	delete(a.publishing, id)
	a.mu.Unlock()
}

// AppPublish publishes an app being made: its folder goes to its repository
// (made the first time, private, under the member's own account), the
// Portal's account is invited to read it, and the Portal deploys what was
// sent. visibility (private, public for the member's group, platform for
// every member) counts the first time only; after that, AppSetVisibility.
// Each step is told as it goes (apps:publish).
func (a *App) AppPublish(id, visibility string) (Published, error) {
	if !a.beginPublish(id) {
		return Published{}, errors.New("this app is being published already")
	}
	defer a.endPublish(id)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	drafts := a.drafts()
	draft, err := drafts.Get(id)
	if err != nil {
		return Published{}, err
	}
	tell := func(step, state, note string) {
		a.emit(evPublish, PublishStep{Draft: id, Step: step, State: state, Note: note})
	}
	run := func(step string, do func() (string, error)) error {
		tell(step, "running", "")
		note, err := do()
		if err != nil {
			tell(step, "failed", err.Error())
			return err
		}
		tell(step, "done", note)
		return nil
	}
	save := func(change func(*apppublish.Draft)) {
		_ = drafts.Update(id, change, nil)
		change(&draft)
	}

	var (
		p        publisher
		manifest apps.Manifest
		files    []apppublish.File
	)
	if err := run("check", func() (string, error) {
		if !exists(draft.Folder) {
			return "", fmt.Errorf("the app's folder %s is gone", draft.Folder)
		}
		if _, err := a.draftManifest(draft); err != nil {
			return "", err
		}
		var err error
		if manifest, files, err = apppublish.ReadFolder(draft.Folder); err != nil {
			return "", err
		}
		if p, err = a.publisher(ctx); err != nil {
			return "", err
		}
		// The Portal registers it only for a member its manifest names.
		if files, err = apppublish.WithOwner(files, p.info.Owner); err != nil {
			return "", err
		}
		if draft.Repo != "" && !strings.EqualFold(draft.Host, p.github.Host) {
			return "", fmt.Errorf("this app was published to %s before, and your GitHub connector is set up for %s now", draft.Host, p.github.Host)
		}
		return fmt.Sprintf("%d files", len(files)), nil
	}); err != nil {
		return Published{}, err
	}

	owner, name := p.account, apppublish.RepoName(draft.Folder)
	if draft.Repo != "" {
		owner, name, _ = strings.Cut(draft.Repo, "/")
	}
	branch := "main"
	if err := run("repository", func() (string, error) {
		repo, found, err := p.github.Repository(ctx, owner, name)
		if err == nil && found && draft.Repo == "" {
			// A repository Spark did not make for this app is never written
			// to: the next free name is the app's.
			base := name
			for n := 2; found && err == nil; n++ {
				if n > 50 {
					return "", fmt.Errorf("you have repositories %s to %s-50 already; rename the app's folder", base, base)
				}
				name = fmt.Sprintf("%s-%d", base, n)
				repo, found, err = p.github.Repository(ctx, owner, name)
			}
		}
		switch {
		case err != nil:
			return "", err
		case !found && !strings.EqualFold(owner, p.account):
			return "", fmt.Errorf("the repository %s/%s this app was published to is gone, and it was not yours to make again", owner, name)
		case !found:
			if repo, err = p.github.CreateRepository(ctx, name, manifest.Description); err != nil {
				return "", err
			}
		}
		if repo.DefaultBranch != "" {
			branch = repo.DefaultBranch
		}
		full := owner + "/" + name
		save(func(d *apppublish.Draft) { d.Repo, d.Host = full, p.github.Host })
		return full, nil
	}); err != nil {
		return Published{}, err
	}

	if err := run("push", func() (string, error) {
		pushed, err := p.github.Push(ctx, owner, name, branch, files, "Publish "+manifest.Name+" from Spark")
		if err != nil {
			return "", err
		}
		save(func(d *apppublish.Draft) { d.Commit = pushed.Commit })
		if !pushed.Changed {
			return "unchanged", nil
		}
		return fmt.Sprintf("%d", pushed.Sent), nil
	}); err != nil {
		return Published{}, err
	}

	if err := run("invite", func() (string, error) {
		if strings.EqualFold(p.account, p.info.ServiceAccount) {
			return p.info.ServiceAccount, nil
		}
		return p.info.ServiceAccount, p.github.Invite(ctx, owner, name, p.info.ServiceAccount)
	}); err != nil {
		return Published{}, err
	}

	var (
		app     portalapi.ManagedApp
		release portalapi.AppRelease
	)
	if err := run("register", func() (string, error) {
		var err error
		address := "https://" + p.github.Host + "/" + owner + "/" + name
		if app, release, err = p.tools.Portal().PublishApp(ctx, address, branch, visibility); err != nil {
			return "", err
		}
		save(func(d *apppublish.Draft) { d.AppID = app.ID })
		return app.ID, nil
	}); err != nil {
		return Published{}, err
	}

	if err := run("deploy", func() (string, error) {
		var err error
		release, err = a.follow(ctx, p.tools, app.ID, release, func(r portalapi.AppRelease) {
			for _, s := range r.Steps {
				if s.Status == "running" {
					tell("deploy", "running", s.Name)
				}
			}
		})
		if err != nil {
			return "", err
		}
		save(func(d *apppublish.Draft) { d.Published = time.Now().UTC() })
		return short(release.Commit), nil
	}); err != nil {
		return Published{}, err
	}
	if view, err := p.tools.Portal().ManageApp(ctx, app.ID); err == nil {
		app = view.App
	}
	return Published{App: app, Release: release}, nil
}

func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// follow waits for a release to end, telling each look at it to seen.
func (a *App) follow(ctx context.Context, m *hosttools.Manager, app string, r portalapi.AppRelease, seen func(portalapi.AppRelease)) (portalapi.AppRelease, error) {
	deadline := time.Now().Add(10 * time.Minute)
	for !r.Final() {
		if time.Now().After(deadline) {
			return r, errors.New("the deployment is still running on the EFP Portal after ten minutes. Look at it again later, under Manage")
		}
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(releasePoll):
		}
		_, next, err := m.Portal().ReleaseOf(ctx, app, r.ID)
		if err != nil {
			return r, err
		}
		r = next
		if seen != nil {
			seen(r)
		}
	}
	if r.Status == "failed" {
		reason := r.Error
		if reason == "" {
			reason = "it gave no reason"
		}
		return r, fmt.Errorf("the EFP Portal could not deploy it: %s", reason)
	}
	return r, nil
}

// AppMine lists the member's own Spark apps on the Portal, deployed or not.
func (a *App) AppMine() ([]portalapi.ManagedApp, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().MyApps(ctx)
}

// AppManage reads one of the member's apps with its latest versions.
func (a *App) AppManage(id string) (portalapi.ManagedView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().ManageApp(ctx, id)
}

// AppSetVisibility changes who may open one of the member's apps: private,
// public (their group) or platform (every member).
func (a *App) AppSetVisibility(id, visibility string) (portalapi.ManagedApp, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().SetAppVisibility(ctx, id, visibility)
}

// AppDeploy deploys what was pushed last to the app's repository, and waits for it.
func (a *App) AppDeploy(id string) (portalapi.ManagedView, error) {
	return a.release(id, func(ctx context.Context, m *hosttools.Manager) (portalapi.AppRelease, error) {
		return m.Portal().DeployApp(ctx, id)
	})
}

// AppRollBack returns the app to the version before the current one, and waits for it.
func (a *App) AppRollBack(id string) (portalapi.ManagedView, error) {
	return a.release(id, func(ctx context.Context, m *hosttools.Manager) (portalapi.AppRelease, error) {
		return m.Portal().RollBackApp(ctx, id)
	})
}

func (a *App) release(id string, start func(context.Context, *hosttools.Manager) (portalapi.AppRelease, error)) (portalapi.ManagedView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	m := a.toolbox()
	r, err := start(ctx, m)
	if err != nil {
		return portalapi.ManagedView{}, err
	}
	if _, err := a.follow(ctx, m, id, r, nil); err != nil {
		return portalapi.ManagedView{}, err
	}
	return m.Portal().ManageApp(ctx, id)
}

// AppDelete deletes one of the member's apps on the Portal: it stops opening
// everywhere. Its repository stays on GitHub; an app being made here that was
// published as it is published anew the next time.
func (a *App) AppDelete(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := a.toolbox().Portal().DeleteApp(ctx, id); err != nil {
		return err
	}
	drafts := a.drafts()
	list, _ := drafts.List()
	for _, d := range list {
		if d.AppID == id {
			_ = drafts.Update(d.ID, func(d *apppublish.Draft) { d.AppID, d.Published = "", time.Time{} }, nil)
		}
	}
	return nil
}
