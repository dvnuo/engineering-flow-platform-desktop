package desktop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/schedule"
)

// scheduledPage waits for the scheduled app run's page Spark opened, and
// gives its session and what answers its calls.
func scheduledPage(t *testing.T, a *App) (*apps.Session, *apps.Dispatcher) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if runs := a.ScheduledAppRuns(); len(runs) == 1 {
			h, _ := a.appsHost()
			sess, ok := h.server.Session(runs[0].Session)
			h.mu.Lock()
			d := h.sessions[runs[0].Session]
			h.mu.Unlock()
			if !ok || d == nil {
				t.Fatalf("the run's page %s has no session", runs[0].Session)
			}
			return sess, d
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("no scheduled app run's page was opened")
	return nil, nil
}

func pageCall(d *apps.Dispatcher, sess *apps.Session, method string, params any) error {
	raw, _ := json.Marshal(params)
	_, err := d.Call(context.Background(), sess, method, raw)
	return err
}

func TestAnAppsTaskRunsOutOfSight(t *testing.T) {
	a, _ := demoApp(t)
	t.Cleanup(func() { a.runGen.Add(1) })
	if _, err := a.AppList(); err != nil {
		t.Fatal(err)
	}
	task := schedule.Schedule{App: "app-1", Task: "write-hello", Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true}
	// Not allowed yet: a scheduled run could not ask the member.
	if _, err := a.SaveSchedule(task); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("an app not allowed was scheduled: %v", err)
	}
	if list, err := a.ScheduleApps(); err != nil || len(list) != 0 {
		t.Fatalf("apps not allowed are offered: %+v %v", list, err)
	}
	if err := a.AppAllow("app-1"); err != nil {
		t.Fatal(err)
	}
	list, err := a.ScheduleApps()
	if err != nil || len(list) != 1 || list[0].ID != "app-1" || len(list[0].Tasks) != 1 || list[0].Tasks[0].ID != "write-hello" {
		t.Fatalf("the apps offered: %+v %v", list, err)
	}
	other := task
	other.Task = "nothing"
	if _, err := a.SaveSchedule(other); err == nil {
		t.Fatal("a task the app does not offer was scheduled")
	}
	saved, err := a.SaveSchedule(task)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Write hello.txt" || saved.Agent != "" || saved.Next.IsZero() {
		t.Fatalf("saved as %+v", saved)
	}

	// The page is opened out of sight; what needs the member is refused, and the page ends the run.
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	sess, d := scheduledPage(t, a)
	if sess.Scheduled == nil || sess.Scheduled.Task != "write-hello" || sess.Scheduled.Name != "Write hello.txt" || !sess.Scheduled.Due.IsZero() {
		t.Fatalf("the page's run: %+v", sess.Scheduled)
	}
	if err := pageCall(d, sess, "spark.ui.copy", map[string]any{"text": "x"}); err == nil {
		t.Fatal("a scheduled run copied to the clipboard")
	}
	if err := pageCall(d, sess, "spark.schedule.started", nil); err != nil {
		t.Fatal(err)
	}
	if err := pageCall(d, sess, "spark.schedule.done", map[string]any{"text": "Wrote hello.txt in work."}); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done || run.Status != "Wrote hello.txt in work." || run.Session != "" {
		t.Fatalf("the run ended as %+v", run)
	}
	for deadline := time.Now().Add(10 * time.Second); len(a.ScheduledAppRuns()) != 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run's page is still open")
		}
	}
	h, _ := a.appsHost()
	if _, open := h.server.Session(sess.ID); open {
		t.Fatal("the run's session is still open")
	}

	// What the page says went wrong is the run's error.
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	sess, d = scheduledPage(t, a)
	_ = pageCall(d, sess, "spark.schedule.started", nil)
	_ = pageCall(d, sess, "spark.schedule.fail", map[string]any{"text": "No folder yet"})
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Failed || run.Error != "No folder yet" {
		t.Fatalf("the failed run ended as %+v", run)
	}

	// Forgotten, the app opens no page and the run fails.
	for deadline := time.Now().Add(10 * time.Second); len(a.ScheduledAppRuns()) != 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the failed run's page is still open")
		}
	}
	if err := a.AppForget("app-1"); err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Failed || !strings.Contains(run.Error, "not allowed") || len(a.ScheduledAppRuns()) != 0 {
		t.Fatalf("a run of an app forgotten ended as %+v", run)
	}
}
