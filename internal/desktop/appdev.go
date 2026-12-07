package desktop

// An app being made is tried beside the conversation of the assistant that
// makes it, by the member and by the assistant with `efp app`
// (internal/appdev): what the assistant asks goes to this page, which holds
// the app's frame.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/appdev"
	"engineering-flow-platform-spark/internal/apppublish"
	"engineering-flow-platform-spark/internal/apps"
)

// evAppDev carries what the assistant asks of the app it tries to Spark's page.
const evAppDev = "appdev:command"

// appDev is what Spark keeps of the apps tried beside a conversation.
func (a *App) appDev() *appdev.Trial {
	a.trialOnce.Do(func() {
		a.trial = &appdev.Trial{
			Send: func(ask appdev.Ask) error {
				if a.ctx == nil {
					return errors.New("Spark's window is not open")
				}
				// The main window alone: it holds the app's frame.
				runtime.EventsEmit(a.ctx, evAppDev, ask)
				return nil
			},
			Making: func(agent string) []string {
				var folders []string
				if list, err := a.drafts().List(); err == nil {
					for _, d := range list {
						if d.Agent == agent {
							folders = append(folders, d.Folder)
						}
					}
				}
				return folders
			},
		}
	})
	return a.trial
}

// AppTry opens an app being made in an assistant's project, beside that
// assistant's conversation: as AppOpenFolder does, but only for a folder in
// the assistant's project, with Spark's helper in its pages, and its files
// read so that no link leads out of the folder (what a tried app shows goes
// back to the assistant).
func (a *App) AppTry(agent, folder string) (AppOpening, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return AppOpening{}, fmt.Errorf("no assistant named %q", agent)
	}
	folder = filepath.Clean(folder)
	if err := apppublish.Within(info.Workspace, folder); err != nil {
		return AppOpening{}, err
	}
	h, err := a.appsHost()
	if err != nil {
		return AppOpening{}, err
	}
	opened, err := a.openLocal(h, folder, apps.FolderFS(folder), true)
	if err == nil {
		a.appDev().Tried(agent, folder)
	}
	return opened, err
}

// AppFolderStamp says which version of an app's folder is on disk: it changes
// when a file in it is written, added or removed, and the page then loads the
// app again.
func (a *App) AppFolderStamp(folder string) (string, error) {
	return appdev.FolderStamp(folder)
}

// AppDevAnswer is the page's answer to what efp app asked of it: what came of
// it as JSON, or why it could not be done.
func (a *App) AppDevAnswer(id, result, problem string) {
	a.appDev().Answer(id, result, problem)
}

// AppTrialPicture takes a picture of the app tried beside the conversation of
// agent, with the member's marks on it, and puts it in the project's uploads
// folder for a message to that assistant.
func (a *App) AppTrialPicture(agent string, box appdev.Box) (Attachment, error) {
	data, _, err := appdev.Picture(box)
	if err != nil {
		return Attachment{}, err
	}
	return a.AttachData(agent, "app-marks.png", base64.StdEncoding.EncodeToString(data))
}
