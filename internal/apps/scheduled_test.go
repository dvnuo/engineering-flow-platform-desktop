package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTasksAreReadFromTheManifest(t *testing.T) {
	manifest := func(scheduled string) fstest.MapFS {
		return fstest.MapFS{
			"index.html":   {Data: []byte("x")},
			"efp-app.json": {Data: []byte(`{"name": "Hello", "type": "spark", "scheduled": ` + scheduled + `}`)},
		}
	}
	tasks, err := ReadTasks(manifest(`[{"id": "pull-pictures", "name": " Pull the pictures ", "description": "From the phone"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID != "pull-pictures" || tasks[0].Name != "Pull the pictures" || tasks[0].Description != "From the phone" {
		t.Fatalf("read %+v", tasks)
	}
	m, err := ReadManifest(manifest(`[{"id": "a", "name": "A"}, {"id": "b-2", "name": "B"}]`))
	if err != nil || len(m.Scheduled) != 2 {
		t.Fatalf("the manifest: %+v, %v", m.Scheduled, err)
	}
	if tasks, err := ReadTasks(fstest.MapFS{"efp-app.json": {Data: []byte(`{"name": "Hello"}`)}}); err != nil || tasks == nil || len(tasks) != 0 {
		t.Fatalf("no tasks: %v, %v", tasks, err)
	}

	many := []string{}
	for i := range MaxTasks + 1 {
		many = append(many, `{"id": "t`+string(rune('a'+i))+`", "name": "T"}`)
	}
	for name, scheduled := range map[string]string{
		"capitals":     `[{"id": "Pull", "name": "Pull"}]`,
		"a space":      `[{"id": "pull now", "name": "Pull"}]`,
		"a dash first": `[{"id": "-pull", "name": "Pull"}]`,
		"no id":        `[{"name": "Pull"}]`,
		"no name":      `[{"id": "pull"}]`,
		"twice":        `[{"id": "pull", "name": "A"}, {"id": "pull", "name": "B"}]`,
		"too long":     `[{"id": "` + strings.Repeat("a", 41) + `", "name": "A"}]`,
		"too many":     `[` + strings.Join(many, ",") + `]`,
	} {
		if _, err := ReadTasks(manifest(scheduled)); err == nil {
			t.Errorf("%s: read", name)
		}
		if _, err := ReadManifest(manifest(scheduled)); err == nil {
			t.Errorf("%s: the manifest was read", name)
		}
	}
	if _, err := ReadTasks(fstest.MapFS{}); err == nil {
		t.Error("a bundle with no efp-app.json had tasks")
	}
}

func TestAScheduledRunIsRefusedWhatNeedsTheMember(t *testing.T) {
	w := newWorld(t)
	files, _ := Open(zipOf(t, map[string]string{"index.html": "x"}))
	_ = w.d.Store.Allow("app-1", "Alice", []string{"files"})
	started := 0
	var ended []string
	sess := w.server.OpenScheduled("app-1", "Hello", "Alice", files, "index.html", []string{"files"}, &Scheduled{
		Task: "pull", Name: "Pull",
		Started: func() { started++ },
		Finish: func(ok bool, text string) {
			if ok {
				ended = append(ended, "done:"+text)
			} else {
				ended = append(ended, "fail:"+text)
			}
		},
	})
	defer w.server.End(sess.ID)

	for method := range ForTheMember {
		if _, e := call(t, w, sess, method, map[string]any{"url": "https://example.com", "text": "x"}); e == nil || e.Code != CodeNotAllowed {
			t.Errorf("%s in a scheduled run: %v", method, e)
		}
	}
	// What needs no one goes on as in a page shown.
	if _, e := call(t, w, sess, "spark.storage.set", map[string]any{"key": "k", "value": 1}); e != nil {
		t.Fatal(e)
	}
	// A folder the member gave the app before is still the app's.
	work := filepath.Join(w.home, "work")
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Store.AddFolder("app-1", Folder{ID: "f1", Path: work, Name: "work"}); err != nil {
		t.Fatal(err)
	}
	got, e := call(t, w, sess, "spark.files.folders", nil)
	if e != nil || len(got["folders"].([]any)) != 1 {
		t.Fatalf("folders: %v %v", got, e)
	}

	if _, e := call(t, w, sess, "spark.schedule.started", nil); e != nil || started != 1 {
		t.Fatalf("started: %d %v", started, e)
	}
	if _, e := call(t, w, sess, "spark.schedule.done", map[string]any{"text": "  Pulled " + strings.Repeat("x", 600)}); e != nil {
		t.Fatal(e)
	}
	_, _ = call(t, w, sess, "spark.schedule.fail", map[string]any{"text": "no phone"})
	// The line is trimmed, and cut at 500 characters.
	if len(ended) != 2 || !strings.HasPrefix(ended[0], "done:Pulled x") || !strings.HasSuffix(ended[0], "x…") ||
		len([]rune(ended[0])) != len("done:")+maxSummary+1 || ended[1] != "fail:no phone" {
		t.Fatalf("ended: %q", ended)
	}

	// A page the member has open is no scheduled run.
	shown := w.open(t)
	defer w.server.End(shown.ID)
	if _, e := call(t, w, shown, "spark.schedule.done", map[string]any{"text": "x"}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("done from a page shown: %v", e)
	}
}
