package opencode

import "encoding/json"

// Kinds of decoded event.
const (
	KindMessage            = "message"             // a message header was created or changed
	KindMessageRemoved     = "message-removed"     //
	KindPart               = "part"                // a part was created or changed, whole
	KindDelta              = "delta"               // text to append to a part
	KindPartRemoved        = "part-removed"        //
	KindStatus             = "status"              // a session became busy or idle
	KindSession            = "session"             // a session was created or changed
	KindSessionRemoved     = "session-removed"     //
	KindPermission         = "permission"          // a request is waiting for an answer
	KindPermissionResolved = "permission-resolved" //
	KindQuestion           = "question"            // the agent asks the user something
	KindQuestionResolved   = "question-resolved"   // answered, or dismissed
	KindError              = "error"               // a turn failed
)

// Decoded is a server event reduced to what the app acts on. Kind is empty for
// events the app ignores (heartbeats, file watchers, terminal output).
type Decoded struct {
	Kind         string
	SessionID    string
	MessageID    string
	PartID       string
	PermissionID string
	Info         map[string]any  // KindMessage: the header, for ApplyInfo
	Part         Part            // KindPart
	Visible      bool            // KindPart: false when the UI does not show this part
	Field        string          // KindDelta: the field the text is appended to
	Delta        string          // KindDelta
	Busy         bool            // KindStatus
	Retry        string          // KindStatus: why the model call is being retried, if it is
	RetryNext    int64           // KindStatus: when it is made again, in milliseconds since 1970; 0 when not said
	Session      Session         // KindSession
	Permission   Permission      // KindPermission
	Question     QuestionRequest // KindQuestion
	QuestionID   string          // KindQuestionResolved
	Text         string          // KindError
}

// Decode reads one event. OpenCode renamed a few events and fields between
// versions; both spellings are accepted.
func Decode(ev Event) Decoded {
	var p obj
	if len(ev.Properties) > 0 {
		_ = json.Unmarshal(ev.Properties, &p)
	}
	d := Decoded{SessionID: str(p, "sessionID", "sessionId")}
	switch ev.Type {
	case "message.updated":
		info := asObj(p["info"])
		d.Kind, d.Info = KindMessage, info
		d.SessionID, d.MessageID = str(info, "sessionID", "sessionId"), str(info, "id")
	case "message.removed":
		d.Kind, d.MessageID = KindMessageRemoved, str(p, "messageID", "messageId")
	case "message.part.updated":
		part := asObj(p["part"])
		d.Kind = KindPart
		d.SessionID = str(part, "sessionID", "sessionId")
		d.MessageID = str(part, "messageID", "messageId")
		d.PartID = str(part, "id")
		d.Part, d.Visible = ParsePart(part)
	case "message.part.delta":
		d.Kind = KindDelta
		d.MessageID = str(p, "messageID", "messageId")
		d.PartID = str(p, "partID", "partId")
		d.Field, d.Delta = str(p, "field"), str(p, "delta")
	case "message.part.removed":
		d.Kind = KindPartRemoved
		d.MessageID = str(p, "messageID", "messageId")
		d.PartID = str(p, "partID", "partId")
	case "session.status":
		status := asObj(p["status"])
		kind := str(status, "type")
		d.Kind, d.Busy = KindStatus, kind != "" && kind != "idle"
		if kind == "retry" {
			d.Retry, d.RetryNext = str(status, "message"), int64(num(status, "next"))
		}
	case "session.idle":
		d.Kind = KindStatus
	case "session.created", "session.updated":
		d.Kind, d.Session = KindSession, ParseSession(asObj(p["info"]))
		d.SessionID = d.Session.ID
	case "session.deleted":
		d.Kind = KindSessionRemoved
		if id := str(asObj(p["info"]), "id"); id != "" {
			d.SessionID = id
		}
	case "session.error":
		e := asObj(p["error"])
		if str(e, "name") == abortedName {
			return Decoded{} // the user pressed stop; not an error to report
		}
		d.Kind, d.Text = KindError, errorText(e)
	case "permission.asked", "permission.updated":
		d.Kind, d.Permission = KindPermission, ParsePermission(p)
		d.SessionID = d.Permission.SessionID
	case "permission.replied":
		d.Kind = KindPermissionResolved
		d.PermissionID = str(p, "requestID", "permissionID", "id")
	case "question.asked":
		d.Kind, d.Question = KindQuestion, ParseQuestion(p)
		d.SessionID = d.Question.SessionID
	case "question.replied", "question.rejected":
		d.Kind = KindQuestionResolved
		d.QuestionID = str(p, "requestID", "id")
	}
	if d.Kind != "" && d.SessionID == "" && d.Kind != KindPermissionResolved && d.Kind != KindQuestionResolved {
		return Decoded{}
	}
	return d
}

const abortedName = "MessageAbortedError"

// Aborted is the Message.Error value of a turn the user stopped.
const Aborted = "aborted"

// Rejected and Dismissed are the errors OpenCode (1.19.6) gives a tool call
// whose request the user refused and a question the user dismissed, in
// Part.Output: the two that end the turn there (its PermissionRejectedError
// and QuestionRejectedError). A refusal with words for the model
// ("... with the following feedback: ...") and a rule that denies the tool
// do not end it.
const (
	Rejected  = "The user rejected permission to use this specific tool call."
	Dismissed = "The user dismissed this question"
)

func errorText(e obj) string {
	if e == nil {
		return ""
	}
	if str(e, "name") == abortedName {
		return Aborted
	}
	if text := str(asObj(e["data"]), "message"); text != "" {
		return text
	}
	return str(e, "message", "name")
}
