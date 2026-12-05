package share

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/opencode"
)

func text(id, s string) opencode.Part { return opencode.Part{ID: id, Type: "text", Text: s} }

func conversation() []opencode.Message {
	return []opencode.Message{
		{ID: "m1", Role: "user", Created: 1000, Parts: []opencode.Part{
			text("p1", "Why does the deploy fail?\n\nAttached files:\n- /workspace/uploads/error.png\n- /workspace/uploads/build.log"),
		}},
		{ID: "m2", Role: "assistant", Created: 2000, Model: "github-copilot/gpt-5", Parts: []opencode.Part{
			{ID: "p2", Type: "reasoning", Text: "thinking to itself"},
			text("p3", "Let me look."),
			{ID: "p4", Type: "tool", Tool: "read", Status: "completed", Title: "build.log", Output: "secret output"},
			{ID: "p5", Type: "tool", Tool: "bash", Status: "error", Summary: "ls\n-la"},
			text("p6", "The jenkins user lacks the deploy role."),
		}},
		{ID: "m3", Role: "user", Created: 3000, Parts: []opencode.Part{text("p7", "附带的文件：\n- /workspace/uploads/again.png")}},
		{ID: "m4", Role: "assistant", Created: 4000, Error: "the model is overloaded"},
		{ID: "m5", Role: "user", Created: 5000, Parts: []opencode.Part{text("p8", "Undone, not shared")}},
	}
}

func pictures(files map[string][]byte) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if data, ok := files[path]; ok {
			return data, nil
		}
		return nil, errors.New("not a picture")
	}
}

func idOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestBuildMakesTheTranscriptThePortalShows(t *testing.T) {
	png := []byte("\x89PNG one")
	c, err := Build(conversation(), Options{
		Scope: ScopeGroup, Title: "  Deploy\nfails ", Assistant: "repo-helper", Revert: "m5",
		ReadImage: pictures(map[string][]byte{"/workspace/uploads/error.png": png, "/workspace/uploads/again.png": png}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Scope != "group" || c.Title != "Deploy fails" || c.Assistant != "repo-helper" {
		t.Fatalf("head: %+v", c)
	}
	var rows []string
	for _, m := range c.Messages {
		rows = append(rows, m.Role+"/"+m.Kind+": "+m.Markdown)
	}
	want := []string{
		"user/message: Why does the deploy fail?",
		"assistant/message: Let me look.",
		"assistant/tool: `read` build.log",
		"assistant/tool: `bash` ls -la ✗",
		"assistant/message: The jenkins user lacks the deploy role.",
		"user/message: ",
		"assistant/message: > the model is overloaded",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s", strings.Join(rows, "\n"))
	}
	first := c.Messages[0]
	if first.Timestamp != 1000 || len(first.Attachments) != 2 ||
		first.Attachments[0] != (Attachment{Name: "error.png", FileID: idOf(png)}) || first.Attachments[1] != (Attachment{Name: "build.log"}) {
		t.Fatalf("the first message: %+v", first)
	}
	if c.Messages[1].Model != "github-copilot/gpt-5" {
		t.Fatalf("the model: %+v", c.Messages[1])
	}
	// The same picture twice is sent once.
	if len(c.Images) != 1 || c.Images[0].FileID != idOf(png) || c.Messages[5].Attachments[0].FileID != idOf(png) {
		t.Fatalf("images: %d %+v", len(c.Images), c.Messages[5])
	}
	for _, m := range c.Messages {
		if strings.Contains(m.Markdown, "thinking to itself") || strings.Contains(m.Markdown, "secret output") {
			t.Fatalf("sent what is not shown: %+v", m)
		}
	}
}

func TestBuildSendsWhatFitsAndNamesTheRest(t *testing.T) {
	big := make([]byte, MaxImage+1)
	half := make([]byte, MaxImagesTotal/2+1)
	other := append([]byte{1}, half[1:]...)
	messages := []opencode.Message{{ID: "m1", Role: "user", Parts: []opencode.Part{
		text("p", "Look\n\nAttached files:\n- /workspace/big.png\n- /workspace/half.png\n- /workspace/other.png\n- /workspace/broken.png"),
	}}}
	c, err := Build(messages, Options{Scope: ScopeMembers, ReadImage: pictures(map[string][]byte{
		"/workspace/big.png": big, "/workspace/half.png": half, "/workspace/other.png": other,
	})})
	if err != nil {
		t.Fatal(err)
	}
	got := c.Messages[0].Attachments
	if len(got) != 4 || got[0].FileID != "" || got[1].FileID == "" || got[2].FileID != "" || got[3].FileID != "" || len(c.Images) != 1 {
		t.Fatalf("attachments: %+v, %d images", got, len(c.Images))
	}
}

func TestBuildRefusesWhatCannotBeShared(t *testing.T) {
	if _, err := Build(conversation(), Options{Scope: "public"}); err == nil {
		t.Fatal("an audience the Portal does not know")
	}
	if _, err := Build(nil, Options{Scope: ScopeAnyone}); err == nil {
		t.Fatal("an empty conversation")
	}
	if _, err := Build(conversation(), Options{Scope: ScopeGroup, Revert: "m1"}); err == nil {
		t.Fatal("a conversation whose every message was undone")
	}
}

func TestSplitAttachmentsReadsWhatThePageSends(t *testing.T) {
	cases := []struct {
		text  string
		body  string
		paths []string
	}{
		{"Hello", "Hello", nil},
		{"Hello\n\nAttached files:\n- /workspace/a.png", "Hello", []string{"/workspace/a.png"}},
		{"附帶的檔案：\n- /workspace/a b.png", "", []string{"/workspace/a b.png"}},
		{"Hello\nAttached files:\n- /workspace/a.png", "Hello\nAttached files:\n- /workspace/a.png", nil},
		{"Hello\n\nAttached files:\n- not a path", "Hello\n\nAttached files:\n- not a path", nil},
	}
	for _, c := range cases {
		body, paths := SplitAttachments(c.text)
		if body != c.body || strings.Join(paths, "|") != strings.Join(c.paths, "|") {
			t.Errorf("%q: %q %q", c.text, body, paths)
		}
	}
}

func TestAPictureSentBeforeIsShownPastTheCount(t *testing.T) {
	files := map[string][]byte{}
	var messages []opencode.Message
	// MaxImages pictures, in messages of as many as one may carry.
	for i := 0; i < MaxImages; i += maxAttachments {
		var lines []string
		for j := i; j < i+maxAttachments && j < MaxImages; j++ {
			path := fmt.Sprintf("/workspace/p%02d.png", j)
			files[path] = []byte{byte(j), 1}
			lines = append(lines, "- "+path)
		}
		messages = append(messages, opencode.Message{ID: fmt.Sprintf("m%d", i), Role: "user", Parts: []opencode.Part{
			text("p", "Look\n\nAttached files:\n"+strings.Join(lines, "\n")),
		}})
	}
	files["/workspace/again.png"] = files["/workspace/p00.png"]
	files["/workspace/new.png"] = []byte{9, 9, 9, 9}
	messages = append(messages, opencode.Message{ID: "last", Role: "user", Parts: []opencode.Part{
		text("p", "And these\n\nAttached files:\n- /workspace/again.png\n- /workspace/new.png"),
	}})
	c, err := Build(messages, Options{Scope: ScopeMembers, ReadImage: pictures(files)})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Images) != MaxImages {
		t.Fatalf("%d images", len(c.Images))
	}
	got := c.Messages[len(c.Messages)-1].Attachments
	if got[0].FileID != idOf(files["/workspace/p00.png"]) {
		t.Fatal("a picture already sent lost its link past the count")
	}
	if got[1].FileID != "" {
		t.Fatal("a new picture past the count was sent")
	}
}

func TestTheCopyFitsInOneRequest(t *testing.T) {
	defer func(was int) { maxBody = was }(maxBody)
	maxBody = 4 << 10
	small, large := make([]byte, 1000), make([]byte, 3000)
	small[0], large[0] = 1, 2
	messages := []opencode.Message{{ID: "m1", Role: "user", Parts: []opencode.Part{
		text("p", "Look\n\nAttached files:\n- /workspace/large.png\n- /workspace/small.png"),
	}}}
	c, err := Build(messages, Options{Scope: ScopeMembers, ReadImage: pictures(map[string][]byte{
		"/workspace/large.png": large, "/workspace/small.png": small,
	})})
	if err != nil {
		t.Fatal(err)
	}
	// The large one does not fit after the text; the small one still does.
	got := c.Messages[0].Attachments
	if len(c.Images) != 1 || c.Images[0].FileID != idOf(small) || got[0].FileID != "" || got[1].FileID != idOf(small) {
		t.Fatalf("attachments %+v, %d images", got, len(c.Images))
	}
	long := []opencode.Message{{ID: "m1", Role: "user", Parts: []opencode.Part{text("p", strings.Repeat("x", 5<<10))}}}
	if _, err := Build(long, Options{Scope: ScopeMembers}); err == nil {
		t.Fatal("a copy whose text alone is over the limit")
	}
}
