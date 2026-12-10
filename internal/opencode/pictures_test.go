package opencode

import (
	"encoding/json"
	"strings"
	"testing"
)

const pictureMessages = `[
 {"info": {"id": "m1", "role": "user"}, "parts": [
   {"id": "p1", "sessionID": "s", "messageID": "m1", "type": "text", "text": "look"},
   {"id": "p2", "sessionID": "s", "messageID": "m1", "type": "file", "mime": "image/png", "filename": "shot.png", "url": "data:image/png;base64,AAAA"},
   {"id": "p3", "sessionID": "s", "messageID": "m1", "type": "file", "mime": "text/plain", "filename": "notes.txt", "url": "file:///workspace/notes.txt"}]},
 {"info": {"id": "m2", "role": "assistant"}, "parts": [
   {"id": "p4", "sessionID": "s", "messageID": "m2", "type": "tool", "tool": "read", "callID": "c1",
    "state": {"status": "completed", "input": {"filePath": "/workspace/a.png"}, "output": "Image read successfully\n", "title": "a.png",
      "metadata": {"preview": "x"}, "time": {"start": 1, "end": 2},
      "attachments": [{"id": "a1", "type": "file", "mime": "IMAGE/JPEG; q=1", "url": "data:image/jpeg;base64,AAAA"},
                      {"id": "a2", "type": "file", "mime": "application/pdf", "url": "data:application/pdf;base64,AAAA"}]}},
   {"id": "p5", "sessionID": "s", "messageID": "m2", "type": "tool", "tool": "bash",
    "state": {"status": "completed", "input": {"command": "ls"}, "output": "a.png", "attachments": []}},
   {"id": "p6", "sessionID": "s", "messageID": "m2", "type": "tool", "tool": "screenshot",
    "state": {"status": "completed", "input": {}, "output": "", "attachments": [{"id": "a3", "mime": "image/png", "url": "data:image/png;base64,AAAA"}]}}]}
]`

func TestPicturesAreTakenOutOfWhatIsKept(t *testing.T) {
	var raw any
	if err := json.Unmarshal([]byte(pictureMessages), &raw); err != nil {
		t.Fatal(err)
	}
	parts := WithoutPictures(raw, "[gone]", "[%s gone]")
	byID := map[string]map[string]any{}
	for _, p := range parts {
		byID[str(p, "id")] = p
	}
	if len(parts) != 3 || byID["p2"] == nil || byID["p4"] == nil || byID["p6"] == nil {
		t.Fatalf("parts to write again: %v", parts)
	}

	// A picture file becomes a line the model reads and the conversation does not show.
	file := byID["p2"]
	if file["type"] != "text" || file["text"] != "[shot.png gone]" || file["synthetic"] != true ||
		file["sessionID"] != "s" || file["messageID"] != "m1" {
		t.Errorf("picture file: %v", file)
	}
	if _, shown := ParsePart(file); shown {
		t.Error("the line standing for a picture is shown in the conversation")
	}

	// A tool's result keeps its words, everything about it and what is not a picture.
	tool := byID["p4"]
	state := asObj(tool["state"])
	if state["output"] != "Image read successfully\n\n[gone]" || state["title"] != "a.png" || state["status"] != "completed" ||
		asObj(state["metadata"])["preview"] != "x" || asObj(state["time"])["end"] != float64(2) || tool["callID"] != "c1" {
		t.Errorf("tool result: %v", tool)
	}
	kept, _ := state["attachments"].([]any)
	if len(kept) != 1 || asObj(kept[0])["id"] != "a2" {
		t.Errorf("what the result keeps: %v", kept)
	}
	if p, _ := ParsePart(tool); p.Pictures != 0 {
		t.Errorf("pictures left: %d", p.Pictures)
	}
	// Nothing else; nothing at all is left to attach.
	if shot := asObj(byID["p6"]["state"]); shot["output"] != "[gone]" || shot["attachments"] != nil {
		t.Errorf("a result that was only a picture: %v", shot)
	}

	// What was read is not changed in place.
	again := WithoutPictures(raw, "[gone]", "[%s gone]")
	if len(again) != 3 {
		t.Errorf("the messages read were changed: %d parts left to write", len(again))
	}
}

func TestAPartCountsItsPictures(t *testing.T) {
	var raw []any
	if err := json.Unmarshal([]byte(pictureMessages), &raw); err != nil {
		t.Fatal(err)
	}
	counts := []string{}
	for _, m := range raw {
		for _, p := range asObj(m)["parts"].([]any) {
			part, _ := ParsePart(asObj(p))
			counts = append(counts, string(rune('0'+part.Pictures)))
		}
	}
	if got := strings.Join(counts, ""); got != "010101" {
		t.Errorf("pictures by part: %s", got)
	}
	for mime, want := range map[string]bool{"image/png": true, " Image/WebP ;x=1": true, "application/pdf": false, "": false, "text/image": false} {
		if IsPicture(mime) != want {
			t.Errorf("IsPicture(%q) = %v", mime, !want)
		}
	}
}
