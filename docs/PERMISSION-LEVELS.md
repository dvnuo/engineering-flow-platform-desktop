# Permission levels and plans

Each conversation has a permission level: how much its assistant does before
it asks the member, as in Claude Code. The picker beside the model under the
message box shows it; `Shift+Tab` goes to the next one. A new conversation
starts at **Auto**. The picker lists the levels in the order below, Auto
first, and `Shift+Tab` goes through them in that order.

| Level | Changes to files | Commands | Web, folders outside the project | Subagents |
| --- | --- | --- | --- | --- |
| Auto | run | read-only ones run; Spark's check decides the rest | web runs; folders ask, Spark's check decides | no |
| Ask | ask | read-only ones run; the rest ask | ask | no |
| Accept edits | run | read-only ones run; the rest ask | ask | no |
| Plan | the plan file only (OpenCode's plan agent) | read-only ones run; the rest ask | ask | no |
| Bypass | run | run | run | yes |

Read-only commands are `ls`, `pwd`, `cat`, `head`, `tail`, `wc`, `grep`, `rg`,
`tree`, `stat`, `file`, `du`, `df`, `which`, `find`, and `git status`, `diff`,
`log`, `show`, `blame`, `ls-files`, `rev-parse` and `grep`. A line that
writes to a file (`>`), and `find` with `-delete`, `-exec`, `-ok`, `-fprint`
or `-fls`, is not read only.

## The company's rules come first

The sandbox's configuration (the company's managed rules in
`/etc/opencode`) says what OpenCode allows, asks for and denies. No level
lets through what it asks for or denies, Bypass included:

- Spark gives a conversation its level as rules of the session's own, which
  OpenCode reads after the agent's. Each of Spark's rules is held to what the
  agent's own rules say of the same thing: the stricter of the two (deny,
  then ask, then allow). The configuration's asks and denies for named
  commands come again after Spark's rules, so that a broad rule of Spark's
  cannot cover them.
- A request the configuration asks for goes to the member, with no
  **Always**, and the card says so. Spark's check never answers it.
- At Bypass the configuration's rules follow whole: the conversation does
  just what the sandbox's configuration says.
- When Spark cannot read the agent's rules (`GET /agent`), it gives the
  conversation no rules of its own, and the configuration alone decides.

OpenCode adds a session's rules to those it has and takes none away; the
last rule that matches decides. So every level says something of each
permission any level touches (`edit`, `bash`, `webfetch`, `websearch`,
`external_directory`, `task`), and the level set last decides. Spark keeps
the level, what was allowed always, and a mark of the rules it gave in the
session's metadata (`spark`); it gives the rules again when the mark no
longer fits, such as after the sandbox's configuration changed.

## Auto: Spark's check

At Auto a request that only Spark's rules ask for goes first to a check, as
Claude Code's auto mode does. A small model reads the member's last six
messages in the conversation and the action, and answers one of:

- **allow**: the action runs.
- **block**: the action is refused, and the agent is told why and to go on
  another way or ask the member. The turn goes on. A refusal answers every
  other request of the same session too, so while another request of the
  session waits, Spark puts this one to the member instead.
- **ask**: the request goes to the member, with what the check said.

The check reads nothing that tools gave back, so a file or a page that tells
the agent to do something cannot talk it into it. It has 45 seconds; a check
that fails or does not answer leaves the request to the member, and so does
every request after three refused in a row, until the member answers one.

The check writes its reason in the language the member reads Spark in
(English, Simplified Chinese, or Traditional Chinese as written in Hong
Kong), and what the agent is told of a refusal is in that language too: the
member sees the reason on the request, and the agent's next words follow
it.

The check runs as OpenCode's hidden agent `spark-judge`, with no tools, in a
session under the conversation's that is removed afterwards. Its model:

1. For a GPT model, the provider's newest plain luna (`gpt-6-luna`, not a
   tier of it such as `gpt-6-luna-flex`, which a provider may list and
   refuse).
2. Else the configuration's `small_model`.
3. Else a small model (`nano`, `mini`, `flash`, `lite`, `haiku`, `small` in
   its name) of the provider of the conversation's model.
4. Else the conversation's model.

## Always

**Always** on a request allows what it names (OpenCode's own patterns for
it, such as `git push *`) in this conversation from now on. Spark keeps it
in the conversation's rules and tells OpenCode "once": OpenCode would keep
"always" for every conversation of the assistant until it starts again, and
over what the configuration asks for. An errand's conversation offers no
**Always**.

## Changing the level

A change holds from the agent's next step, also in a turn that runs. A
request that waits for the member and that the new level allows is allowed
at once. Messages go to OpenCode's plan agent at Plan and to its build agent
at the other levels. When OpenCode switches the agent itself, the level
follows: an approved `plan_exit` takes the conversation to Auto, and a switch
to the plan agent takes it to Plan.

An errand's conversation keeps the rules Spark gave it when it began (see
[The main assistant](MAIN-ASSISTANT.md#errands)) and has no level. The main
assistant's conversation keeps its own rule after its level's: it starts no
subagents. Scheduled runs go at the conversation's level.

## Plans

At Plan, OpenCode's plan agent looks around and writes a plan Markdown file:
in `/workspace/.opencode/plans/` when the project is a git repository, else
in its data folder, which Spark links to the same place. Git ignores the
plans folder. Plans OpenCode had in its data folder move into the project.

When a plan comes in while its conversation is open (a file in
`.opencode/plans/`, `plan_exit`, or a reply that reads as a plan), Spark opens
the **Preview** panel in **Plan Review** and shows an **Open Plan Review**
card on the turn. A conversation opened with a plan does not open the panel.

- **Review**: the plan in sections. **+ Add note** on a section, or select
  text, to ask for a change, replace or remove it.
- **Edit**: the plan file itself (`SavePlan`). A plan that came as a reply is
  kept in a file of its turn, `ses_<conversation>-<message>.md`.
- **Approve & Build**: saves the plan, sets the plan's conversation to Auto,
  and answers `plan_exit` or, with notes or edits, sends the approval with
  them.
- **Request changes**: saves the plan, sets the plan's conversation to Plan,
  and sends the notes for the plan agent to revise it.

Both act on the plan's own conversation, whichever the window shows. Spark
removes its own plan files (`ses_*.md`) after a week and keeps at most 20;
OpenCode's plan files are the member's and stay.
