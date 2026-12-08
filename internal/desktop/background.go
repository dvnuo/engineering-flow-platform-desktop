package desktop

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/nativewin"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/platform"
)

// Spark in the background: closing the window on Windows hides it and leaves
// an icon in the notification area, and Spark goes on: replies being written,
// scheduled conversations, apps, terminals and the browser. The icon opens it
// again, and its menu quits it; starting Spark again opens it too. On a Mac
// the red button hides Spark (Wails' HideWindowOnClose, run.go), the Dock
// icon brings it back and Quit in the Dock icon's menu ends it.
//
// While the window is in the notification area the member hears through the
// system's notifications of a reply that is ready and of an assistant that
// waits for them; a click on one opens the conversation.

// awayState follows what the member hears of while the window is hidden.
type awayState struct {
	mu     sync.Mutex
	busy   map[string]bool   // the conversations whose turn goes on, by agent and session
	titles map[string]string // their names as the sandbox last gave them, by agent and session
	// tell decides what the member is told and sends it; nil for tellAway
	// (tests put their own). Called on the way to the page: it must not wait.
	tell func(agent, session, body string)
}

// beforeClose is asked before Spark ends from its window (Windows only): the
// page's close button, Alt+F4, the taskbar. It hides the window instead,
// unless Spark is being ended on purpose.
func (a *App) beforeClose(context.Context) (prevent bool) {
	if a.quitting.Load() {
		return false
	}
	go a.toBackground() // not on the window's own thread, which is in the middle of this
	return true
}

// startInBackground goes on from a start at sign-in (Windows): the window was
// never shown, and Spark waits in the notification area, with no notice.
func (a *App) startInBackground() {
	a.toldBackground.Store(true) // the member started nothing: no notice of going on
	a.toBackground()
}

func (a *App) toBackground() {
	w := a.words()
	// Hidden first, the icon last: a click on the icon comes after both, and
	// the window it shows is not hidden again behind it.
	a.inTray.Store(true)
	if a.ctx != nil {
		runtime.WindowHide(a.ctx)
	}
	if !nativewin.ShowTray(nativewin.TrayWords{Tip: w.trayTip, Open: w.trayOpen, Quit: w.trayQuit}, a.showWindow, a.quitNow) {
		// With no icon to open it from, Spark ends rather than run unseen.
		a.quitNow()
		return
	}
	if !a.toldBackground.Swap(true) {
		a.notify(w.backgroundTitle, w.backgroundBody, "", "")
	}
}

// showWindow brings the window back, from the icon, a notification, or
// Spark started again.
func (a *App) showWindow() {
	a.inTray.Store(false)
	nativewin.HideTray()
	if a.ctx != nil {
		if platform.IsMac(platform.Name()) {
			runtime.Show(a.ctx) // the red button hid the whole app
		}
		runtime.WindowUnminimise(a.ctx)
		runtime.WindowShow(a.ctx)
	}
}

// quitNow ends Spark for good.
func (a *App) quitNow() {
	a.quitting.Store(true)
	a.inTray.Store(false)
	nativewin.HideTray()
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// heard follows the conversations' events on their way to the page (emit),
// and while the window is in the notification area tells the member of a turn
// that ended and of an assistant that asks them something.
func (a *App) heard(event string, payload any) {
	tell := a.away.tell
	if tell == nil {
		tell = a.tellAway
	}
	switch p := payload.(type) {
	case chat.SessionUpdate:
		if event != chat.EvSession || p.Session.ParentID != "" {
			return // a subagent's is never told of on its own
		}
		key := p.Agent + "\x00" + p.Session.ID
		a.away.mu.Lock()
		if a.away.titles == nil {
			a.away.titles = map[string]string{}
		}
		if p.Removed || p.Session.Title == "" {
			delete(a.away.titles, key)
		} else {
			a.away.titles[key] = p.Session.Title
		}
		a.away.mu.Unlock()
	case chat.SessionStatus:
		if event != chat.EvStatus {
			return
		}
		key := p.Agent + "\x00" + p.SessionID
		a.away.mu.Lock()
		was := a.away.busy[key]
		if p.Busy {
			if a.away.busy == nil {
				a.away.busy = map[string]bool{}
			}
			a.away.busy[key] = true
		} else {
			delete(a.away.busy, key)
		}
		a.away.mu.Unlock()
		if was && !p.Busy && a.inTray.Load() {
			tell(p.Agent, p.SessionID, a.words().runDone)
		}
	case chat.PermissionRequest:
		if event == chat.EvPermission && a.inTray.Load() {
			tell(p.Agent, p.SessionID, a.words().runWaiting)
		}
	case chat.QuestionAsked:
		if event == chat.EvQuestion && a.inTray.Load() {
			tell(p.Agent, p.SessionID, a.words().runWaiting)
		}
	}
}

// tellAway sends a notification of a conversation, when awayTitle allows one.
// It decides at once, on the way to the page: a scheduled run that follows the
// conversation has not yet seen its turn end, and still counts as following
// it. The notification itself goes out on a goroutine of its own.
func (a *App) tellAway(agent, session, body string) {
	if title, ok := a.awayTitle(agent, session); ok {
		go a.notify(title, body, agent, session)
	}
}

// awayTitle is the name of the conversation, for its notification: as its
// latest update gave it, else as the copy of the list on this computer has it,
// else the assistant's. Not ok for one shown in a window of its own,
// which is there to be seen, nor for one a scheduled run follows, which tells
// of itself (schedules.go).
func (a *App) awayTitle(agent, session string) (string, bool) {
	if b := a.bridge.Load(); b != nil {
		for _, t := range b.List().Open {
			if t.Agent == agent && t.Session == session {
				return "", false
			}
		}
	}
	st := a.data()
	for _, s := range st.Schedules() {
		if s.Agent == agent && s.Busy() && s.Runs[0].Session == session {
			return "", false
		}
	}
	a.away.mu.Lock()
	title := a.away.titles[agent+"\x00"+session]
	a.away.mu.Unlock()
	if title != "" {
		return title, true
	}
	var list []opencode.Session
	st.LoadCache(agent, "sessions", &list)
	for _, s := range list {
		if s.ID == session && s.Title != "" {
			return s.Title, true
		}
	}
	return agent, true
}

// notify shows a system notification and flashes the taskbar button. agent
// and session name the conversation a click on it opens; empty for none.
func (a *App) notify(title, body, agent, session string) {
	if a.ctx == nil {
		return
	}
	smokeNoticed(title, body)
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
