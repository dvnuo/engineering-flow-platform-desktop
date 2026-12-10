package chat

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/opencode"
)

// pictureParts counts the pictures a conversation keeps, and the notes that
// stand where pictures were taken out.
func pictureParts(t *testing.T, f *fixture, sessionID string) (pictures, notes int) {
	t.Helper()
	tr, err := f.hub.Transcript(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range tr.Messages {
		for _, p := range m.Parts {
			pictures += p.Pictures
			if strings.Contains(p.Output, "Spark removed the picture") {
				notes++
			}
		}
	}
	return pictures, notes
}

func TestGitHubCopilotIsNeverSentAPicture(t *testing.T) {
	f := setup(t)

	// The server's models that take no pictures are named in the
	// configuration, which the server was started again with.
	var known map[string]bool
	data, err := os.ReadFile(f.own(textOnlyFile))
	if err != nil || json.Unmarshal(data, &known) != nil {
		t.Fatalf("%s: %v %s", textOnlyFile, err, data)
	}
	want := map[string]bool{"github-copilot/auto": false, "github-copilot/gpt-5.5": true, "github-copilot/gpt-5.2": true,
		"github-copilot/gpt-5.2-2025-12-11": true, "github-copilot/gemini-3.7-pro": true}
	if !reflect.DeepEqual(known, want) {
		t.Errorf("models that take no pictures: %v", known)
	}
	var config struct {
		Provider map[string]struct {
			Models map[string]struct {
				Modalities struct {
					Input []string `json:"input"`
				} `json:"modalities"`
			} `json:"models"`
		} `json:"provider"`
	}
	data, _ = os.ReadFile(f.own("opencode.json"))
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Provider) != 1 || len(config.Provider["github-copilot"].Models) != 5 ||
		!reflect.DeepEqual(config.Provider["github-copilot"].Models["gpt-5.5"].Modalities.Input, []string{"text"}) {
		t.Errorf("configuration: %s", data)
	}
	mark, _ := os.ReadFile(f.hub.genFile())

	// Gemini on Google Vertex, the default, reads a screenshot and sees it.
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "看看这张截图", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	if last := tr.Messages[len(tr.Messages)-1]; last.Error != "" || !strings.Contains(text(last), "登录页") {
		t.Fatalf("Gemini's reply: %+v", last)
	}
	if pictures, _ := pictureParts(t, f, s.ID); pictures != 1 {
		t.Fatalf("the conversation keeps %d pictures", pictures)
	}

	// Then GitHub Copilot: the picture is taken out first, and the
	// conversation goes on.
	from := f.rec.count()
	if err := f.hub.Send(s.ID, "继续", "github-copilot/gpt-5.5", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "Copilot's turn to end", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	if last := tr.Messages[len(tr.Messages)-1]; last.Error != "" || last.Model != "github-copilot/gpt-5.5" {
		t.Fatalf("Copilot's reply: %+v", last)
	}
	if pictures, notes := pictureParts(t, f, s.ID); pictures != 0 || notes != 1 {
		t.Errorf("after Copilot: %d pictures, %d notes", pictures, notes)
	}

	// Copilot reading a picture itself: the server takes the configuration's
	// word and the turn goes on.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "再看一张截图", "github-copilot/gpt-5.5", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the second picture", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	if last := tr.Messages[len(tr.Messages)-1]; last.Error != "" || !strings.Contains(text(last), "看不到图片") {
		t.Fatalf("Copilot reading a picture: %+v", last)
	}

	// Gemini again keeps what it is sent: nothing is taken out for it.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "hello", "google-vertex/gemini-3.7-flash", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "Gemini's turn", idle(s.ID))
	if pictures, notes := pictureParts(t, f, s.ID); pictures != 1 || notes != 1 {
		t.Errorf("after Gemini: %d pictures, %d notes", pictures, notes)
	}

	// Connected again, the list stands and the server is not started again.
	f.hub.Disconnect()
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(f.hub.genFile()); string(again) != string(mark) {
		t.Errorf("started again with %q, was %q", again, mark)
	}
}

func TestAConversationCopilotTurnedDownGoesOn(t *testing.T) {
	f := setup(t)
	// A server started before Spark knew of pictures: its configuration
	// names no model, and GitHub Copilot turns down what holds a picture.
	if err := os.Remove(f.own(textOnlyFile)); err != nil {
		t.Fatal(err)
	}
	f.hub.Disconnect()
	f.hub.learn = func(context.Context) bool { return false }
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(f.own("opencode.json")); strings.Contains(string(data), "provider") {
		t.Fatalf("configuration: %s", data)
	}
	s, _ := f.hub.CreateSession()
	if err := f.hub.Send(s.ID, "screenshot please", "github-copilot/gpt-5.5", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the refused turn", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	if last := tr.Messages[len(tr.Messages)-1]; !strings.Contains(last.Error, "Vision has been disabled") {
		t.Fatalf("the turn after the picture: %+v", last)
	}

	// The next message goes, as the picture is taken out first.
	from := f.rec.count()
	if err := f.hub.Send(s.ID, "hello", "github-copilot/gpt-5.5", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the next turn", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	if last := tr.Messages[len(tr.Messages)-1]; last.Error != "" {
		t.Errorf("after the picture was taken out: %+v", last)
	}
	if pictures, notes := pictureParts(t, f, s.ID); pictures != 0 || notes != 1 {
		t.Errorf("%d pictures, %d notes", pictures, notes)
	}
}

func TestTheModelsThatTakeNoPicturesFollowTheServer(t *testing.T) {
	if !takesNoPictures("github-copilot/gpt-5.5") || !takesNoPictures("github-copilot-enterprise/x") ||
		takesNoPictures("google-vertex/gemini-3.7-flash") || takesNoPictures("github-copilot") || takesNoPictures("") {
		t.Error("takesNoPictures")
	}
	got := textOnlyConfig(map[string]bool{"github-copilot/a": true, "github-copilot/b.1": false, "bad": true, "x/": true})
	data, _ := json.Marshal(got)
	if string(data) != `{"github-copilot":{"models":{"a":{"modalities":{"input":["text"]}},"b.1":{"modalities":{"input":["text"]}}}}}` {
		t.Errorf("textOnlyConfig: %s", data)
	}
	if len(textOnlyConfig(nil)) != 0 {
		t.Error("nothing named, nothing configured")
	}

	// A model is kept with whether it had a context window when first seen:
	// one that had and lists none now is only the configuration's, and goes.
	old := map[string]bool{"github-copilot/gone": true, "github-copilot/auto": false, "github-copilot/kept": true, "github-copilot/dropped": true}
	now := textOnlyFrom(old, []opencode.Model{
		{ID: "github-copilot/gone"}, {ID: "github-copilot/auto"}, {ID: "github-copilot/kept", Context: 128000},
		{ID: "github-copilot/new", Context: 64000}, {ID: "github-copilot/new-auto"}, {ID: "google-vertex/gemini", Context: 1},
	})
	if len(textOnlyFrom(old, []opencode.Model{{ID: "google-vertex/gemini", Context: 1}})) != 0 {
		t.Error("a listing without Copilot names none")
	}
	if !reflect.DeepEqual(now, map[string]bool{"github-copilot/auto": false, "github-copilot/kept": true,
		"github-copilot/new": true, "github-copilot/new-auto": false}) {
		t.Errorf("textOnlyFrom: %v", now)
	}
}
