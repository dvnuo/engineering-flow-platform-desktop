# Plan and Build modes

The segmented **Build | Plan** switch below the composer (`Shift+Tab`) selects
OpenCode's primary agent for the next message in the conversation. New
conversations default to **Build**.

- **Plan** explores with discovery tools, writes or updates a plan Markdown file
  under `/workspace/.opencode/plans/`, and automatically opens Spark's **Plan
  Review** side panel. Source edits outside `.opencode/plans/*.md` are denied.
- **Build** implements changes with the sandbox's configured permissions.

## Interactive Plan Review & Editor (Side Panel)

When a Plan turn produces a plan (whether written to `.opencode/plans/*.md`,
submitted with `plan_exit`, or returned as structured Markdown in the reply),
Spark automatically opens the **Preview** side panel in **Plan Review** mode and
shows an **Open Plan Review** card on the turn:

- **Review view**: Renders formatted Markdown and Mermaid diagrams split into
  sections. Click **+ Add note** on any section or select text in the plan to
  attach targeted change requests.
- **Edit view**: Provides a direct Markdown editor backed by
  `/workspace/.opencode/plans/<file>.md` (`SavePlan`), so edits made in Spark are
  immediately visible to OpenCode inside `/workspace`.
- **Approve & Build**: Saves any pending edits to the plan file, switches the
  conversation from **Plan** to **Build**, answers `plan_exit` (or sends the
  approval prompt with any implementation notes), and starts implementation.
- **Request changes**: Saves any direct file edits and sends section notes and
  overall feedback back to the **Plan** agent to revise the plan.

## Verification

```bash
go test ./internal/opencode ./internal/chat ./internal/desktop
node --test tools/smoke/chat-mode.test.mjs
```

In `frontend/`, run `npm run typecheck`. In the desktop app, select Plan,
request a plan, then select Build and request implementation. Reopen the
conversation and check the mode, and queue a Plan message before changing
the selector to Build to confirm that the queued message stays in Plan.
