package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-desktop/internal/hosttools"
	"engineering-flow-platform-desktop/internal/selfupdate"
)

// UpdateKey is the public half of the key this build takes its own releases
// from, as `go run ./tools/release keygen` printed it. The pipeline sets it:
//
//	-ldflags "-X main.UpdateKey=..."
//
// A build without one installs nothing by itself: it tells its member that a
// newer build is on the Portal, and they fetch it.
var UpdateKey = ""

// evUpdate carries a selfupdate.State to the UI.
const evUpdate = "update:state"

// updater keeps the app itself current. It asks the Portal the member named,
// or the build's own, whether or not anyone is signed in there, and also in
// the demo mode: which build of the app runs is not part of the demonstration.
func (a *App) updater() *selfupdate.Updater {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.update != nil {
		return a.update
	}
	program, err := os.Executable()
	if err == nil {
		// The file itself, not a link to it: the link would be what is replaced.
		if real, err := filepath.EvalSymlinks(program); err == nil {
			program = real
		}
	}
	a.update = &selfupdate.Updater{
		Version: Version,
		Key:     UpdateKey,
		Program: program,
		Portal:  a.portalAddress,
		HTTP:    portalClient(),
		Emit:    func(st selfupdate.State) { a.emit(evUpdate, st) },
		Quit: func() {
			if a.ctx != nil {
				runtime.Quit(a.ctx)
			}
		},
	}
	return a.update
}

// watchUpdates looks for a newer build once the window is up, and every hour
// after that.
func (a *App) watchUpdates(ctx context.Context) {
	u := a.updater()
	go u.Tidy() // what the update that started this build left behind
	wait := 10 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		_, _ = u.Check(ctx)
		wait = time.Hour
	}
}

func (a *App) checkForUpdate() (selfupdate.State, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.updater().Check(ctx)
}

// noteOutdated looks for the build to update to as soon as the Portal has
// refused this one for being too old, once for each Portal.
func (a *App) noteOutdated(st hosttools.Status) {
	if !st.Outdated {
		return
	}
	a.mu.Lock()
	seen := a.tooOldFor == st.Portal
	a.tooOldFor = st.Portal
	a.mu.Unlock()
	if !seen {
		go a.checkForUpdate()
	}
}

// UpdateState reports this build's version and whether a newer one is on offer.
func (a *App) UpdateState() selfupdate.State { return a.updater().State() }

// CheckForUpdate asks the Portal now.
func (a *App) CheckForUpdate() (selfupdate.State, error) { return a.checkForUpdate() }

// InstallUpdate downloads the newer build, puts it in this one's place and
// restarts the app. It returns when the app is about to close, or with the
// reason nothing changed.
func (a *App) InstallUpdate() (selfupdate.State, error) {
	u := a.updater()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	err := u.Install(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New("the download took too long and was given up")
	}
	return u.State(), err
}
