# Scheduled conversations

**Scheduled** in the rail, there for everyone (no Portal sign-in needed),
holds prompts Spark sends to an assistant by itself. Each run opens a new
conversation with that assistant, named `<name> · MM-DD HH:MM` before its
first message (OpenCode keeps a name given that early) and marked with a
clock in the list of conversations, or sends the prompt into the
conversation the schedule was set up in (**Replies in**, below). It runs on this computer, in the
assistant's project folder, with its connectors and tools on this PC, and
with its model and thinking level as they are at the time, unless the
schedule names its own (More options).

Files can go with the prompt (**Attach files**, **Attach folder**), as with a
message: a file from outside the project folder is copied into its `uploads`
folder when picked, and each run's first message ends with the list of them,
as the message box puts it. They belong to the assistant's project, so
picking another assistant clears them; a run whose file is gone fails and
says which.

**Contents** ([all documents](../README.md#documentation))

- [Set up from a conversation](#set-up-from-a-conversation)
- [A schedule's settings](#a-schedules-settings)
- [Runs, notices and the background](#runs-notices-and-the-background)

## Set up from a conversation

**From a conversation.** The member asks for it in the chat ("every morning
after I start the computer, sum up yesterday's Jira and Confluence") and the
assistant runs `efp schedule add "<prompt>" --when "<when>"`, one of Spark's
own commands (`internal/desktop/schedules_chat.go`, like `efp app` and
`efp browser`; it needs no Portal sign-in). The tools instructions tell the
assistant that this is the only way to schedule anything for the member:
never crontab, `at`, Task Scheduler, sleep loops or background jobs, which do
not run on Windows or never reach the chat. What it adds is a *proposal*: off,
shown as a card under the assistant's reply in that conversation and as
*Waiting for you to confirm* in Scheduled, with the prompt, when it runs and
where it replies. **Confirm** switches it on as it is; **Change…** opens it in
Scheduled, where saving it confirms it; **Decline** removes it. Spark notifies
the member when it cannot tell which conversation the command came from, and
the assistant cannot run a proposal or switch it on. `--when` takes
`first-use [from HH:MM] [weekdays|mon,wed]`, `daily HH:MM`,
`weekdays HH:MM`, `weekly mon,thu HH:MM`, `every 2h [from HH:MM]`,
`once YYYY-MM-DD HH:MM`, `cron <5 fields>` or
`watch [every 10m] [for 12h]` (`when.go`); `--reply new` makes each run start
its own conversation, `--file` sends a file of the project, `--quiet` tells
the member only of failures, and `--replaces <id>` changes one: the old one
goes when the new one is confirmed. `efp schedule list` and `show` see the
assistant's own conversation schedules, never another assistant's or an
app's task; `pause`, `remove` and `--replaces` change only those it set up
from the chat (what the member made in Scheduled is theirs to change there),
and `resume` makes one a proposal again, which the member confirms on its
card: the assistant never switches a schedule on. Spark finds the
conversation the command came from as the one whose running shell command is
`efp schedule` (`chat.Hub.Running`); the command does not wait for the member,
so the shell's own time limit never cuts it off. Once confirmed, the card
becomes a line at the end of the conversation that says when it runs and
opens it.

**When a schedule is over.** Spark switches a schedule off by itself when
nothing is to come, and records when and why (`ended`, `endedWhy`): `done`
when a watch's check says it is over, `once` when a schedule for once came
due and was dealt with, and `limit` when a watch's hours ran out before it
was over. Every other switch-off is a pause: the member or `efp schedule
pause` switching it off, a watch whose run failed or ran past its limit, and
a watch whose run Spark left when it ended, which the member starts again by
hand. Switching a schedule on, in the form, by starting a watch by hand or by
confirming it after `efp schedule resume`, clears both; a schedule saved
before 0.63.0 loads as not ended, except a schedule for once that is off,
ran and whose time has passed, which is marked `once` as the list is read. In the conversation a schedule that is on
keeps its line, a paused one reads *Paused* with **Resume**, which switches
it on as the toggle in Scheduled does, and one that ended leaves the end of
the conversation: it is a quiet row among the messages at the time it ended
(*Follow-up ended: ..., done 12/9, 13:59*), with **Open** for it in
Scheduled. The rows are the page's own (`frontend/src/scheduleNotes.ts`);
nothing is added to the conversation the model sees. A schedule the assistant
set up from the chat is removed a week after it ended (`endedKeep`), when
Spark starts and then at most once an hour; what the member made in
Scheduled, and what is paused or proposed, is never removed.

**A run's message in the conversation.** The message Spark sends for a run,
its prompt or a watch's next check, carries a mark in its text part's
metadata (`sparkSchedule`: the schedule's id, the run's id and its name;
`opencode.MarkSchedule`), which the model never receives: it reads the same
text as without it. The conversation draws such a message as an event row,
not as the member's bubble: *Scheduled follow-up “release-build #490” · run 3
· 12/9, 14:29*, the number counting the schedule's messages in that
conversation; a click shows the text that was sent. A message sent before
0.63.0 is told by its text: a paragraph of its own that is the line under a
scheduled prompt in one of the three languages, after the prompt, followed
by nothing but a watch's brief and the attached files; or, after such a run,
a watch's check in its fixed words. A message of the member's that only
looks like one (the line alone, quoted, with words after it, with another
time) stays theirs. For undo, recall and share the row is the member's
message, as an errand's outcome is, and it has no Regenerate. A watch's
checks that found it still waiting (`[WAITING]`) fold into one row when two
or more come one after another: *Checked 5 times, latest 12/9, 14:49, still
waiting*, which opens to each run and its reply. A check that said it is
over, one with no mark (news), the member's message, another schedule's run
and the row of a schedule that ended break a fold, and the latest check of
a watch still going stays shown. The reply to a run is drawn without the
`[DONE]` or `[WAITING]` mark at the start or end of its first and last
lines; what is stored and what the model reads keep it. A conversation in
its own window does not load the schedules (that process does not run them):
it shows no notes, and never folds a watch's latest check. The *Follow-up
ended* row comes after the last run. All of this is the page's (`frontend/src/scheduleNotes.ts`).

## A schedule's settings

**Replies in**: the conversation it was set up in (the default for one made
from the chat), which keeps what was said before, or a new conversation each
run. A run that replies in a conversation sends the prompt there with a line
saying which schedule sent it and when, in the member's language; it waits
(up to 30 minutes, then is skipped, *you were still working in its
conversation*) while that conversation is busy or waits for the member,
letting the computer sleep meanwhile and sending nothing if the schedule is
removed or switched off; a conversation the member deleted makes the runs
start their own from then on. The prompt begins a turn of its own or is not
sent: the look at the conversation and the message are one step
(`chat.Hub.SendFor`, `chat.ErrInTurn`), so the member's message that comes
in between, or the prompt of another schedule due in the same minute, has
its turn first and the run waits for it to end. A watch's later checks wait
the same way, for as long as to the check after them at most; one that
cannot get in is left out and the watch looks again at the next. And the
run refuses what a turn asks (**Asks: refuse**), and stops it at the limit,
only while the turn is its own: once the member has spoken into it, what it
asks waits for them, and the limit ends the run, not the turn. A run's turn
is over when the next turn of the conversation begins at another word,
though the run did not look in between: the member's message, or another
schedule's prompt, sent the moment the run's turn ended. What that turn
asks, works and replies is not the run's, and the run does not tell of it.
The run reads its own end from how the conversation stood when the next
turn began (`chat.Standing.Before`): the reply, a watch's `[DONE]` or
`[WAITING]` line, or a failure. When the member spoke into the run's turn
and theirs was the last message sent into it, and the next turn began
before the run looked, the run has no reply of its own to read: it is over
with none, and a watch counts that check as not over, with no status. When
the run looks first, it reads the reply of the turn the member spoke into.

**When**: once at a date and time, every day, weekdays, some days of the
week, every few hours from a time of day, the first use each day, or a cron
expression (`internal/schedule`). **First use each day** runs once a day, on
all days or the ones picked, the first time from its time (08:00, say) that
the member is at the computer while Spark runs: unlocked and with keyboard or
mouse used in the last minutes. It is its own condition (no *Run only*), a
time passed is what it waits out (no *Missed runs*), and it wakes nothing. A
day the member never came is one run with today's when they come back
before today's time: it waits for that time rather than running twice; a
computer that cannot tell runs it when due. With *Start Spark when I sign in*
it runs soon after the member signs in each morning; the card offers to
switch that on. Times are Hong Kong time, whatever the computer's
zone. A schedule for once switches itself off when its time comes, whether
it ran, was skipped or was missed. **Cron** takes the five fields of
cron(5), minute hour day month weekday, with `*`, lists, ranges, steps,
`JAN`–`DEC`, `SUN`–`SAT` and 7 for Sunday; when both day fields are given, a
day that matches either is due, as in cron. Spark reads it with its own
parser (`cron.go`, no new module), shows the next three times as it is
typed, and refuses one that never comes due within five years or whose runs
are closer than five minutes.
**Until done** is a watch: the
prompt is asked at once and again every few minutes (5 to 120, 10 by
default) in the same conversation, until the assistant says that what it
watches is over or the hours set run out (1 to 72, 12 by default). Spark
adds a few lines to the first message asking the assistant to check once
per reply and to end each reply with a `[DONE]` or `[WAITING]` line and one
sentence. The last such line of a reply is read, its sentence shown as the
watch's status, and a reply without one counts as not over. A watch starts
when it is saved switched on or with **Start watching**, and switches itself
off when it ends; the member is told when it is over or gave up.

**Run only**: any time, only when I am away (the screen is locked, or no
keyboard or mouse for some minutes, 10 by default), or only when I am at the
computer. Spark reads this once, when a run is due, and listens for nothing
in between (`internal/computer`: `GetLastInputInfo` and
`WTSQuerySessionInformationW` on Windows, CoreGraphics on a Mac). A run whose
condition is not met is skipped, with the reason; a computer that cannot
tell skips such runs. The form shows what Spark reads now.

**More options**. *Missed runs*, for a time that passed more than five
minutes before Spark saw it (Spark was not running, or the computer slept):
run once when Spark is next up, for all the times missed together, or skip
them. *When the assistant asks* for a permission or answers: wait for the
member, who is told, or refuse each request; a schedule never allows
anything by itself. For a schedule of the main assistant, refusing also
covers what the run's errands ask, as long as only the main assistant has
spoken in that errand's turn. The member is not told of a request that was
refused. *Longest run*, 60 minutes by default: past it the turn
is stopped, and time spent waiting for the member does not count. *Tell me
when it is done* is on unless the member switches it off; a failure and a
run waiting for the member are always told. *Model* and *Thinking level* are
the assistant's at the time unless one is picked here (from the assistant's
model menu, when it is running); a level belongs to its model. *Wake the computer for it*
(Windows) is below.

**An app's task.** *What runs* can be an app's task instead of a chat: a
Spark app lists in its `efp-app.json` the work it can do with no one
watching (docs/APPS.md, Scheduled tasks), and the form offers the tasks of
the apps from the Portal the member has opened and allowed. When one is due,
Spark reads the Portal's list again, checks the member's grant, and loads the
app's page in a frame of the main window that is never shown; the page ends
the run with a line on what it did (shown with the run) or why it failed.
What needs the member (links, the clipboard, picking or saving files,
removing a phone's files) is refused, in Spark's page and in Go. A page that
does not start within two minutes fails the run. Everything else is as for a
chat but *Until done* and *When the assistant asks*.

## Runs, notices and the background

While a run is working or waiting for the member, Spark skips later due
times of that schedule and disables **Run now**. Once the run ends, **Run
now** starts a new run at once, whatever the condition. The history keeps
up to 20 runs per schedule, dropping the oldest finished run first. It shows
how each run ended and why, and lets the member open its conversation.
Spark saves the history in `schedules.json` beside the list of agents.
Demo mode keeps its own copy.

The member hears through the system's notifications (a toast on Windows; a
Mac asks once for permission) and the taskbar's flash, and a click on one
opens the run's conversation. On Windows, the first notification registers
Spark with the system the way Wails does it: keys under
`HKEY_CURRENT_USER\Software\Classes` (the program's AppUserModelId and a
CLSID that points at it) and the app's icon in the temporary folder. Spark
writes its name there first (*Spark*, where Wails would name it after its
file), and sets all this up on a thread it keeps in COM's multithreaded
apartment (`internal/nativewin/notify_windows.go`): on a thread that is in
no apartment the setting up fails, no notification is ever sent, and whether
a thread is in one depends on what else the program has done by then, which
a start at sign-in cannot count on. What fails is tried again with the next
notification. The computer is kept from sleeping while the assistant works
on a run (a power request on Windows, `caffeinate` on a Mac), not while a
watch waits for its next check or a run waits for the member.

**Waking the computer** (Windows). A schedule with *Wake the computer for
it* has Spark set one waitable timer that can resume the computer
(`SetWaitableTimer`), a minute before the earliest time such a schedule is
due or such a watch checks next, set again whenever that changes
(`internal/desktop/wake.go`). When it goes off Spark keeps the computer awake
for three minutes, so the run is found due and starts, and the run keeps it
awake from there. It needs Spark running (the notification area will do) and
the power plan's *Allow wake timers*, which the form reads
(`PowerReadACValueIndex`, `PowerReadDCValueIndex`) and names when it is off;
a computer shut down or hibernated is not woken. On a Mac the choice is not
offered: scheduling a wake needs an administrator.

**In the background.** Schedules need Spark running. Closing the window
does not end Spark; see [Closing the window](USING.md#closing-the-window).

**Start Spark when I sign in** (Settings, off by default) starts Spark with
`--background` when the member signs in to the computer: a value `Spark`
under `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run` on
Windows, a LaunchAgent `~/Library/LaunchAgents/com.efp.spark.plist` (through
`open -g -a`) on a Mac (`internal/autostart`). Switched off, both are taken
away; while it is on, the path is written again at each start, so it follows
an update or a move. Started so on Windows, Spark opens no window: it waits
in the notification area. On a Mac it opens minimised. Starting Spark again
by hand shows the window as always; a second start with `--background` does
not.
