package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"engineering-flow-platform-spark/internal/opencode"
)

// ErrOwnRules refuses a level for a conversation that keeps the rules Spark
// gave it when it began (an errand's, Hub.Once).
var ErrOwnRules = errors.New("this conversation keeps the rules it began with: its permission level cannot be changed")

// LevelOf is a conversation's permission level: the one last set for it, or
// DefaultLevel. "" for a conversation that keeps rules of its own.
func (h *Hub) LevelOf(sessionID string) Level {
	if h.once(sessionID) {
		return ""
	}
	h.mu.Lock()
	set := h.tops[sessionID].Level
	h.mu.Unlock()
	if l, err := ParseLevel(set); err == nil && l != "" {
		return l
	}
	return DefaultLevel
}

// baseRules are the rules of OpenCode's agent of that name, as the sandbox's
// configuration and OpenCode's own make them: what no level of Spark's lets
// through. They are read once a connection.
func (h *Hub) baseRules(ctx context.Context, agent string) ([]opencode.Rule, error) {
	h.mu.Lock()
	all := h.base
	h.mu.Unlock()
	if all == nil {
		read, err := h.oc.AgentRules(ctx)
		if err != nil {
			return nil, err
		}
		h.mu.Lock()
		h.base, all = read, read
		h.mu.Unlock()
	}
	rules, ok := all[agent]
	if !ok {
		return nil, fmt.Errorf("OpenCode has no agent named %s", agent)
	}
	return rules, nil
}

// applyLevel gives a conversation the rules of level l ("" for the one it
// has) when it does not have them yet, and keeps the level in the session's
// metadata, where every window and every later run finds it. It says which
// OpenCode agent the conversation's messages go to: "" for a conversation
// that keeps rules of its own, which levels leave alone. When the agent's
// own rules cannot be read the conversation is given no rules of Spark's:
// it then does what the sandbox's configuration says, which no level would
// loosen.
func (h *Hub) applyLevel(ctx context.Context, sessionID string, l Level) (string, error) {
	if h.once(sessionID) {
		return "", nil
	}
	if l == "" {
		l = h.LevelOf(sessionID)
	}
	base, err := h.baseRules(ctx, l.Agent())
	if err != nil {
		return l.Agent(), nil
	}
	h.mu.Lock()
	info, known := h.tops[sessionID]
	h.mu.Unlock()
	if !known {
		if info, err = h.oc.Session(ctx, sessionID); err != nil {
			return "", err
		}
	}
	return l.Agent(), h.giveRules(ctx, info, l, base, info.Always)
}

// giveRules gives a conversation the rules of level l with what the member
// allowed in it (always), unless it has them already.
func (h *Hub) giveRules(ctx context.Context, info opencode.Session, l Level, base, always []opencode.Rule) error {
	var extra []opencode.Rule
	if h.Extra != nil {
		extra = h.Extra(info.ID)
	}
	rules := RulesFor(l, base, always, extra)
	mark := rulesMark(rules)
	if info.Level == string(l) && info.RulesMark == mark && slices.Equal(info.Always, always) {
		return nil
	}
	if _, err := h.oc.SetSessionRules(ctx, info.ID, rules); err != nil {
		return err
	}
	if err := h.oc.SetSparkMeta(ctx, info.ID, opencode.SparkMeta{Level: string(l), Always: always, Rules: mark}); err != nil {
		return err
	}
	info.Level, info.Always, info.RulesMark = string(l), always, mark
	h.mu.Lock()
	if old, ok := h.tops[info.ID]; ok {
		old.Level, old.Always, old.RulesMark = info.Level, info.Always, info.RulesMark
		h.tops[info.ID] = old
		info = old
	}
	h.mu.Unlock()
	if info.ParentID == "" {
		h.emit(EvSession, SessionUpdate{Agent: h.name, Session: info})
	}
	return nil
}

// Reapply gives a conversation its level's rules again, as they are now:
// for one whose other rules (Extra) changed.
func (h *Hub) Reapply(sessionID string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	h.mu.Lock()
	if info, ok := h.tops[sessionID]; ok {
		info.RulesMark = ""
		h.tops[sessionID] = info
	}
	h.mu.Unlock()
	_, err = h.applyLevel(ctx, sessionID, "")
	return err
}

// SetLevel changes a conversation's permission level. It holds from the
// agent's next step. A request waiting for the member that the new level
// allows is allowed at once.
func (h *Hub) SetLevel(sessionID, level string) error {
	l, err := ParseLevel(level)
	if err != nil {
		return err
	}
	if l == "" {
		return errors.New("no permission level named")
	}
	if h.once(sessionID) {
		return ErrOwnRules
	}
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	if _, err := h.applyLevel(ctx, sessionID, l); err != nil {
		return err
	}
	h.allowWaiting(ctx, sessionID, l)
	return nil
}

// allowWaiting allows the requests waiting in a conversation that its
// level, now l, lets through.
func (h *Hub) allowWaiting(ctx context.Context, root string, l Level) {
	base, err := h.baseRules(ctx, l.Agent())
	if err != nil {
		return
	}
	h.mu.Lock()
	always := h.tops[root].Always
	var waiting []opencode.Permission
	for _, p := range h.permissions {
		if p.root == root && !p.ByBase {
			waiting = append(waiting, p.Permission)
		}
	}
	h.mu.Unlock()
	var extra []opencode.Rule
	if h.Extra != nil {
		extra = h.Extra(root)
	}
	rules := RulesFor(l, base, always, extra)
	for _, p := range waiting {
		if allows(p, base, rules) {
			_ = h.ReplyPermission(p.ID, "once")
		}
	}
}

// allows says whether OpenCode would let the request through under the
// agent's rules (base) and the conversation's (rules).
func allows(p opencode.Permission, base, rules []opencode.Rule) bool {
	patterns := p.Patterns
	if len(patterns) == 0 {
		patterns = []string{"*"}
	}
	for _, pattern := range patterns {
		if Evaluate(p.Tool, pattern, base, rules) != "allow" {
			return false
		}
	}
	return true
}

// allowAlways keeps what the member allowed "always" for this conversation
// alone: OpenCode would keep it for the whole assistant (Hub.Once). The
// request's own patterns for the future (opencode.Permission.Always), or
// those it asked for, are allowed in the conversation's rules from now on,
// held, as all of them are, to the agent's own.
func (h *Hub) allowAlways(ctx context.Context, p pending) error {
	patterns := p.Always
	if len(patterns) == 0 {
		patterns = p.Patterns
	}
	if len(patterns) == 0 || p.Tool == "" {
		return nil
	}
	l := h.LevelOf(p.root)
	base, err := h.baseRules(ctx, l.Agent())
	if err != nil {
		return err
	}
	h.mu.Lock()
	info, known := h.tops[p.root]
	h.mu.Unlock()
	if !known {
		if info, err = h.oc.Session(ctx, p.root); err != nil {
			return err
		}
	}
	always := slices.Clone(info.Always)
	for _, pattern := range patterns {
		r := opencode.Rule{Permission: p.Tool, Pattern: pattern, Action: "allow"}
		if !slices.Contains(always, r) {
			always = append(always, r)
		}
	}
	return h.giveRules(ctx, info, l, base, always)
}

// followAgent changes a conversation's level when OpenCode switched its
// agent by itself: the plan agent's plan_exit, approved, sends the next
// message to the build agent, and the conversation goes to DefaultLevel; a
// switch to the plan agent (plan_enter, another client) takes it to
// LevelPlan. Spark's own messages go to the agent of the level they were
// sent at, which changes nothing.
func (h *Hub) followAgent(sessionID, agent string) {
	if h.once(sessionID) {
		return
	}
	switch l := h.LevelOf(sessionID); {
	case agent == "build" && l == LevelPlan:
		_ = h.SetLevel(sessionID, string(DefaultLevel))
	case agent == "plan" && l != LevelPlan:
		_ = h.SetLevel(sessionID, string(LevelPlan))
	}
}
