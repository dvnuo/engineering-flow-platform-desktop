package desktop

import (
	"context"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/nativewin"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/schedule"
)

// Spark in the background: while a scheduled conversation is on, closing the
// window on Windows hides it and leaves an icon in the notification area,
// from which it is opened again or ended. Starting Spark again opens it too.
// A Mac quits as before: Wails takes its window's close button and Cmd+Q the
// same way, and a Mac app that went on after Cmd+Q would not be ended at all.
//
// The member hears of runs through the system's notifications; a click on
// one opens the run's conversation.

// keepsRunning says a schedule needs Spark: one is on with a time to come, or
// a run goes on.
func (a *App) keepsRunning() bool {
	now := time.Now()
	for _, s := range a.data().Schedules() {
		if s.Busy() || !schedule.Upcoming(s, now).IsZero() {
			return true
		}
	}
	return false
}

// beforeClose is asked before Spark ends from its window (Windows only): the
// page's close button, Alt+F4, the taskbar. It hides the window instead while
// a schedule needs Spark, unless Spark is being ended on purpose.
func (a *App) beforeClose(context.Context) (prevent bool) {
	if a.quitting.Load() || !a.keepsRunning() {
		return false
	}
	go a.toBackground() // not on the window's own thread, which is in the middle of this
	return true
}

// startInBackground goes on from a start at sign-in (Windows): the window was
// never shown, and Spark waits in the notification area while a schedule
// needs it, with no notice; with none, it ends.
func (a *App) startInBackground() {
	if !a.keepsRunning() {
		a.quitNow()
		return
	}
	a.toldBackground.Store(true) // the member started nothing: no notice of going on
	a.toBackground()
}

func (a *App) toBackground() {
	w := a.words()
	if !nativewin.ShowTray(nativewin.TrayWords{Tip: w.trayTip, Open: w.trayOpen, Quit: w.trayQuit}, a.showWindow, a.quitNow) {
		// With no icon to open it from, Spark ends rather than run unseen.
		a.quitNow()
		return
	}
	if a.ctx != nil {
		runtime.WindowHide(a.ctx)
	}
	if !a.toldBackground.Swap(true) {
		a.notify(w.backgroundTitle, w.backgroundBody, "", "")
	}
}

// showWindow brings the window back, from the icon, a notification, or
// Spark started again.
func (a *App) showWindow() {
	nativewin.HideTray()
	if a.ctx != nil {
		runtime.WindowUnminimise(a.ctx)
		runtime.WindowShow(a.ctx)
	}
}

// quitNow ends Spark for good, whatever its schedules.
func (a *App) quitNow() {
	a.quitting.Store(true)
	nativewin.HideTray()
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// notify shows a system notification and flashes the taskbar button. agent
// and session name the conversation a click on it opens; empty for none.
func (a *App) notify(title, body, agent, session string) {
	if a.ctx == nil {
		return
	}
	a.notifyOnce.Do(func() {
		if err := runtime.InitializeNotifications(a.ctx); err != nil {
			return
		}
		if platform.IsMac(platform.Name()) {
			if ok, err := runtime.RequestNotificationAuthorization(a.ctx); err != nil || !ok {
				return
			}
		}
		runtime.OnNotificationResponse(a.ctx, func(res runtime.NotificationResult) {
			if res.Error != nil {
				return
			}
			a.showWindow()
			agent, _ := res.Response.UserInfo["agent"].(string)
			session, _ := res.Response.UserInfo["session"].(string)
			if agent != "" && session != "" {
				a.emit(evScheduleOpen, map[string]string{"agent": agent, "session": session})
			}
		})
		a.notifyReady = true
	})
	if a.notifyReady {
		data := map[string]any{}
		if agent != "" && session != "" {
			data["agent"], data["session"] = agent, session
		}
		_ = runtime.SendNotification(a.ctx, runtime.NotificationOptions{ID: newScheduleID(), Title: title, Body: body, Data: data})
	}
	nativewin.Attention()
}
