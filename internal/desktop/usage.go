package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/usage"
)

// What Spark used goes to the EFP Portal's Usage pages (internal/usage):
// each model request's figures, and how often each connector's tool ran and
// each Spark app was opened. Numbers only, never what was said; the demo
// mode reports nothing.

// How often the records are written to disk and sent.
const (
	// A request that ended longer ago than this when Spark first sees it
	// (one of a conversation loaded later) goes without the sign-in: it may
	// have been made before there was one.
	usageMemberWithin = 10 * time.Minute
	usageSaveEvery    = time.Minute
	usageSendEvery    = 5 * time.Minute
	usageFirstSend    = 30 * time.Second // after the start, once the Portal sign-in is read
	usageSendWithin   = 2 * time.Minute
)

// reporting says whether what is used now is recorded: not in the demo mode.
func (a *App) reporting() bool { return a.used != nil && !a.main.Settings().Demo }

// recordCall keeps what one model request of an assistant used.
func (a *App) recordCall(u opencode.Usage) {
	if !a.reporting() {
		return
	}
	took := u.Completed - u.Created
	if took < 0 || u.Created == 0 {
		took = 0
	}
	recent := u.Completed >= time.Now().Add(-usageMemberWithin).UnixMilli()
	a.used.AddCall(usage.Call{
		ID: u.MessageID, Turn: u.Turn, At: u.Completed, MS: took, Model: u.Model,
		Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Output: u.Output, Reasoning: u.Reasoning,
		Cost: u.Cost, Failed: u.Failed,
	}, recent && a.toolbox().SignedIn())
}

// recordRun counts a run of a connector's tool, an assistant's or an app's.
// A request the app refused (the tool off or missing) did not run, and the
// member's test of a connector's card is no use of it.
func (a *App) recordRun(rec hosttools.Record) {
	if a.reporting() && rec.Tool != "" && rec.Exit != hosttools.ExitRefused && rec.Agent != hosttools.TestAgent {
		a.used.Count(usage.KindTool, rec.Tool, rec.Exit != 0)
	}
}

// recordOpen counts an opening of a Spark app from the Portal.
func (a *App) recordOpen(id string) {
	if a.reporting() {
		a.used.Count(usage.KindApp, id, false)
	}
}

// watchUsage keeps the records on disk and sends them now and then.
func (a *App) watchUsage(ctx context.Context) {
	if a.used == nil {
		return
	}
	save := time.NewTicker(usageSaveEvery)
	defer save.Stop()
	send := time.NewTicker(usageSendEvery)
	defer send.Stop()
	first := time.NewTimer(usageFirstSend)
	defer first.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = a.used.Save()
			return
		case <-save.C:
			_ = a.used.Save()
		case <-first.C:
			a.sendUsage(ctx)
		case <-send.C:
			a.sendUsage(ctx)
		}
	}
}

// sendUsage sends what waits to the Portal in use. A report the Portal
// refuses as it is will not be taken later either, so it is dropped.
func (a *App) sendUsage(ctx context.Context) {
	if !a.reporting() {
		return
	}
	m := a.toolbox()
	ask, cancel := context.WithTimeout(ctx, usageSendWithin)
	defer cancel()
	_ = a.used.Flush(ask, func(ctx context.Context, report usage.Report, member bool) error {
		err := m.PostUsage(ctx, report, member)
		var refused *portalapi.Refusal
		if errors.As(err, &refused) && (refused.Code == http.StatusBadRequest || refused.Code == http.StatusRequestEntityTooLarge || refused.Code == http.StatusUnprocessableEntity) {
			return fmt.Errorf("%w: %v", usage.ErrRefused, err)
		}
		return err
	})
	_ = a.used.Save()
}
