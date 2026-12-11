package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/schedule"
)

// The assistant permission of apps (internal/apps/assistant.go): an app hands
// a piece of work to one of the member's assistants, as a new conversation
// that is the member's like any other. The member is told of it.

// appAssistants are the member's assistants, as apps use them.
type appAssistants struct{ a *App }

func (x appAssistants) List(context.Context) ([]apps.AssistantInfo, error) {
	a := x.a
	out := []apps.AssistantInfo{}
	for _, agent := range a.data().Agents() {
		if agent.Main {
			continue // the main assistant has one conversation, and it is the member's
		}
		a.mu.Lock()
		h := a.hubs[agent.Name]
		a.mu.Unlock()
		connected := h != nil && h.Status().State == chat.StateReady
		out = append(out, apps.AssistantInfo{ID: agent.Name, Name: shownName(agent), Connected: connected})
	}
	return out, nil
}

func (x appAssistants) HandOff(ctx context.Context, h apps.HandOff) (string, error) {
	a := x.a
	info, ok := a.data().Agent(h.Assistant)
	if !ok || info.Main {
		return "", fmt.Errorf("the member has no assistant named %q for an app's work", h.Assistant)
	}
	hub, err := a.hub(h.Assistant)
	if err != nil {
		return "", err
	}
	if err := hubReady(ctx, hub); err != nil {
		return "", err
	}
	w := a.words()
	// Which app sent it and when, for the member reading the conversation and
	// for the assistant. After the app's words: words that name a skill
	// (/name) still start with it.
	prompt := strings.TrimSpace(h.Prompt) + "\n\n" +
		fmt.Sprintf(w.handOffBy, h.AppName, time.Now().In(schedule.Zone).Format("2006-01-02 15:04 Mon"))
	if len(h.Files) > 0 {
		attached, err := a.AttachPaths(h.Assistant, h.Files)
		if err != nil {
			return "", fmt.Errorf("the files could not be put into the assistant's project: %w", err)
		}
		files := make([]schedule.File, 0, len(attached))
		for _, f := range attached {
			files = append(files, schedule.File{Name: f.Name, Path: f.Path})
		}
		// Last, as the composer puts them, so the conversation shows them as files.
		prompt = schedule.Attached(prompt, w.attachedFiles, files)
	}
	session, err := hub.CreateSession()
	if err != nil {
		return "", err
	}
	// Named before the first message, so OpenCode keeps the name.
	title := h.AppName
	if h.Title != "" {
		title += " · " + h.Title
	}
	_ = hub.RenameSession(session.ID, title)
	if err := hub.Send(session.ID, prompt, info.Model, info.Effort); err != nil {
		return "", err
	}
	a.notify(fmt.Sprintf(w.handOffTitle, h.AppName), fmt.Sprintf(w.handOffBody, shownName(info)), h.Assistant, session.ID)
	return session.ID, nil
}

func (x appAssistants) Reply(_ context.Context, assistant, conversation string) (apps.AssistantReply, error) {
	a := x.a
	a.mu.Lock()
	h := a.hubs[assistant]
	a.mu.Unlock()
	if h == nil || h.Status().State != chat.StateReady {
		return apps.AssistantReply{}, errors.New("the assistant is not running now; the conversation is in Spark, where the member can open it")
	}
	stand := h.Standing(conversation)
	if !stand.Busy && !stand.Waiting() && stand.Reply == "" {
		// Not read since the assistant started: read it.
		if _, err := h.Transcript(conversation); err == nil {
			stand = h.Standing(conversation)
		}
	}
	return apps.AssistantReply{Busy: stand.Busy, Waiting: stand.Waiting(), Text: stand.Reply, Error: stand.Error}, nil
}

// errStopped says the assistant was stopped while it was being started.
var errStopped = errors.New("the assistant was stopped")

// hubReady connects the assistant, or waits for the start under way, for at
// most startWait. One stopped meanwhile ends it with errStopped, or with
// context.Canceled when the stop came while Connect brought it up.
func hubReady(ctx context.Context, h *chat.Hub) error {
	if err := h.Connect(); err != nil { // returns at once when a start is under way
		return err
	}
	deadline := time.Now().Add(startWait)
	for {
		status := h.Status()
		switch status.State {
		case chat.StateReady:
			return nil
		case chat.StateError:
			if status.Detail == "" {
				status.Detail = "the assistant could not start"
			}
			return errors.New(status.Detail)
		case chat.StateStopped:
			return errStopped
		}
		if time.Now().After(deadline) {
			return errors.New("the assistant did not start within 5 minutes")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
