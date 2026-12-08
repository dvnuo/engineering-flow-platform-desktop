package hosttools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/hosttools"
)

func TestAnAppAsksTheImageModel(t *testing.T) {
	d := newDesk(t)
	image := filepath.Join(t.TempDir(), "case 1.jpg")
	if err := os.WriteFile(image, []byte("\xff\xd8\xff"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := hosttools.ImageQuestion{App: "Upload evidence", Image: image, Prompt: "Which check points does it cover?"}

	// Not before the member signed in and switched the connector on.
	if _, err := d.m.AskImage(ctx, q); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("signed out: %v", err)
	}
	d.signIn()
	if _, err := d.m.AskImage(ctx, q); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Fatalf("switched off: %v", err)
	}
	d.switchOn("image_analysis")

	var logged []hosttools.Record
	d.m.Ran = func(r hosttools.Record) { logged = append(logged, r) }
	answer, err := d.m.AskImage(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Question string `json:"question"`
		Image    string `json:"image"`
		Config   bool   `json:"config"`
	}
	if json.Unmarshal([]byte(answer.Answer), &seen) != nil || seen.Question != q.Prompt || seen.Image != "case 1.jpg" || !seen.Config || answer.Model != "vision-1" {
		t.Fatalf("%+v", answer)
	}
	if len(logged) != 1 || logged[0].Agent != "app:Upload evidence" || logged[0].Tool != "inspect-image" || strings.Contains(strings.Join(logged[0].Args, " "), q.Prompt) {
		t.Fatalf("logged %+v", logged)
	}
	if left, _ := os.ReadDir(filepath.Join(d.data, "tools", "ask")); len(left) != 0 {
		t.Fatalf("the question's folder stayed: %v", left)
	}

	q.Prompt = "Answer in words."
	if answer, err = d.m.AskImage(ctx, q); err != nil || answer.Answer != "In words." {
		t.Fatalf("%+v %v", answer, err)
	}
	q.Prompt = "Please refuse."
	if _, err = d.m.AskImage(ctx, q); err == nil || !strings.Contains(err.Error(), "larger than") || !strings.Contains(err.Error(), "smaller one") {
		t.Fatalf("refused: %v", err)
	}
	q.Image = filepath.Join(t.TempDir(), "none.png")
	if _, err = d.m.AskImage(ctx, q); err == nil {
		t.Fatal("a picture that is not there was asked about")
	}
}
