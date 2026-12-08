package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/schedule"
)

// Scheduled app tasks: work a Spark app declares in its efp-app.json
// ("scheduled"), done at the times the member set with no one watching.
// When one is due, Spark reads the Portal's list afresh (a take-down stops
// it), checks that the member allowed what the app asks for, and loads the
// app's page in a frame of the main window that is never shown. The page
// learns from spark.ready which task to do and ends with spark.schedule.done
// or .fail; what needs the member is refused (internal/apps).

const (
	evScheduleApp    = "schedules:app"     // a ScheduledAppView: a frame to load out of sight
	evScheduleAppEnd = "schedules:app-end" // {session}: the frame to drop
	appStartWait     = 2 * time.Minute     // for the page to load and ask what to do
)

// ScheduleApp is an app the member may schedule, with the tasks it offers.
type ScheduleApp struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Tasks []apps.Task `json:"tasks"`
}

// ScheduledAppView is a scheduled app run as Spark's page loads it.
type ScheduledAppView struct {
	Session string    `json:"session"`
	URL     string    `json:"url"`
	App     AppCard   `json:"app"`
	Allowed []string  `json:"allowed"`
	Task    apps.Task `json:"task"`
	Due     time.Time `json:"due,omitzero"`
}

// scheduledApps are the scheduled app runs going now, for a page that
// loads while they go.
type scheduledApps struct {
	mu   sync.Mutex
	runs map[string]ScheduledAppView
}

func (s *scheduledApps) put(v ScheduledAppView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs == nil {
		s.runs = map[string]ScheduledAppView{}
	}
	s.runs[v.Session] = v
}

func (s *scheduledApps) drop(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.runs, session)
}

// ScheduleApps lists the apps from the Portal that offer tasks and whose asks
// the member has allowed: a scheduled run cannot ask them.
func (a *App) ScheduleApps() ([]ScheduleApp, error) {
	h, err := a.appsHost()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	list, err := a.toolbox().Portal().Apps(ctx)
	if err != nil {
		return nil, err
	}
	h.remember(list.Apps)
	d := a.dispatcher(h)
	out := []ScheduleApp{}
	for _, app := range list.Apps {
		l := listed{h: h, d: d, app: app, card: a.card(d, app)}
		if !l.card.Allowed {
			continue
		}
		files, _, err := a.appFiles(ctx, l)
		if err != nil {
			continue
		}
		if tasks, err := apps.ReadTasks(files); err == nil && len(tasks) > 0 {
			out = append(out, ScheduleApp{ID: app.ID, Name: app.Name, Tasks: tasks})
		}
	}
	return out, nil
}

// ScheduledAppRuns are the scheduled app runs going now: what a page that
// was loaded again has to put back.
func (a *App) ScheduledAppRuns() []ScheduledAppView {
	a.appRuns.mu.Lock()
	defer a.appRuns.mu.Unlock()
	out := []ScheduledAppView{}
	for _, v := range a.appRuns.runs {
		out = append(out, v)
	}
	return out
}

// errNotAllowed is why an app that asks for more than the member allowed
// does not run on its own.
var errNotAllowed = errors.New("the app asks for something you have not allowed: open it once and allow it, since a scheduled run cannot ask you")

// appTask finds the app in the Portal's list, checks that the member allowed
// it and that it still offers the task, and gives its files.
func (a *App) appTask(ctx context.Context, id, taskID string) (listed, apps.Task, fs.FS, string, error) {
	l, err := a.listedApp(ctx, id)
	if err != nil {
		return listed{}, apps.Task{}, nil, "", err
	}
	if !l.card.Allowed {
		return listed{}, apps.Task{}, nil, "", errNotAllowed
	}
	files, entry, err := a.appFiles(ctx, l)
	if err != nil {
		return listed{}, apps.Task{}, nil, "", err
	}
	tasks, err := apps.ReadTasks(files)
	if err != nil {
		return listed{}, apps.Task{}, nil, "", err
	}
	for _, t := range tasks {
		if t.ID == taskID {
			return l, t, files, entry, nil
		}
	}
	return listed{}, apps.Task{}, nil, "", fmt.Errorf("%s no longer offers the task %q", l.app.Name, taskID)
}

// finish is how a scheduled app run's page said it ended.
type finish struct {
	ok   bool
	text string
}

// runApp does one scheduled run of an app's task: the page loads out of
// sight, and the run ends when it says so, fails to start, runs past the
// limit, or the app is closed (taken off the Portal, or the member signed out).
func (r *scheduleRun) runApp() {
	a, w := r.a, r.a.words()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	l, task, files, entry, err := a.appTask(ctx, r.s.App, r.s.Task)
	cancel()
	if err == nil && r.dropped() {
		err = errDropped
	}
	if err != nil {
		r.fail(err, "")
		return
	}
	started := make(chan struct{}, 1)
	finished := make(chan finish, 1)
	sch := &apps.Scheduled{
		Task: task.ID, Name: task.Name, Due: r.due(),
		Started: func() {
			select {
			case started <- struct{}{}:
			default:
			}
		},
		Finish: func(ok bool, text string) {
			select {
			case finished <- finish{ok, text}:
			default:
			}
		},
	}
	allowed := l.allowed()
	sess := l.h.server.OpenScheduled(l.card.ID, l.card.Name, l.card.Owner, files, entry, allowed, sch)
	l.h.mu.Lock()
	l.h.sessions[sess.ID] = l.d
	l.h.mu.Unlock()
	view := ScheduledAppView{Session: sess.ID, URL: l.h.server.URL(sess), App: l.card, Allowed: allowed, Task: task, Due: sch.Due}
	a.appRuns.put(view)
	defer func() {
		a.appRuns.drop(sess.ID)
		l.h.server.End(sess.ID)
		l.h.mu.Lock()
		delete(l.h.sessions, sess.ID)
		l.h.mu.Unlock()
		a.emit(evScheduleAppEnd, map[string]string{"session": sess.ID})
	}()
	a.recordOpen(l.app.ID)
	a.emit(evScheduleApp, view)

	limit := time.NewTimer(time.Duration(r.s.Limit) * time.Minute)
	defer limit.Stop()
	startBy := time.NewTimer(appStartWait)
	defer startBy.Stop()
	tick := time.NewTicker(followEvery)
	defer tick.Stop()
	for {
		select {
		case <-started:
			startBy.Stop()
		case <-startBy.C:
			r.fail(fmt.Errorf("the app's page did not start within %d minutes", int(appStartWait/time.Minute)), "")
			return
		case f := <-finished:
			if !f.ok {
				if f.text == "" {
					f.text = "the app said its task failed"
				}
				r.fail(errors.New(f.text), "")
				return
			}
			r.change(func(run *schedule.Run) { run.Status = f.text })
			r.end(schedule.Done, "", "")
			if r.s.Notify {
				body := f.text
				if body == "" {
					body = w.runTaskDone
				}
				r.tell(body, "")
			}
			return
		case <-limit.C:
			r.end(schedule.Stopped, schedule.WhyLimit, "")
			r.tell(fmt.Sprintf(w.runStopped, r.s.Limit), "")
			return
		case <-sess.Ctx.Done():
			r.fail(errors.New("the app was closed: it left the Portal's list, or you signed out"), "")
			return
		case <-tick.C:
			if r.dropped() {
				r.end(schedule.Stopped, schedule.WhyClosed, "")
				return
			}
		}
	}
}

// due is when the run came due, zero for one started by hand.
func (r *scheduleRun) due() time.Time {
	if s, ok := r.st.Schedule(r.s.ID); ok {
		for _, run := range s.Runs {
			if run.ID == r.id {
				return run.Due
			}
		}
	}
	return time.Time{}
}
