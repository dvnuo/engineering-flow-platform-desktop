package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"engineering-flow-platform-desktop/internal/hosttools"
	"engineering-flow-platform-desktop/internal/share"
)

// Sharing a conversation: a read-only copy of it on the EFP Portal, for the
// member's group, the Portal's members or anyone with the link. It needs the
// sign-in to the Portal; the conversation's id is the share's name there.

// ShareState says whether a conversation is shared, and with whom it may be.
func (a *App) ShareState(agent, session string) (hosttools.ShareState, error) {
	if _, ok := a.data().Agent(agent); !ok {
		return hosttools.ShareState{}, fmt.Errorf("no assistant named %q", agent)
	}
	if session == "" {
		return hosttools.ShareState{}, errors.New("no conversation is open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().ShareState(ctx, session)
}

// ShareSession sends the Portal a copy of the conversation as it is now, for
// scope; a conversation shared before keeps its link and gets the new copy.
func (a *App) ShareSession(agent, session, scope string) (hosttools.ShareState, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return hosttools.ShareState{}, fmt.Errorf("no assistant named %q", agent)
	}
	if session == "" {
		return hosttools.ShareState{}, errors.New("no conversation is open")
	}
	h, err := a.hub(agent)
	if err != nil {
		return hosttools.ShareState{}, err
	}
	transcript, err := h.Transcript(session)
	if err != nil {
		return hosttools.ShareState{}, err
	}
	title, revert := "", ""
	list, _ := h.Sessions()
	for _, s := range list {
		if s.ID == session {
			title, revert = s.Title, s.Revert
			break
		}
	}
	if strings.HasPrefix(title, "New session - ") { // OpenCode's name for one with no title yet
		title = ""
	}
	shared, err := share.Build(transcript.Messages, share.Options{
		Scope: scope, Title: title, Assistant: agent, Revert: revert,
		ReadImage: func(path string) ([]byte, error) {
			data, _, err := readImage(info.Workspace, path)
			return data, err
		},
	})
	if err != nil {
		return hosttools.ShareState{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	return a.toolbox().Share(ctx, session, shared)
}

// SetShareScope changes who may open a shared conversation's link; the copy stays as it was.
func (a *App) SetShareScope(agent, session, scope string) (hosttools.ShareState, error) {
	if _, ok := a.data().Agent(agent); !ok {
		return hosttools.ShareState{}, fmt.Errorf("no assistant named %q", agent)
	}
	if !share.ValidScope(scope) {
		return hosttools.ShareState{}, fmt.Errorf("%q is not someone a conversation can be shared with", scope)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().SetShareScope(ctx, session, scope)
}

// Unshare takes a conversation's link away; its copy on the Portal is deleted.
func (a *App) Unshare(agent, session string) error {
	if _, ok := a.data().Agent(agent); !ok {
		return fmt.Errorf("no assistant named %q", agent)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Unshare(ctx, session)
}
