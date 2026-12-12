package desktop

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/nativewin"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/store"
)

// Spark in the background: closing the window on Windows asks the member
// whether Spark should go on in the background or end (a choice they can keep,
// and change in Settings: store.Settings.OnClose). In the background the
// window is hidden and an icon waits in the notification area, and Spark goes
// on: replies being written, scheduled conversations, apps, terminals and the
// browser. The icon opens it again, and its menu quits it; starting Spark
// again opens it too. On a Mac the red button hides Spark (Wails'
// HideWindowOnClose, run.go), the Dock icon brings it back and Quit in the
// Dock icon's menu ends it.
//
// While the window is in the notification area the member hears through the
// system's notifications of a reply that is ready and of an assistant that
// waits for them; a click on one opens the conversation. A notification is
// on the screen for a few seconds, and Windows shows none while the member
// presents or has asked not to be disturbed: so the icon carries a dot from
// then on and says what waits, and opening Spark from it shows that
// conversation.

// awayState follows what the member hears of while the window is hidden.
type awayState struct {
	mu     sync.Mutex
	busy   map[string]bool   // the conversations whose turn goes on, by agent and session
	titles map[string]string // their names as the sandbox last gave them, by agent and session
	unseen map[string]bool   // what the member was told of since the window was hidden: each conversation once
	last   notice            // the newest of it: what the icon says, and what opening Spark shows
	// tell decides what the member is told and sends it; nil for tellAway
	// (tests put their own). Called on the way to the page: it must not wait.
	tell func(agent, session, body string)
}

// notice is something the member is told of. agent and session name the
// conversation a click on it opens; empty for none.
type notice struct{ title, body, agent, session string }

// evCloseAsk asks the page what closing the window should do; it answers
// with CloseAsked, then CloseChoice. evCloseDropped takes the question back
// when the page did not show it in time. Only the main window hears them.
const (
	evCloseAsk     = "window:close-ask"
	evCloseDropped = "window:close-dropped"
)

// closeQuestion is the question on closing, one at a time: n numbers each
// time it is put, so that the wait of an earlier one does not act on a later.
type closeQuestion struct {
	mu   sync.Mutex
	n    uint64
	open bool // put and not answered
	seen bool // the page said it shows it
}

// closeAnswer is how long the page has to show that it asks, before Spark
// goes on in the background as if it had not asked: a page that cannot answer
// must not leave a window that does not close.
var closeAnswer = 3 * time.Second

// beforeClose is asked before Spark ends from its window (Windows only): the
// page's close button, Alt+F4, the taskbar. Unless Spark is being ended on
// purpose, it does what the member chose for closing: go on in the
// background, end, or ask them.
func (a *App) beforeClose(context.Context) (prevent bool) {
	if a.quitting.Load() {
		return false
	}
	if a.inTray.Load() {
		go a.closeAs(store.CloseBackground) // closed while hidden: it stays where it is
		return true
	}
	choice := a.main.Settings().OnClose
	if smokeClosing() {
		choice = store.CloseBackground // the smoke runner ends the run this way (smoke.go)
	}
	if choice == store.CloseQuit {
		a.quitting.Store(true)
		return false
	}
	go a.closeAs(choice) // not on the window's own thread, which is in the middle of this
	return true
}

// closeAs does what closing the window came to: Spark goes on in the
// background (store.CloseBackground), ends (store.CloseQuit), or asks
// (store.CloseAsk).
func (a *App) closeAs(choice string) {
	if a.closing != nil {
		a.closing(choice)
		return
	}
	switch choice {
	case store.CloseQuit:
		a.quitNow()
	case store.CloseBackground:
		a.toBackground()
	default:
		a.askClose()
	}
}

// askClose has the page ask the member what closing should do. Closed again
// while it asks, the question is put again: the page may have lost it (a
// reload), and showing it twice is the same as once.
func (a *App) askClose() {
	if a.ctx == nil {
		a.closeAs(store.CloseBackground)
		return
	}
	q := &a.closeQ
	q.mu.Lock()
	q.n++
	n := q.n
	q.open, q.seen = true, false
	q.mu.Unlock()
	// Closed from the taskbar, the window may be minimised: the question is shown.
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	runtime.EventsEmit(a.ctx, evCloseAsk, nil) // not emit: a conversation's own window does not ask
	time.AfterFunc(closeAnswer, func() {
		q.mu.Lock()
		late := q.n == n && q.open && !q.seen
		if late {
			q.open = false
		}
		q.mu.Unlock()
		if late {
			runtime.EventsEmit(a.ctx, evCloseDropped, nil)
			a.closeAs(store.CloseBackground)
		}
	})
}

// CloseAsked is the page saying it shows the question; false when it was
// taken back meanwhile, and the page is not to show it.
func (a *App) CloseAsked() bool {
	q := &a.closeQ
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.open {
		return false
	}
	q.seen = true
	return true
}

// CloseChoice is the member's answer: store.CloseBackground or store.CloseQuit,
// kept for the next time when remember is set; anything else leaves the window
// open. It returns the settings as they are now.
func (a *App) CloseChoice(choice string, remember bool) (Environment, error) {
	q := &a.closeQ
	q.mu.Lock()
	q.open = false
	q.n++ // the wait of the question that was answered does nothing
	q.mu.Unlock()
	if choice != store.CloseBackground && choice != store.CloseQuit {
		return a.Environment(), nil
	}
	if remember {
		// An answer that cannot be kept is not acted on: the window stays,
		// and the page says why.
		s := a.main.Settings()
		s.OnClose = choice
		if err := a.main.SaveSettings(s); err != nil {
			return a.Environment(), err
		}
	}
	env := a.Environment()
	go a.closeAs(choice)
	return env, nil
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
	if !nativewin.ShowTray(nativewin.TrayWords{Tip: w.trayTip, Open: w.trayOpen, Quit: w.trayQuit}, a.openWindow, a.quitNow) {
		// With no icon to open it from, Spark ends rather than run unseen.
		a.quitNow()
		return
	}
	a.markTray() // what was told of as the window went, before there was an icon
	if !a.toldBackground.Swap(true) {
		// Not something that waits for the member: the icon stays unmarked.
		a.toast(notice{title: w.backgroundTitle, body: w.backgroundBody})
	}
}

// openWindow brings the window back as the member asks for it, from the icon
// or by starting Spark again, on what they were last told of while it was
// hidden: the notification may have come and gone unseen.
func (a *App) openWindow() {
	last := a.seen()
	a.showWindow()
	if last.agent != "" && last.session != "" {
		a.emit(evScheduleOpen, map[string]string{"agent": last.agent, "session": last.session})
	}
}

// showWindow brings the window back as it is, for a notification's click,
// which opens its own conversation.
func (a *App) showWindow() {
	a.inTray.Store(false)
	a.seen() // after the line above: what is told of from here on is not kept as unseen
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
// that ended and of an assistant that asks them something. An assistant that
// connected has its main conversation renamed if need be.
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
		if event == chat.EvPermission && a.inTray.Load() && !a.refusedIn(p.Agent, p.SessionID) {
			tell(p.Agent, p.SessionID, a.words().runWaiting)
		}
	case chat.QuestionAsked:
		if event == chat.EvQuestion && a.inTray.Load() && !a.refusedIn(p.Agent, p.SessionID) {
			tell(p.Agent, p.SessionID, a.words().runWaiting)
		}
	case chat.AgentStatus:
		// The main assistant may have been renamed while it was not
		// connected (titles.go).
		if event == chat.EvAgent && p.State == chat.StateReady {
			a.retitleOnConnect(p.Name)
			a.startedAgain(p.Name)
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
// of itself (schedules.go): until the next turn there has begun at another
// word, which the run no longer follows (turnPassed).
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
		if s.Agent != agent {
			continue
		}
		for _, run := range s.Runs {
			if !run.Over() && run.Session == session && !a.turnPassed(agent, session, run.ID) {
				return "", false
			}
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
	return a.shownNameOf(agent), true
}

// notify tells the member of something that waits for them: a system
// notification and the taskbar button's flash, and while the window is
// hidden, the icon's mark. agent and session name the conversation a click
// opens; empty for none.
func (a *App) notify(title, body, agent, session string) {
	if a.ctx == nil {
		return
	}
	n := notice{title: title, body: body, agent: agent, session: session}
	a.toast(n)
	a.keep(n)
	nativewin.Attention()
}

// keep counts what the member was told of as unseen while the window is
// hidden, and has the icon say so.
func (a *App) keep(n notice) {
	if !a.inTray.Load() {
		return
	}
	a.away.mu.Lock()
	if a.away.unseen == nil {
		a.away.unseen = map[string]bool{}
	}
	// A conversation told of twice waits once; what names none counts by itself.
	key := n.agent + "\x00" + n.session
	if n.session == "" {
		key = fmt.Sprintf("\x00%d", len(a.away.unseen))
	}
	a.away.unseen[key] = true
	a.away.last = n
	a.away.mu.Unlock()
	// The window may have come back meanwhile: then nothing is unseen.
	if !a.inTray.Load() {
		a.seen()
	}
	a.markTray()
}

// seen forgets what the member was told of while the window was hidden, and
// says the newest of it: they have the window now.
func (a *App) seen() notice {
	a.away.mu.Lock()
	last := a.away.last
	a.away.unseen, a.away.last = nil, notice{}
	a.away.mu.Unlock()
	return last
}

// markTray has the icon say what waits for the member: the newest thing they
// were told of since the window was hidden, and how many there are.
func (a *App) markTray() {
	a.away.mu.Lock()
	count, last := len(a.away.unseen), a.away.last
	a.away.mu.Unlock()
	nativewin.MarkTray(trayMark(count, last))
}

// trayMark is what the icon says of count things the member was told of, the
// newest being last, a line each as a notification has them; "" for none.
func trayMark(count int, last notice) string {
	switch {
	case count <= 0:
		return ""
	case count == 1:
		return "Spark\n" + last.title + "\n" + last.body
	}
	return fmt.Sprintf("Spark (%d)\n%s\n%s", count, last.title, last.body)
}

// toast shows a system notification, when the system takes one.
func (a *App) toast(n notice) {
	if a.ctx == nil {
		return
	}
	smokeNoticed(n.title, n.body)
	if !a.notifications() {
		return
	}
	data := map[string]any{}
	if n.agent != "" && n.session != "" {
		data["agent"], data["session"] = n.agent, n.session
	}
	_ = runtime.SendNotification(a.ctx, runtime.NotificationOptions{ID: newScheduleID(), Title: n.title, Body: n.body, Data: data})
}

// notifications sets the system's notifications up, once, and says whether
// they can be sent. What failed is tried again with the next notification,
// not given up for as long as Spark runs; on a Mac, which asks the member,
// a refusal is final, and so is a request that failed: it is not made over
// and over.
func (a *App) notifications() bool {
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	if a.notifyReady || a.notifyRefused {
		return a.notifyReady
	}
	nativewin.NameNotifications("Spark")
	var err error
	// On a thread COM is set up on: Wails registers what answers a click
	// there, which fails on a thread that is in no apartment (nativewin).
	nativewin.InApartment(func() { err = runtime.InitializeNotifications(a.ctx) })
	if err != nil {
		return false
	}
	if platform.IsMac(platform.Name()) {
		if ok, err := runtime.RequestNotificationAuthorization(a.ctx); err != nil || !ok {
			a.notifyRefused = true
			return false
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
	return true
}
