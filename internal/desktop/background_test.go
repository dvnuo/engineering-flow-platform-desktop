package desktop

import (
	"slices"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// told collects what heard would tell the member.
type told struct {
	mu    sync.Mutex
	lines []string
}

func (t *told) add(agent, session, body string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, agent+"/"+session+": "+body)
}

// after says what was told: heard calls tell before it returns.
func (t *told) after() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.lines)
}

func awayApp(t *testing.T) (*App, *told) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{main: st}
	got := &told{}
	a.away.tell = got.add
	return a, got
}

func TestHeardTellsOnlyWhileInTheTray(t *testing.T) {
	a, got := awayApp(t)
	w := a.words()
	status := func(session string, busy bool) {
		a.heard(chat.EvStatus, chat.SessionStatus{Agent: "demo", SessionID: session, Busy: busy})
	}

	// The window is shown: the page tells of it.
	status("s1", true)
	status("s1", false)
	a.heard(chat.EvPermission, chat.PermissionRequest{Agent: "demo", SessionID: "s1"})
	if lines := got.after(); len(lines) != 0 {
		t.Fatalf("told while the window was shown: %v", lines)
	}

	// In the tray: a turn that went on and ended, and an assistant asking.
	status("s2", true) // began while the window was shown
	a.inTray.Store(true)
	status("s2", false)
	status("s3", false) // not busy before: no turn ended
	a.heard(chat.EvQuestion, chat.QuestionAsked{Agent: "demo", SessionID: "s4"})
	a.heard(chat.EvPermission, chat.PermissionRequest{Agent: "demo", SessionID: "s5"})
	a.heard(chat.EvPermissionResolved, chat.PermissionResolved{Agent: "demo", SessionID: "s5"})
	lines := got.after()
	slices.Sort(lines)
	want := []string{"demo/s2: " + w.runDone, "demo/s4: " + w.runWaiting, "demo/s5: " + w.runWaiting}
	if !slices.Equal(lines, want) {
		t.Fatalf("told %v, want %v", lines, want)
	}

	// Opened again: nothing more.
	a.inTray.Store(false)
	status("s2", true)
	status("s2", false)
	if lines := got.after(); len(lines) != len(want) {
		t.Fatalf("told after the window came back: %v", lines)
	}
}

func TestAwayTitle(t *testing.T) {
	a, _ := awayApp(t)
	st := a.data()
	st.SaveCache("demo", "sessions", []opencode.Session{{ID: "s1", Title: "Weekly report"}, {ID: "s2"}})
	if title, ok := a.awayTitle("demo", "s1"); !ok || title != "Weekly report" {
		t.Fatalf("named conversation: %q %v", title, ok)
	}
	if title, ok := a.awayTitle("demo", "s2"); !ok || title != "demo" {
		t.Fatalf("conversation with no name: %q %v", title, ok)
	}
	// The name the sandbox just gave comes before the copy on this computer.
	a.heard(chat.EvSession, chat.SessionUpdate{Agent: "demo", Session: opencode.Session{ID: "s2", Title: "Fresh name"}})
	if title, _ := a.awayTitle("demo", "s2"); title != "Fresh name" {
		t.Fatalf("named by an update: %q", title)
	}
	a.heard(chat.EvSession, chat.SessionUpdate{Agent: "demo", Session: opencode.Session{ID: "c1", Title: "Subagent", ParentID: "s2"}})
	if len(a.away.titles) != 1 {
		t.Fatalf("a subagent's name was kept: %v", a.away.titles)
	}
	a.heard(chat.EvSession, chat.SessionUpdate{Agent: "demo", Session: opencode.Session{ID: "s2", Title: "Fresh name"}, Removed: true})
	if title, _ := a.awayTitle("demo", "s2"); title != "demo" {
		t.Fatalf("after its removal: %q", title)
	}
	// A scheduled run follows s3: it tells of itself, and only while it goes on.
	s := schedule.Schedule{ID: "sch1", Agent: "demo", Name: "Morning", Prompt: "hi", Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}}
	s.Add(schedule.Run{ID: "r1", Session: "s3", Outcome: schedule.Running, Started: time.Now()})
	if err := st.PutSchedule(s); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.awayTitle("demo", "s3"); ok {
		t.Fatal("a conversation a scheduled run follows was told of")
	}
	if _, ok := a.awayTitle("other", "s3"); !ok {
		t.Fatal("another assistant's conversation of the same id was not told of")
	}
	_, _, _ = st.UpdateSchedule("sch1", func(s *schedule.Schedule) bool {
		return s.Change("r1", func(r *schedule.Run) { r.Outcome = schedule.Done })
	})
	if _, ok := a.awayTitle("demo", "s3"); !ok {
		t.Fatal("a conversation whose run is over was not told of")
	}
}

func TestWhatIsToldOfWhileHiddenIsKeptForTheIcon(t *testing.T) {
	a, _ := awayApp(t)
	first := notice{title: "Scheduled: Morning sum-up", body: "The reply is ready.", agent: "demo", session: "s1"}
	second := notice{title: "Release notes", body: "The assistant is waiting for your answer.", agent: "demo", session: "s2"}

	// The window is shown: nothing is unseen.
	a.keep(first)
	if len(a.away.unseen) != 0 || trayMark(len(a.away.unseen), a.away.last) != "" {
		t.Fatalf("kept while the window was shown: %d", len(a.away.unseen))
	}

	a.inTray.Store(true)
	a.keep(first)
	if got, want := trayMark(len(a.away.unseen), a.away.last), "Spark\nScheduled: Morning sum-up\nThe reply is ready."; got != want {
		t.Fatalf("the icon says %q, want %q", got, want)
	}
	a.keep(second)
	if got, want := trayMark(len(a.away.unseen), a.away.last), "Spark (2)\nRelease notes\nThe assistant is waiting for your answer."; got != want {
		t.Fatalf("the icon says %q, want %q", got, want)
	}
	// The same conversation again waits once; what names no conversation counts by itself.
	a.keep(notice{title: "Release notes", body: "The reply is ready.", agent: "demo", session: "s2"})
	if got, want := trayMark(len(a.away.unseen), a.away.last), "Spark (2)\nRelease notes\nThe reply is ready."; got != want {
		t.Fatalf("the icon says %q, want %q", got, want)
	}
	a.keep(notice{title: "demo proposes a schedule", body: "Morning sum-up"})
	a.keep(notice{title: "demo proposes a schedule", body: "Evening sum-up"})
	if got := len(a.away.unseen); got != 4 {
		t.Fatalf("%d things wait, want 4", got)
	}

	// Opened from the icon: the newest is what Spark shows, and nothing is left unseen.
	a.openWindow()
	if a.inTray.Load() || len(a.away.unseen) != 0 || a.away.last != (notice{}) {
		t.Fatalf("after opening: in the tray %v, unseen %d, last %+v", a.inTray.Load(), len(a.away.unseen), a.away.last)
	}
	a.inTray.Store(true)
	a.keep(first)
	if last := a.seen(); last != first {
		t.Fatalf("seen gave %+v", last)
	}
	// A notification's click opens its own conversation: what was unseen is forgotten all the same.
	a.keep(second)
	a.showWindow()
	if len(a.away.unseen) != 0 {
		t.Fatalf("unseen after a notification's click: %d", len(a.away.unseen))
	}
	// Told of as the window comes back: not kept.
	a.keep(first)
	if len(a.away.unseen) != 0 {
		t.Fatalf("kept with the window shown again: %d", len(a.away.unseen))
	}
}
