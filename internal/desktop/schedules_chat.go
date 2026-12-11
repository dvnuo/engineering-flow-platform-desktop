package desktop

// efp schedule: an assistant sets up a scheduled conversation from the chat,
// the way the member asks for one ("every morning, sum up yesterday's Jira").
// What it adds is a proposal: it is off, shows as a card in the conversation
// it was proposed from (and in Scheduled), and switches on only when the
// member confirms it there. Its runs can reply in that conversation, which
// keeps what was said before, or each start their own. The assistant sees and
// changes only its own scheduled conversations, never an app's tasks.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/schedule"
)

const evScheduleProposed = "schedules:proposed" // {agent, session, id}: the assistant proposed a schedule

const scheduleHelp = `efp schedule: have Spark send you a prompt later, or again and again, on the
member's computer: "every morning sum up yesterday's Jira", "remind me at 5pm",
"check the build every 10 minutes until it is done". This is the only way to
schedule anything for the member: never use crontab, at, Windows Task Scheduler,
sleep loops or background jobs, which do not run or do not reach the chat.

  efp schedule add "<what to ask>" --when "<when>" [options]
      proposes a schedule. It does nothing until the member confirms it on the
      card Spark shows in this conversation; tell them so, and do not add it again.
      The prompt can also come from standard input (add - --when ...).
      --when "<when>"      when it runs, one of:
` + schedule.WhenHelp + `
      --name "<name>"      a short name (default: the prompt's first line)
      --reply here|new     here (the default): each run sends the prompt into this
                           conversation, which keeps what was said before; new: each
                           run starts a conversation of its own, so the prompt must
                           say everything it needs
      --file <path>        a file of /workspace to send with it (repeat for more)
      --quiet              do not notify the member when a run is done
      --replaces <id>      the schedule this one takes the place of: it is removed
                           once the member confirms (to change one)
  efp schedule list        your scheduled conversations and when they run next
  efp schedule show <id>   one of them, with its prompt and its last runs
  efp schedule pause <id>  switch it off
  efp schedule resume <id> ask the member to switch it on again: like a new
                           proposal, it waits for them to confirm it on its card
  efp schedule remove <id> delete it (or withdraw a proposal)
  pause, resume, remove and --replaces work on the schedules set up from the
  chat; one the member made in Scheduled is theirs to change there.

Times are Hong Kong time. A run waits while the member is working in the
conversation it replies in. Write the prompt as the member would ask it on the
day: each run is told the date and time it was sent.`

// scheduleBuiltin is efp schedule for an assistant.
func (a *App) scheduleBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "schedule", ViaEntry: true,
			About: "have Spark send you a prompt later or again and again (a summary each morning, a reminder, a check until done); " +
				"the member confirms it. Use it whenever they ask for something on a schedule: never crontab, at, Task Scheduler, " +
				"sleep loops or background jobs (`efp schedule --help`)",
		},
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			if len(call.Args) == 0 || call.Args[0] == "help" || call.Args[0] == "--help" || call.Args[0] == "-h" {
				_, _ = io.WriteString(call.Stdout, scheduleHelp+"\n")
				return 0
			}
			out, err := a.scheduleCommand(ctx, agent, call)
			if out != "" {
				if !strings.HasSuffix(out, "\n") {
					out += "\n"
				}
				_, _ = io.WriteString(call.Stdout, out)
			}
			if err != nil {
				fmt.Fprintf(call.Stderr, "efp schedule %s: %v\n", call.Args[0], err)
				return 1
			}
			return 0
		},
	}
}

// scheduleArgs are the words of a command and its options, which may repeat.
type scheduleArgs struct {
	words []string
	flags map[string][]string
}

func (p scheduleArgs) one(name string) string {
	if v := p.flags[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

func (p scheduleArgs) has(name string) bool { _, ok := p.flags[name]; return ok }

// parseScheduleArgs reads the arguments; valued names the options followed by
// a value, plain the ones that stand alone. Any other is refused.
func parseScheduleArgs(list []string, valued, plain []string) (scheduleArgs, error) {
	out := scheduleArgs{flags: map[string][]string{}}
	for i := 0; i < len(list); i++ {
		arg := list[i]
		if arg == "--" {
			out.words = append(out.words, list[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "--") || len(arg) == 2 {
			out.words = append(out.words, arg)
			continue
		}
		name, value, has := strings.Cut(arg[2:], "=")
		switch {
		case contains(valued, name):
			if !has {
				if i+1 >= len(list) {
					return out, fmt.Errorf("--%s needs a value", name)
				}
				i++
				value = list[i]
			}
		case contains(plain, name):
			if has {
				return out, fmt.Errorf("--%s takes no value", name)
			}
		default:
			return out, fmt.Errorf("there is no option --%s here; --help lists them", name)
		}
		out.flags[name] = append(out.flags[name], value)
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (a *App) scheduleCommand(ctx context.Context, agent string, c hosttools.BuiltinCall) (string, error) {
	sub, rest := c.Args[0], c.Args[1:]
	if _, ok := a.data().Agent(agent); !ok {
		return "", errors.New("the assistant is gone")
	}
	switch sub {
	case "add":
		p, err := parseScheduleArgs(rest, []string{"when", "name", "reply", "file", "replaces"}, []string{"quiet"})
		if err != nil {
			return "", err
		}
		return a.proposeSchedule(ctx, agent, c, p)
	case "list":
		if len(rest) > 0 {
			return "", errors.New("efp schedule list takes nothing more")
		}
		return a.listOwnSchedules(agent), nil
	case "show", "pause", "resume", "remove":
		if len(rest) != 1 {
			return "", fmt.Errorf("name one schedule: efp schedule %s <id> (efp schedule list shows them)", sub)
		}
		s, err := a.ownSchedule(agent, rest[0], sub != "show")
		if err != nil {
			return "", err
		}
		switch sub {
		case "show":
			return describeSchedule(s, true), nil
		case "remove":
			if err := a.RemoveSchedule(s.ID); err != nil {
				return "", err
			}
			if s.Proposed {
				return fmt.Sprintf("Withdrew the proposal %s.", s.ID), nil
			}
			return fmt.Sprintf("Removed %s %q. The conversations of its runs stay.", s.ID, s.Name), nil
		default:
			if s.Proposed {
				return "", errors.New("the member has not confirmed it yet: it is off until they do")
			}
			on := sub == "resume"
			if s.On == on {
				return fmt.Sprintf("%s is %s already.", s.ID, map[bool]string{true: "on", false: "off"}[on]), nil
			}
			if on {
				// Switching on is the member's: it is a proposal again, on its card.
				return a.proposeAgain(agent, s)
			}
			s.On = false
			if _, err := a.SaveSchedule(s); err != nil {
				return "", err
			}
			return fmt.Sprintf("Switched %s %q off.", s.ID, s.Name), nil
		}
	}
	return "", errors.New("there is no such command; efp schedule --help lists them")
}

// ownSchedule is one of the assistant's own scheduled conversations; to
// change, one set up from the chat (or still a proposal): what the member made
// in Scheduled is theirs to change there.
func (a *App) ownSchedule(agent, id string, change bool) (schedule.Schedule, error) {
	s, ok := a.data().Schedule(strings.TrimSpace(id))
	if !ok || s.Agent != agent || s.App != "" {
		return schedule.Schedule{}, fmt.Errorf("you have no schedule %q; efp schedule list shows yours", id)
	}
	if change && !s.Chat && !s.Proposed {
		return schedule.Schedule{}, fmt.Errorf("the member made %s in Spark's Scheduled view: only they change it there", s.ID)
	}
	return s, nil
}

// proposeAgain makes a schedule that is off a proposal again: the member
// switches it on with its card.
func (a *App) proposeAgain(agent string, s schedule.Schedule) (string, error) {
	changed := false
	if _, _, err := a.data().UpdateSchedule(s.ID, func(x *schedule.Schedule) bool {
		changed = !x.On && !x.Proposed
		x.Proposed = x.Proposed || changed
		if changed {
			x.Unend() // resumed: a proposal again, not over
		}
		return changed
	}); err != nil {
		return "", err
	}
	if !changed {
		return "", errors.New("it is gone or changed meanwhile; efp schedule show says how it stands")
	}
	a.emitSchedules()
	a.emit(evScheduleProposed, map[string]string{"agent": agent, "session": s.Origin, "id": s.ID})
	if s.Origin == "" {
		w := a.words()
		a.notify(fmt.Sprintf(w.proposedTitle, a.shownNameOf(agent)), fmt.Sprintf(w.proposedBody, s.Name), agent, "")
	}
	return fmt.Sprintf("Asked the member to switch %s %q on again: it stays off until they confirm it on its card. Tell them that in one sentence.", s.ID, s.Name), nil
}

// proposeSchedule adds a schedule the member has to confirm.
func (a *App) proposeSchedule(ctx context.Context, agent string, c hosttools.BuiltinCall, p scheduleArgs) (string, error) {
	prompt := ""
	switch {
	case len(p.words) > 1:
		return "", errors.New(`give the prompt as one argument, in quotes: efp schedule add "<what to ask>" --when "..."`)
	case len(p.words) == 1 && p.words[0] != "-":
		prompt = p.words[0]
	case c.Stdin != nil:
		data, err := io.ReadAll(io.LimitReader(c.Stdin, schedule.MaxPrompt+1))
		if err != nil {
			return "", err
		}
		prompt = string(data)
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New(`say what to ask: efp schedule add "<what to ask>" --when "..."`)
	}
	if !p.has("when") {
		return "", errors.New(`say when, such as --when "first-use from 08:00" or --when "daily 09:00"`)
	}
	rule, err := schedule.ParseWhen(p.one("when"))
	if err != nil {
		return "", err
	}
	reply := strings.ToLower(p.one("reply"))
	if reply == "" {
		reply = "here"
	}
	if reply != "here" && reply != "new" {
		return "", errors.New("--reply takes here or new")
	}
	var files []schedule.File
	for _, f := range p.flags["file"] {
		host, ok := c.Host(f)
		if !ok {
			return "", fmt.Errorf("%s is not in /workspace", f)
		}
		if _, err := os.Stat(host); err != nil {
			return "", fmt.Errorf("%s is not there", c.Guest(host))
		}
		files = append(files, schedule.File{Path: c.Guest(host)})
	}
	replaces := strings.TrimSpace(p.one("replaces"))
	if replaces != "" {
		if _, err := a.ownSchedule(agent, replaces, true); err != nil {
			return "", err
		}
	}

	origin := a.commandConversation(ctx, agent)
	s := schedule.Schedule{
		Name: p.one("name"), Agent: agent, Prompt: prompt, Files: files, Rule: rule,
		Notify: !p.has("quiet"), Chat: true, Proposed: true, Origin: origin, Replaces: replaces,
	}
	if reply == "here" {
		if origin == "" {
			return "", errors.New("Spark could not tell which conversation this was run from; use --reply new, and make the prompt say everything it needs")
		}
		s.Session = origin
	}
	s, err = schedule.Clean(s)
	if err != nil {
		return "", err
	}
	now := time.Now()
	if rule.Kind != schedule.Watch && schedule.Next(s.Rule, now).IsZero() {
		return "", errors.New("that time has passed")
	}
	s.ID, s.Created, s.Last = newScheduleID(), now, now
	if err := a.data().PutSchedule(s); err != nil {
		return "", err
	}
	a.emitSchedules()
	a.emit(evScheduleProposed, map[string]string{"agent": agent, "session": origin, "id": s.ID})
	w := a.words()
	if origin == "" {
		a.notify(fmt.Sprintf(w.proposedTitle, a.shownNameOf(agent)), fmt.Sprintf(w.proposedBody, s.Name), agent, "")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Proposed schedule %s %q: %s; ", s.ID, s.Name, schedule.Describe(s.Rule))
	if s.Session != "" {
		b.WriteString("each run replies in this conversation.\n")
	} else {
		b.WriteString("each run starts a conversation of its own.\n")
	}
	if origin != "" {
		b.WriteString("It does nothing until the member confirms it on the card Spark shows in this conversation. ")
	} else {
		b.WriteString("It does nothing until the member confirms it in Spark's Scheduled view (Spark notified them). ")
	}
	b.WriteString("Tell them that in one sentence; do not add it again.")
	if s.Rule.Kind == schedule.FirstUse {
		b.WriteString(" It runs when Spark is running: the member can have Spark start when they sign in to the computer (Settings).")
	}
	return b.String(), nil
}

// commandConversation is the conversation the command was run from: the one
// whose shell command running now is efp schedule. "" when Spark cannot tell
// (none, or more than one at once).
func (a *App) commandConversation(ctx context.Context, agent string) string {
	h, err := a.hub(agent)
	if err != nil {
		return ""
	}
	// The tool's start may reach Spark a moment after the command does.
	for range 10 {
		switch found := h.Running("efp schedule"); len(found) {
		case 1:
			return found[0]
		case 0:
		default:
			return ""
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(200 * time.Millisecond):
		}
	}
	return ""
}

// listOwnSchedules lists the assistant's scheduled conversations.
func (a *App) listOwnSchedules(agent string) string {
	var b strings.Builder
	for _, s := range a.data().Schedules() {
		if s.Agent != agent || s.App != "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(describeSchedule(s, false))
	}
	if b.Len() == 0 {
		return "You have no scheduled conversations. efp schedule add proposes one."
	}
	return b.String()
}

// describeSchedule says what a schedule is, for the assistant.
func describeSchedule(s schedule.Schedule, whole bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", s.ID, s.Name)
	state := "off"
	switch {
	case s.Proposed:
		state = "waiting for the member to confirm it"
	case s.On:
		state = "on"
	}
	where := "a new conversation each run"
	if s.Session != "" {
		where = "the conversation it was set up in"
		if s.Session != s.Origin {
			where = "conversation " + s.Session
		}
	}
	fmt.Fprintf(&b, "    %s; %s; replies in %s\n", state, schedule.Describe(s.Rule), where)
	if line := nextLine(ScheduleView{Schedule: s, Next: schedule.Upcoming(s, time.Now())}); line != "" {
		fmt.Fprintf(&b, "    %s\n", line)
	}
	runs := s.Runs
	if !whole && len(runs) > 1 {
		runs = runs[:1]
	}
	for _, r := range runs {
		fmt.Fprintf(&b, "    run %s: %s", r.Started.In(schedule.Zone).Format("2006-01-02 15:04"), r.Outcome)
		if r.Why != "" {
			fmt.Fprintf(&b, " (%s)", r.Why)
		}
		if r.Error != "" {
			fmt.Fprintf(&b, ": %s", r.Error)
		}
		b.WriteString("\n")
	}
	if whole {
		fmt.Fprintf(&b, "    prompt:\n%s\n", indent(s.Prompt, "      "))
		for _, f := range s.Files {
			fmt.Fprintf(&b, "    file: %s\n", f.Path)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// nextLine says when a schedule runs next, "" when it does not.
func nextLine(v ScheduleView) string {
	switch {
	case v.Proposed:
		return ""
	case v.Next.IsZero():
		return ""
	case v.Rule.Kind == schedule.FirstUse && !v.Next.After(time.Now()):
		return "next: as soon as the member is at the computer"
	}
	return "next: " + v.Next.In(schedule.Zone).Format("2006-01-02 15:04 Mon") + " (Hong Kong time)"
}

func indent(text, by string) string {
	return by + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n"+by)
}
