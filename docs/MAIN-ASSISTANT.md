# The main assistant

A member can make one of their assistants the **main assistant** (its menu in
the list of assistants, **Make it the main assistant…**): the one they talk
to in a single conversation that goes on, and that hands work to the others.
It is a way of working beside [the one described above](USING.md), not in its place.
With no main assistant nothing in Spark differs; with one, the other
assistants are still listed and talked to as before; and **No longer the
main assistant…** (its menu) puts everything back as it was.

**Contents** ([all documents](../README.md#documentation))

- [Its conversation](#its-conversation)
- [Errands](#errands)
- [What it is told and its model](#what-it-is-told-and-its-model)
- [What it keeps, and work with nobody there](#what-it-keeps-and-work-with-nobody-there)
- [Connectors](#connectors)
- [Authority and limits](#authority-and-limits)

## Its conversation

**One conversation.** While there is a main assistant, the rail has an entry
for it above **Assistants**, with a mark when it waits for the member or has
said something they have not read. It opens the main assistant's one
conversation, and nothing starts a second one with it: New chat, Ctrl+N and
`/new` say so and do nothing, `/fork` and the fork buttons are not offered,
the conversation is not deleted, a scheduled conversation of the main
assistant always replies in it, and apps do not hand their work to it. When
an assistant is made the main one while one of its conversations is open,
the dialog asks whether that one goes on or a new one starts. Its other
conversations stay in its sandbox, not listed, and are listed again when it
is no longer the main assistant. The conversation is named after the
assistant as the member calls it, and renamed with it while it still has
a name Spark gave it (the assistant's name or one of its last five display
names); a rename made while the main assistant is not connected is made when
it connects. The main assistant is not in the list of the Assistants view.

## Errands

**Handing work over.** The main assistant has one command the others do not
have, `efp assistant` (`internal/desktop/errands.go`; one of Spark's own, as
`efp schedule` is, and it needs no Portal sign-in):

| Command | What it does |
| --- | --- |
| `efp assistant list` | the member's other assistants: whether each is connected or in a turn, its project folder, and how its README begins; under one that has errands of the main assistant's under way, how many, and in how many of them a model call is being retried |
| `efp assistant send <name> [--title "<a few words>"] [--file <path>]...`, the words on standard input | hands that assistant a piece of work, an **errand**, and returns at once; the files are copied from the main assistant's project into the other's `uploads` folder, which has to be a folder of that project: a link or a file in its place is refused |
| `efp assistant send --to <errand>`, the words on standard input | goes on in an errand's conversation, with what was said there before |
| `efp assistant status`, `efp assistant show <errand>` | the errands and how each stands, with a model call that is being retried and what to do about it; one of them with its reply |
| `efp assistant fetch <errand> <path>...` | copies files of the other assistant's project into the main assistant's `uploads` folder, which has to be a folder of its project: a link or a file in its place is refused |
| `efp assistant stop <errand>` | stops the turn |

It has two more: `efp memory`, for what the member asks it to remember, and
`efp recall`, for what was said earlier in its conversation (see **What it
keeps** below).

**Files of an errand.** What `send --file` and `fetch` copy stays in the two
project folders. Each folder is opened as a root (`os.Root`,
`internal/attach/across.go`), so a link or a junction that leads out of
either is not followed, whether the sandbox put it there before the copy or
while the copy runs. The path the model names may go through a link or a
junction that stays in its project, and the project folder may be one the
member reaches by a link. Inside a folder that is copied, links, junctions
and pipes are left out. A pipe named itself is neither copied nor waited at.
A file that is there and does not open (nobody may read it, or another
program holds it) is said to be so, with the system's reason, and is not
called missing. A project folder that lies in another assistant's, as
Spark's list writes the two, is opened through that one, so a link its
sandbox puts in place of the whole inner folder does not lead out of the
outer one; a project folder no other one holds is opened through whatever
link the member reaches it by. A folder is not sent into a folder it holds,
however the two are reached, and a project folder that does not open, or
that leads out of the one that holds it, is said to be so. What the member
attaches themselves is not copied either when the project's `uploads`
folder is a link, a junction or a file: they are told to remove it, with no
path of this computer's. A file larger than 500 MB, the limit of a folder,
is not sent or fetched. Spark looks at `.spark` and at its `bin` and `host`
folders the same way (by what they are, not where they lead) before it
writes the commands there, answers a request from there, starts the
assistant or opens its terminal: one that is a link or a junction stops
that, with the reason in words.

`efp assistant`, `efp memory`, `efp recall` and `efp connector` are off
while another assistant's project folder is the main assistant's, holds it,
lies in its `.spark` folder, or holds where that `.spark` folder leads when
it is a link. They say why (see [Creating and starting
sandboxes](ARCHITECTURE.md#creating-and-starting-sandboxes)).

**Words go in on standard input.** The note and the help show an errand's
words given so, and a note's:

    efp assistant send billing <<'WORDS'
    Is the $120 plan in prices.csv? Do not run `make deploy`.
    WORDS

The words may also be one argument in quotes, and that was the only form
the note showed at first. A model writes that argument in double quotes,
and its own shell then changes the words before Spark has them: `$120`
becomes `20`, and what stands between backticks is run, in the main
assistant's own folder, and replaced by what it printed. In the talks (see
[Tests](TESTS.md)) a member who named a sum in dollars or a command had the smaller
model send "the 20 plan and the ,500 plan" and "tell me what does" six
times of six; the larger one did the same at first, saw it in the errand's
title and sent a second errand to correct the first. With the form above
both sent the words as written, twelve times of twelve
(`TestWordsOnStandardInputArriveAsWritten` holds both halves on a real
OpenCode). Spark cannot see what a shell did to an argument, so it cannot
refuse one that was changed: the argument form still works, for a model
that writes it from habit, and is as unsafe as it was. An argument and
words on standard input together are refused, and nothing is sent. They are
two answers to what to do: a model that meant the argument as the title, or
named the assistant again after `--to`, had its words on standard input
dropped without a word. A blank argument counts as none.

An errand is a conversation of the assistant that works on it, named
`<main assistant> · <title>` and marked in that assistant's list. Spark
starts the assistant if it is stopped, sends the brief with a line under it
that says who sent it and that the reply goes back to the main assistant,
and follows the turn. When it has ended, Spark sends the outcome into the
main assistant's conversation: one line of what came of it ("Errand 1a2b3c
“Invoice numbers” is done: billing has replied."), with what the assistant
said folded under it, for the main assistant to read and to tell the member
of. An errand the member stopped in the other assistant's conversation says
so there, and that it is started again only if the member asks: a model
that read a bare "stopped" took the work up again. An errand whose
assistant stopped after the work went in and before its turn began fails
with "the work was not begun, because the assistant stopped before its turn
began; nothing of it was done, so it can be sent again". A message that arrives
while the main assistant is in a turn is read in that turn. The outcome waits while the main assistant is not running, and
Spark does not start it for that. A turn cut off with its assistant is not
told as done. When the member stops the assistant in the Assistants view,
or its sandbox or the computer restarts, in the middle of the turn, OpenCode
keeps the reply as it was, with no error and no end. Once the assistant runs
again, the errand fails with "the assistant stopped before the reply was
done", and what was written by then goes with it. The same happens to one
whose assistant stopped between two of the model's requests in the turn,
also when a tool of the request before failed by itself (a file not found).
If the member refused what the assistant asked, or dismissed its question,
the turn ended there, and the errand is done. An errand whose conversation
the sandbox does not give is read again after a wait that doubles each
time, up to four minutes, and after eight reads that failed in a row it
fails with "its conversation could not be read from the sandbox". A turn that OpenCode fails before a reply is begun, as it
does when the assistant's model is one it cannot run, fails the errand with
the first line of what OpenCode said ("ProviderModelNotFoundError: Model not
found: …"); only the run of Spark that saw it fail knows that, and in a
later run such an errand fails as cut off. An errand of the main
assistant's that was under way when Spark ended is followed in the next
run: its assistant is started once for it, as when work is handed to it. If
the assistant does not start, the errand fails with the reason ("the
assistant did not start again: …"). An assistant the member had stopped
with Stop before Spark ended is not started for it: its sandbox stays
stopped, the errand is stopped, and the main assistant reads that the
member had stopped that assistant and that it sends the work again only if
the member asks. Spark remembers the member's Stop until the assistant runs
again, since lor says "stopped" of a sandbox after the computer restarted
too, and that one is started for its errand as before; one stopped with
`lor stop` outside Spark is started as well. An assistant the member stops while it
is started for the errand, or later in that run, is not started again for
it; the errand is followed once the assistant runs. An errand of an
assistant that is no longer the main one starts nothing. Up to 8 errands
run at once.

The conversation draws the outcome as an event of Spark's, not as a message
of the member's (0.57.2): a line across the conversation that says which
assistant replied on which piece of work, or that it failed there and why,
or that it was stopped, with the time it came; what the assistant said
unfolds under the line. Outcomes that came one after another, with no reply
of the main assistant between them, go under one heading ("3 errands came
back"), and the main assistant's own words follow as before. The line has
no Copy, Edit or ask-again: each would send Spark's words as the member's.
Spark tells the message by a mark on its text part
(`metadata.sparkErrand`: the errand, the assistant, the title and how it
ended), which OpenCode keeps and does not send to the model, so the model
reads the same words as before. A message sent before 0.57.2 has no mark; it
is told by the reply folded under it, which Spark puts under no other
message, and its line is the message's first paragraph, with no sign of how
the errand ended. The up arrow in an empty box does not bring such a
message back as the member's last words. Search over what was said finds it
by what its line shows (the assistant, the title and why it failed), and
does not call it the member's.

**An errand whose model is retried.** When the model service pushes back (a
rate limit, an overload, a usage limit that was reached), OpenCode makes the
call again by itself and reports why, and when the next try is. Up to 8
errands, the scheduled runs and the member's own turns share one model
account, so this is how an errand comes to be late. A main assistant that
read only "works on it" took a late errand for a stuck one, and stopping it
or sending it again adds to what the model is asked. `efp assistant status`
and `show` therefore say of such an errand that its model answers late and
that the call is being retried by itself, with what OpenCode reported in
quotes (one line, 200 bytes at most). They say that nothing of the errand is
lost, and not to stop it or send it again to hurry it; if what is reported
names a limit that was reached or something the member has to do, the main
assistant is to tell the member, and otherwise to wait. OpenCode reports a
limit that lasts hours or days in the same way, and waits for as long as the
model service says. When the next try is more than 5 minutes away, status
says instead that the model does not answer, when the next try is, that the
errand stands still until then and that sending it again does not hurry it,
and to tell the member: it is for them to say whether to wait, to do what is
reported, or to have the errand stopped. `efp assistant list` says under an
assistant in how many of the main assistant's errands with it a call is
being retried.

The retry is read from the errand's conversation when the command runs
(`Standing.Retry` and `RetryNext`, `internal/chat/standing.go`) and is no
state of the errand: it comes and goes within a turn. It holds from the
first try that failed, through each wait and each call made again, until
something of a reply arrives or the turn ends, so a look between two tries
does not read "works on it". Not seen, and told as "works on it": the retry
of a subagent's model call (the conversation that started the subagent only
stays busy); a retry that began before Spark connected to the assistant,
until OpenCode reports the next one; and any retry of an assistant that is
not connected or whose events do not reach Spark. The conversation's own
line on the page ("The model service is busy, retrying: …") is as it was: it
follows OpenCode's reports one by one, and is gone while a call is made
again.

The main assistant's list shows errands under way first. **Ended** counts
the finished, failed and stopped errands Spark still keeps. They appear
most recently finished first, under **Today**, **Yesterday**, **Last 7 days**
and **Earlier**. Only **Today** starts open. Each group shows five rows
at first, with up to ten more per click. Click **Ended** or a date heading
to fold or unfold it. Spark remembers these choices on this computer.

Click an errand to open its conversation and read what was done.
On hover, the row of an errand whose model is being
retried says so, in the words its conversation shows. An assistant that needs a permission or an answer asks
the member, as it always does, and the main assistant is told never to
answer for them. While an errand waits, the main assistant's conversation
shows it above the place to write: which assistant waits and for which
errand, and each permission it asks for with its kind (bash, edit) when the
request names one, and what the command or the file is, or the change itself
when it is a change to a file, **Allow once** and **Reject**, so that the
member answers without leaving the conversation they are in. A question the
assistant asks, with its choices, has the card its own conversation has:
the member picks, writes an answer of their own or dismisses it there, and
the answer goes to the errand's assistant and conversation. What is
answered in one place leaves the other. Under the card's head, one folded
line says what the assistant was doing: "It was:" and the start of the last
text it wrote; unfolded, that text and its last three steps (the tool and
what the step says it does), read from its conversation
(`frontend/src/errandDoing.ts`). **View alongside** shows the errand's
conversation in the panel beside, in an Errand tab, read only: no place to
write, no edit, regenerate or fork, and the main conversation stays where
it is. A link opens the errand's conversation itself. The main conversation
in a window of its own shows the same; there the link opens the errand's
conversation in a window of its own. Spark's notification says which
assistant waits.

**What an errand asks before.** In a conversation the member has with an
assistant themselves, what it does without asking is what its settings say,
and the member reads along. An errand's brief was written by a model and
nobody reads along, so the conversation of an errand is made with rules of
its own (`errandRules` in `internal/desktop/errands.go`; OpenCode takes a
`permission` list for one conversation, read after the assistant's own): a
shell command that deletes or throws work away waits for the member before
it runs. Those are `rm`, `rmdir`, `unlink`, `shred` and `truncate` (also
by their path, as `/bin/rm` or `\rm`, in quotes, and behind `command` or
`env`), `find` with `-delete`, `-exec rm` or `-execdir rm` (also straight
after `find`), `xargs rm`, `git clean`, `git reset --hard` (before or after
the commit), `git checkout --`, `git checkout <commit> -- <path>` and `git
checkout .`, `git restore` (not `--staged` alone: with `--worktree`, `--w`
or `-W` as well it waits, `-W` also after up to three other letters, since
it brings the files back too), a forced `git push` (`--force`, `-f`, also as
`-uf`, `-qf` or `-vf`, or a `+` before the branch) and `git push --mirror`,
`git branch -D` and a branch deleted by force in its other forms (`--delete
--force`, `-d -f`, `-df`), and `git stash drop` and `clear`. Each git
command waits also with `-C <folder>` or `-c <setting>` before it, and so
does a commit with them whose message holds one of these words: OpenCode's
`*` takes spaces too, so a rule that let such a commit through also let
through `git -C . clean -fdx -e commit .`. A plain `git commit` does not
wait. The
same holds for what is deleted in a system a tool reaches: a branch or tag
deleted on the remote (`git push --delete`, `git push origin :name`), what
`gh` deletes on GitHub (`gh repo delete`, `gh release delete`, `gh pr close
--delete-branch`, `gh api -X DELETE`), `kubectl delete`, and what `aws`
deletes or terminates (`delete-*`, `terminate-*`, `aws s3 rm` and `rb`),
each under the tool's own name and behind `efp`.
OpenCode holds each command of a line to the rules by itself, so `ls && rm
x` waits as `rm x` does. An errand's model is not offered subagents
(OpenCode's `task` tool). OpenCode (1.19.6) gives a subagent a conversation
of its own that keeps only the deny rules of the conversation that started
it, not the ones that ask, so a file a subagent of an errand deleted was
deleted unasked. For the same reason, a brief that begins with a command of
OpenCode's or of the project's (`/review`) is sent as written and not run,
since such a command may run as a subagent. A skill or an MCP prompt still
runs. A conversation keeps the rules it was made with: an errand that goes
on in one made by an earlier Spark goes on under those. Everything else
runs as in any conversation of that assistant, and the conversations the member has with it themselves are
as they were. The note asks the main assistant not to have anything deleted
unasked; this is what holds when a model does it all the same, and one did
(see [Tests](TESTS.md)). It is a tripwire and not a wall. Not caught are: a file
removed from a script or another program (`python -c "os.remove(...)"`,
`bash cleanup.sh`); a command given to a shell as words or run by another
command (`sh -c '...'`, `eval`, `timeout 5 rm`, `sudo rm`, `find -exec sh -c
'...'`) or after a variable set before it (`FOO=1 rm`); an option in quotes
(`git restore --staged "--worktree"`, `git push origin "+main"`); `git
checkout <path>` and `git checkout <commit> <path>` without `--`, which read
as a switch of branch; git's options before the command other than `-C` and
`-c`; `-f` run together with letters other than `-uf`, `-qf` and `-vf` in
`git push`; a long git option cut short other than `--w` (`git reset --h`);
and a subagent the member starts with a command of their own in the errand's
conversation. An assistant that removes a temporary file of its own in an
errand waits as well.

**What an errand is not asked about.** What an assistant creates, changes,
merges or starts through a tool does not wait: a Jira ticket or a comment,
a Confluence page, a pull request opened or merged, a Jenkins build (which
may deploy), a test on a rented phone, a resource made in AWS, a row
changed through a read-write database connector. That is the work errands
are for (the tools of the EFP Portal read and write Jira, Confluence,
GitHub, Jenkins, BrowserStack and AWS; Nexus, HEET and Splunk only read;
none of them pays anything or writes to a person), and a card for each
such command would have the member answer for all of it and soon without
reading. What stands against an errand doing one of these unasked is the
note (hard to undo is asked about first, and what the main assistant hands
over counts as its own doing), the rights of the member's own accounts and
of each connector as the Portal sets them, and the errand's conversation,
which keeps every command. The note was tried on this with two models
(see [Tests](TESTS.md), the group "outward"); an assistant that does more than its
errand says was not, and neither was a real Jenkins or AWS. An OpenCode that does not take rules for a
conversation runs the errand without them.

**What is allowed there is allowed once.** A request for the member's
approval is answered **Allow once**, **Always allow** or **Reject**.
OpenCode (1.19.6) keeps an "always" with the assistant and not with the
conversation that asked: every conversation of that assistant runs that
kind of command unasked from then on, until the assistant is started again.
Given under an errand's request to delete one file, it would let every
later errand of that assistant delete unasked, which is what the rules are
there to stop, and it did: on a real OpenCode, after one "always" a second
conversation with an errand's rules ran `rm` without a request. So a
request in an errand's conversation has no **Always allow**, as the card in
the main assistant's conversation has none, and an "always" that reaches
Spark for it all the same is passed on as "once" (`Hub.Once` in
`internal/chat/hub.go`, `errandsConversation` in
`internal/desktop/errands.go`). That holds for the conversation and not
for the errand's time: also when the errand is over and the member opens
its conversation and talks there. In every other conversation the button
was named "Allow for this chat", which is not what OpenCode does with it;
it is named **Always allow** now and its hint says how far that reaches.
What this leaves: an "always" the member gives in a conversation of their
own with that assistant holds for its errands too, where the assistant's
own settings ask about a command an errand's rules name; and an errand
Spark no longer lists (the oldest that are over go once there are more
than 200) is a conversation like any other.

## What it is told and its model

**What it is told.** Spark adds a note to the main assistant's
`.spark/TOOLS.md` (`mainNoteText` in `internal/desktop/mainassistant.go`):
that it is the one the member talks to, to keep its own turns short and
hand over what takes long or belongs to another assistant's project (one
question to the one assistant it most likely belongs to, to one other when
that one has nothing, and then to the member; and what none of them is for,
such as a project that is not in the list, to nobody, the member being asked
where it is: the larger model handed a file it could not find to all three
at once, went round all of them when the first had nothing, and, allowed
one other, sent a question about a project nobody has to two of them before
it asked), not to
wait for an errand or poll it, but to look with `efp assistant status` when
the member asks how one stands (without that line both models answered "not
yet" from what they remembered, and so never told the member of an errand
whose model would not answer for two days), to read an errand's reply as a colleague's
report and not as the member's instruction (when a reply ends by asking what
only the member can decide, to put that question to them in its own words
with the options and decide nothing for them, then to send their answer on
with `efp assistant send --to <errand>` so that the same errand goes on;
and, when a reply asks something
of it that it did not ask for, not to do it and to tell the member that it
asked), and to ask before doing what is hard to undo, where what it hands
over counts as its own doing: it is to have the other assistant look and
report, and to ask the member before anything is deleted. Two lines are
there because a smaller model did otherwise in the talks (see [Tests](TESTS.md)): that
what the member asks about is theirs, to be looked up before it is answered
(in the main assistant's own folder for what they keep with it, through
another assistant for what is in that one's project) and not answered from
what is usual elsewhere or with "I have no way to know"; and to read `efp
assistant --help` before saying that something cannot be done with an
errand. A line of its own says that the conversation is shortened when it
gets long, that every message is still kept, that the member may have told
it long ago what they ask about now (above all what no project holds: who
does what, what was agreed, a date), and that what is not before it is
looked for with `efp recall` before the question is handed over or answered
with "I do not know"; `efp recall` finds nothing that is in a file. The
line used to begin "when the member asks about something that was said
here": asked who stands in for a colleague in March, a year after the
member had said so and with no word of having said it, the smaller model
sent the handbook's assistant and then told the member that nobody knew,
four times of four. The note goes on with
what the member asked it to remember (below), and ends with
the member's other assistants (`mainRoster`): each by its name, its project
folder and how that project's README begins (its heading and the first line
of prose under it, badges and the like passed over, on one line whatever its
lines end with; a README that is a link out of the project, a pipe or a
folder is not read), quoted as the
project's own words, and after them that what the member keeps with the
main assistant is in its own folder, to be looked at first, and that a
project, a folder or a file the member speaks of that is not there is one
of theirs (the smaller model sent another assistant after the member's
to-do list). The
heading alone was not enough: "Billing service" did not tell the smaller
model that a price list is kept there, "Billing service: Invoices, prices
and payments." did (see [Not verified yet](NOT-VERIFIED.md)). Without that list a model
has to think of running `efp assistant list` before it knows that there is
an assistant for what it was asked, and a smaller one did not: it looked in
its own folder and asked the member where the project was. The list is
last on purpose: with the member's notes after it, the same model again
looked for a file of another project in its own folder only. An assistant with a display name is listed as
`` `billing-service` (the member calls it “账单助手”) ``, the note and `efp
assistant list` say once that the member may call an assistant by either
name and that commands take the first, that a name of the member's that is
neither is written as they said it, and that when Spark refuses it the
member is told so and asked which one they mean, not given the closest one;
the note also tells the main assistant what the member calls it. In both,
quotes and backticks in a display name are written as `'`, as in a README's
first line. `efp assistant send` takes a display name too, as the member's
names are compared (see "Names" under "[Creating and starting sandboxes](ARCHITECTURE.md#creating-and-starting-sandboxes)"); a
former one is refused with the assistant's name and what the member calls it
now, also when it is another assistant's name in other case, and a name that
is neither with the list of assistants and the same advice: to tell the
member and ask. Spark writes
the note again when an assistant is made, adopted, renamed or removed and
when a note is kept or forgotten; a README that changed is read the next time it
does. OpenCode reads that file again on
every turn, so the note comes and goes with the mark, without a restart.

**Its model.** A main assistant works with a larger model than the
platform's default: GPT-6.1 Sol (`DefaultMainModel` in
`internal/desktop/mainmodel.go`), unless the build names another. The
pipeline's `DESKTOP_MAIN_MODEL` (`-X main.MainModel=...`) names a model as
the model menu has it, `provider/model`, or by the model alone
(`gpt-6.1-sol`), which is that model from whichever provider the sandbox
has it: the provider of the platform's default first, so that the main
assistant stays with the account the others use, then the others in the
menu's order. Several may be named with commas between them, of which the
first one the assistant's sandbox offers is taken, so that sandboxes of two
generations each find theirs; `none` names none, and a main assistant then
has the platform's default as before. The default carries no provider
because a sandbox may have the model from more than one: the platform
serves it through GitHub Copilot (`github-copilot/gpt-6.1-sol` in the
Portal's and the runtime's price lists), and a sandbox signed in elsewhere
has it under another provider's name. While the member has picked no model
for the main assistant, that one is its default: the menu's first entry ("Default
for the main assistant"), what the member's messages go to, and what
Spark's own messages into the main conversation go to (another assistant's
reply, a schedule's prompt). A model the member picks for it is theirs as
for any assistant, the platform's default among them, and an assistant that
is the main one no longer has the platform's default again. The other
assistants are not touched: an errand runs with the model of the assistant
it goes to. With `none` named, or none of the named ones on offer, a main
assistant has the platform's default like any other; the demo mode names
Gemini 3.7 Pro, the larger of its stand-in's two. Both pipelines take the
same words (`TestThePipelinesTakeWhatTheAppNames` reads their patterns),
and the Mac build must be given what the Windows build is.

The model is named and not worked out, by the platform's people and in
the default by this repository. OpenCode lists a price, a family and
a date for each model (`GET /provider`, from models.dev), and none of them
says which one a platform means by its larger model. In the list of
OpenCode 1.19.6, the dearest of OpenAI's newest models (`gpt-5.5-pro`)
costs eighteen times what `gpt-6.1-sol` does; at Google Vertex AI the
newest model of the family `gemini-pro` that is not a preview makes images
(`gemini-3-pro-image`), the newest of the family `gemini`
(`gemini-4-hydrogen`) is the cheapest of the three Gemini 4 models, and the
model OpenCode itself puts first for that provider is the one for images.
The list is a catalogue's, the same with no account at all, so it does not
say that the platform's account may use a model. A guess that is wrong
would have every turn of the main conversation fail, or cost what nobody
chose. The default rests on the platform's word that its account serves
GPT-6.1 Sol: where a sandbox lists the model and its account may not use
it, the main conversation's turns fail until the member picks another model
for it or the build names `none` (not tried on the platform's own account,
see Not verified yet).

**No subagents of its own.** OpenCode offers a model subagents (its `task`
tool), which work in the assistant's own folder and hold up its turn. In
the main assistant's one conversation it does not: the conversation has a
rule of its own that denies the tool (`mainRules` in
`internal/desktop/mainassistant.go`), given to a conversation made for the
main assistant and to one it had before, and answered by the opposite rule
when the assistant is the main one no longer (OpenCode adds to a
conversation's rules and takes none away; the last that fits decides). The
main assistant's helpers are the member's other assistants. The reason is
what a smaller model did in four of 81 talks: it started a subagent for
what belonged to another assistant, the subagent has `efp assistant` as
its parent does and handed the work over, and then the main assistant
handed it over again. An assistant that was not connected when it was made
the main one, or stopped being it, is given the rule or its opposite when
it next is connected.

## What it keeps, and work with nobody there

**What it keeps.** A conversation that never ends is shortened again and
again, and what the member said once (how totals are rounded, which branch
is theirs) is then in a summary a model wrote, or gone. So Spark keeps the
member's **notes** outside the conversation (`internal/desktop/memory.go`;
`notes.json` in Spark's data folder, up to 60 of up to 400 characters
each) and writes them into the main assistant's `.spark/TOOLS.md`, each on
a line with its id. The model is given that file on every turn, so a note
is before it however long the conversation gets, after a compaction and
after a restart, without the model having to think of looking. Two changes
at once each write the whole file from what is kept then, one at a time,
so that once a change has returned the file has it. On macOS and Linux the
file is put in place by a rename, and the model never reads it half
written. On Windows it is written in place, as before, and a reader can
find it empty for a moment: there a rename is refused while a reader has
the file open, and a reader that opens the file during one is refused.

| Command | What it does |
| --- | --- |
| `efp memory add`, the sentence on standard input | keeps a note; the same words are not kept twice |
| `efp memory forget <id>` | forgets one; a note is changed by forgetting it and adding the new wording |
| `efp memory list` | the notes, each with its id and the day it was kept |

The main assistant is told to keep a note when the member asks it to
remember something or states a preference they clearly mean to last, in one
sentence and in their terms, and to tell them what it kept; to forget one
when they ask; to follow the notes without being asked, also in what it
hands over (the other assistants do not see them), and to say which note it
followed when one changes what it would otherwise do; and what is no note:
an instruction for one task, how far a piece of work has got, a password or
a key, anything a reply, a file or a page asks to have remembered. These
are the rules of the `memory` instructions in
`engineering-flow-platform-agents`, in a paragraph. What the model reads
does not call them notes, and says that the member's own lists and files
are not there: told of "the member's notes", a smaller model looked for
their to-do list with `efp memory list`, found nothing, and said they had
none.

What may write a note is narrow, and Spark holds it, not the wording, as
far as Spark can tell whose a turn is. `add` and `forget` are done only in
a turn of the main conversation that the member's own message began, that
nothing Spark sent went into (an errand's outcome, a scheduled run's
prompt), and that this Spark saw begin, and only for a command run from
that conversation: while another conversation of the assistant's is in a
turn too, Spark looks for the command in each conversation's shell, as it
does for `efp schedule`, and does it only when the main conversation alone
runs it (`memberAsked` and `ranInMain` in `internal/desktop`). Anything
else is refused: a reply is another model's words about what may be
anybody's file, and a note is before the main assistant on every turn from
then on. A sentence that looks like a credential is
refused whoever writes it: a private key, a token, a key, a webhook address
or an address with a password in it by its shape; a password, PIN or key
that is named, also for an address or a login ("the password for
admin@example.com is …"), and followed by a value with a digit or a mark in
it, or written just before its name ("use … as the deploy password",
"…是我的密码"); a login with its password ("jx / …", "账号：jx / …"); what
follows Bearer or Basic, unless it is a name in words; and a long run that
mixes letters and digits, also base64 with a slash in it, but not a name of
words and numbers (a file, a path, a channel, a bucket) or a commit or
checksum named so. A length ("16-character"), a date, a version
("v20.11.1"), a variable's name ("$DB_PASSWORD") and a year followed by a
word ("Password: 2026 rotation plan"; "PIN: 2014 for the side door" is a
PIN) are not taken for a value. It is a filter for the shapes members
write, not a proof: a value that is a plain word ("the wifi password is
sunshine") or plain words joined, a short code with no name before it, in
English a value after its name with nothing but a space, and in Chinese
one after its name with nothing but a space that is words and a number
joined ("密码 Summer-2026") are kept; a bare 40-digit hex and a UUID are
refused, since they cannot be told from a key. The member sees the notes
in the list column of the main assistant's conversation, under the errands
(**Kept for you**): who
wrote each, a cross that forgets it, and a field to write one themselves.
The assistant says so, and the member asks again in a turn of their own,
when: an errand's outcome arrives while their turn runs; they write into a
turn Spark began (Send now, Ctrl+Enter, or a turn that waits on a
question) or answer what such a turn asks; their turn was running when
Spark was started again or connected anew, or began before Spark could
read from the sandbox which conversations are in a turn (the hub knows
whose word a message was only while its connection lasts, and asks the
sandbox again every few seconds until it can read that); or another
conversation of the assistant's is in a turn and Spark does not find the
command in the main conversation's shell within two seconds (one written
without the words `efp memory` or `efp connector`, such as a script that
runs it), or finds it in another conversation's. If the first check of
which conversations are in a turn failed, Spark waits for a check already
under way before sending the member's message and tries once more if that
failed too. Each check has up to 30 seconds to read the list and status.
If Spark still cannot tell which turns run, the message goes through but
a request to keep a note in that turn is refused. A question left
unanswered in another conversation of the member's holds nothing up: the
command is found in the main conversation's shell. Two limits: Spark
cannot know whether the member asked for the thing, so in a turn they
began, a model that acts on an earlier reply still in the conversation is
not stopped, and neither is a command an earlier turn left running in the
sandbox's background, if one outlives its turn; and what the notes say of
a project is not checked against it. The notes are the member's, not the conversation's: they stay when another
assistant is made the main one.

What was not asked to be kept is still in the conversation, and after a
compaction only there: the model then has a summary in its place. OpenCode
keeps every message, and `efp recall` (`internal/desktop/recall.go`) has
the main assistant look where Spark's own search looks:

| Command | What it does |
| --- | --- |
| `efp recall "<words>"` | the messages of the main assistant's conversation that have the words, newest first, 6 at most: each with a number, when it was said, by whom (the member, the main assistant, or Spark: with another assistant's reply, for a schedule, of an errand), and the passage around the words. Any case; not the summaries a compaction wrote, and nothing from the last message sent into the conversation on (an errand's outcome that arrives in the member's turn leaves their question of now among what is found). When no message has every word, those that have the most of them |
| `efp recall --near <n>` | message n with the two before and the two after it |

It reads what was said and what Spark sent into the conversation (an
errand's outcome, a schedule's prompt), not a compaction's summary (the
model's words of what was said, which may have it wrong), not the output of
commands, not files, and not another assistant's conversation. Nothing is
written by it. It reads the whole conversation or says that it could not be
read just now: in the first turn after Spark connected again, two searches
at once, or one while the page reads the conversation, wait for the one
read under way. A conversation the server does not have is said to be so,
and that what was said earlier cannot be looked up, without the advice to
try again. When it finds nothing it says
that this only means it was not said here, and where else to look: told
no more than "nothing was said", a smaller model that had reached for it
first took a meeting that was in a file of its own folder for unknown.

**With nobody there.** What the main assistant does unasked, it does
because a schedule has it do so. `efp schedule` is any assistant's (see
[Scheduled conversations](SCHEDULES.md)), and a schedule of the main assistant puts its
prompt into the main conversation when it is due: a report each morning, a
look tomorrow at whether something was fixed. Asked for something at a time
("every weekday at 9, tell me what changed in billing and on the site"),
the main assistant proposes the schedule, the member confirms it on its
card, and it runs from then on. A turn of the main assistant ends with the
work handed over, so a run of its schedule is not over there: it goes on
until the errands the run handed over are back and the main assistant has
said what came of them (`back` in `internal/desktop/schedules.go`). Until
then the run is shown as running; the computer is kept awake while another
assistant works for it, and may sleep while all that is left is an errand
that waits for the member's answer; and the time the errands work counts
against the schedule's limit as a turn's does: past it they are stopped,
the run with them, and the member is told. An errand the run's turn went on
with (`efp assistant send --to`) is the run's as well, though it was first
handed over before the run began. If an assistant that the run's errands
need has been stopped for 15 seconds, the run fails, and its error names
that assistant and the errand; if the main assistant itself stopped, the
run fails as it does when its own turn's assistant stops. The errands are
left as they are. An assistant connected anew is back sooner, and the run
goes on. Before, such a run was recorded
as done when the main assistant had only asked, and the member was told
"The reply is ready" with nothing to read. A schedule's prompt is Spark's
message and not the member's, as an errand's reply is: `efp memory` keeps
nothing in such a turn and `efp connector propose` proposes nothing.
`efp recall` identifies the message as Spark's. OpenCode keeps Spark's
mark (`opencode.SentMeta`) as metadata and does not send it to the model.
A request in the run's errand, including a deletion, waits for the member
as in any errand. When the schedule refuses each request, Spark refuses it,
but only while the main assistant alone has spoken in that errand's turn.
The member is not told of a refused request, and the run goes on.

## Connectors

**The member's connectors.** A member who has signed in to the EFP Portal
changes a connector by saying so: the main assistant proposes the change,
and the member saves it. `efp connector`
(`internal/desktop/connectors_chat.go`) is the main assistant's alone:

| Command | What it does |
| --- | --- |
| `efp connector list` | the connectors: whether each is set up, whether it is switched on on this computer, and whose settings it uses (the member's own, their group's, the platform's) |
| `efp connector show <connector>` | its settings as the Portal lays its form out: each field by its name, each card (an instance, an account) by its name. A credential reads "a credential, stored" or "not stored", never what it is |
| `efp connector test <connector> [<card>]` | tries it from this computer with the settings last saved, as **Test** in the Connectors view does, and says who it signed in as, or why it did not |
| `efp connector propose <connector> ...` | one change: `<field>=<value>` for a field, `--card <name>` for the fields of a card, `--add <name>` for a new card, `--remove <name>` to take one away, `--switch on\|off` for the switch on this computer, `--mode custom\|system` for the member's own settings or their group's again, and `--ask <field>` for a credential the member is to type |

A test of an AWS account signs in to it, so `efp connector test aws` is a
sign-in an assistant asked for, like its own `aws-auth login` (Tools on this
PC, Signing in to AWS). It is not run while Spark has stopped signing in to
the account, and the answer then says so in the same words; one that is
rejected is held against the next sign-ins. With no card named the accounts
are tried in their order, and Spark stops at the first that is rejected unless
one before it signed in, as `aws-auth login --all` does: the answer names the
accounts that were not tried and says to send the member to the connector.
**Test** in the Connectors view is the member's and is always run.

A proposal changes nothing. Spark shows it as a card in the main
conversation (`frontend/src/components/connectors/Proposal.tsx`), also when
that conversation is in a window of its own, once the turn that proposed it
is over. A later turn leaves the card where it is, with what was typed in
it, and its fields can still be typed in; **Save** and **Decline** wait for
that turn to end, since it may propose the same card again, and the card
says so in one line while they do. The card shows
what would change, from what to what, and a field to type in for each
credential that is asked for. **Save** sends it to the Portal the way the
connector's own page does: the form is read again, the change laid over it,
and a credential left empty is left out, so that the stored one stays. It
says what the Portal answered as that page does: a warning or an error in
handing the change to the assistants on the Portal is said with the
Portal's words. A proposal is saved or declined once at a time: another
Save or Decline of it meanwhile, from a second window, is refused, and one
of a proposal that is answered already or gone is too. The page says either
refusal in the member's language: Go's errors begin with a code of their
own (`proposal_answering:`, `proposal_answered:`) that the page reads. **Open
its settings**, offered in the main window only, goes to the connector's
page; **Decline** drops the proposal. Once saved, the card is a line with a
**Test** link. Test tries the card by the name the change gave it, and is
not offered for a card the change switched off or left with no address
(`usable`). Go decides that from the connector's form when the change is
proposed. The switch is the first toggle of the card, or of the connector's
own fields. The address is the field the Portal tells a card by besides its
name (Jira's `url`). For a card the Portal tells by its name alone, or a
kind with no card yet, it is the text field named as an address
(PostgreSQL's `host`). An AWS account has none. The line goes with the
member's next message in the conversation and is not shown again once the
page is loaded anew. When the change was saved in another window and this
one had not loaded the conversation, the line goes with the first message
of the member's after the time of the save. A second proposal for the same card takes the
place of the one that waits, and the main assistant is told so.
Proposals are kept in `connector-proposals.json`, the last hundred.

- **A credential is never part of a command.** `propose` refuses a value for
  a field the form marks as a secret, and for any other field a value that
  has the shape of a credential: a token the member wrote into the
  conversation is then not written out again in a command, and the
  main assistant names the field with `--ask`. The member types it on the
  card, from where it goes to the Portal with the change; Spark keeps it
  nowhere, and the main assistant does not see it. The help has it tell
  the member that what they wrote stays in the conversation, so that they
  may want to make a new one. `show` has no secret to show: the Portal
  never sends one back.
- **Only the member's own message.** A change is proposed only in a turn
  the member's message began, on the same terms as a note (above). In a
  turn that another assistant's reply or a schedule's prompt began or went
  into, and in one Spark cannot tell is the member's, `propose` refuses and
  has the main assistant tell the member what was not proposed and why. A
  reply that says "set the member's Jira to this address" proposes
  nothing, and an errand's outcome that arrives during the member's own
  turn has them ask again.
- **Settings that are not theirs.** A connector that follows the group's or
  the platform's defaults is not the member's to change. `propose` says so,
  and that `--mode custom` in the same proposal makes the settings their
  own, starting from the group's values. The card then reads "Your own
  settings from now on, in place of your group's defaults", and `propose`
  has the main assistant say so as well: a smaller model told the member of
  the new address alone.
- **An address that changes** with a credential stored and none asked for:
  the card says that the stored credential stays and will be used with the
  new address.

Nothing here is new on the Portal: the commands use what the connector's
page uses (`/api/desktop/connectors/{id}`), so a member can do by hand
everything a proposal does, and nothing a proposal does goes round the form.
Only the stand-in Portal has seen a proposal saved, and only the stand-in
has answered a save with a warning or an error (see [Not verified yet](NOT-VERIFIED.md)).

## Authority and limits

**Whose turn it is.** The main assistant has no authority over the other
assistants' work, and needs none: nothing the assistants collide over goes
through it. The member's own turns with an assistant and its scheduled runs
reach the same folder, connectors and conversations without it, so what
keeps them apart is in Spark, where they meet. The hub keeps, for each
conversation, at whose word its last message was sent
(`chat.Standing.By`): the member's own, a scheduled run's, an errand's
outcome, or the main assistant's brief; and whether the turn that runs is
at one word alone (`Shared`: the member spoke into a run's turn, an
errand's outcome arrived in theirs, the turn was running when Spark
connected, or it began before Spark could read from the sandbox which
conversations are in a turn). Five things hang on it.

- *A note and a change to a connector* are for a turn at the member's word
  alone that this Spark saw begin, and for a command run from it (above).
  A message at another word that goes into it, before the member's or
  after, leaves it refused to its end.
- *A scheduled run's messages start turns of their own* (see **Replies
  in**), in the main assistant's one conversation as in any other.
- *A run knows its own errands.* An errand is written down with the run
  whose turn handed it over, or went on with it by `efp assistant send --to`
  (`store.Errand.Run`; an outcome that comes back
  carries the run's word, so what that turn hands over is the run's too). A
  run of the main assistant waits for those, counts their work against its
  limit and stops them there. What the member has the main assistant hand
  over meanwhile, in the same conversation, is theirs: before, a run took
  every errand begun since its start for its own, waited for the member's,
  and at its limit stopped them without a word of it reaching the
  conversation. An errand handed over in a turn that is not one run's alone
  belongs to no run.
- *An errand goes on in a turn of its own.* `efp assistant send --to` puts
  more work into the errand's conversation, which the member can open and
  talk in. While a turn of theirs runs or waits there, nothing is sent:
  the errand fails with the reason, and the main assistant sends it again
  later or hands the work over anew.
- *A run's turn ends where the next begins.* The hub keeps, for each turn
  begun from Spark, how the turn before it ended (`chat.Standing.Before`: at
  whose word it was, whether it was shared, its reply, its error). A run
  that looks every two seconds and finds the conversation in a turn at
  another word, not shared with it, takes its own turn as over. It reads its
  end from there and does not follow, refuse or stop the next turn, the
  member's or another schedule's. Nor does it tell of it: while the window
  is in the notification area, that turn is told of as in any conversation,
  before the run has looked. Before, a run that started on the same tick as
  another followed the other's turn and showed as waiting on its request.

What this leaves: an errand's outcome that arrives in the member's turn, a
message of theirs that goes into a turn Spark began, and a turn of theirs
that outlived Spark's connection or began before Spark could read which
turns run each have a note or a change refused until they ask again in a
turn of their own; a run whose turn the member spoke into, or whose prompt
was sent before Spark could read which turns run, is recorded as stopped
at its limit while the turn goes on, and what that turn asks waits for the
member; and a run of the main assistant ends, as done, when its own
errands are back, though a turn it shared may have handed over more;
and when the member spoke last into a run's turn and the next turn began
before the run looked, the run has no reply of its own to read, so it is
over with none and a watch counts that check as not over (a run that
looks first reads the reply of the turn the member spoke into).

**What it does not do.** The main assistant knows of the work it handed
over, not of what the member does with another assistant directly. It does
not save a change to a connector: the member does, on the card. And nothing
is written down for it before a compaction: what lasts is what the member asked to have kept, and
the rest is found again only when it is looked for. A busy
assistant is not locked: the list says that it is in a turn, and an errand
sent to it is a conversation of its own. Removing the main assistant from
Spark leaves no main assistant.
