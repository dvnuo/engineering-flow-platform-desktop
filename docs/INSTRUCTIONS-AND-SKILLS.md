# Instructions and skills

An agent can be given instructions (what it is told about itself and its
work) and skills (what `/` lists and the model picks from). They are chosen
when the agent is made (New agent > Instructions and skills) and changed
later from the agent's menu (Instructions and skills...). There are two
sources, and one mechanism behind both.

**Contents** ([all documents](../README.md#documentation))

- [Where they come from](#where-they-come-from)
- [How the agent gets them](#how-the-agent-gets-them)

## Where they come from

**A folder on this computer**, for anyone. It is laid out like this, and
needs only one of the three:

```
AGENTS.md                  what the agent is told
instructions/*.md          more of the same, one subject a file
skills/<name>/SKILL.md     one folder a skill, with whatever the skill needs
```

The skill folders may also sit at the top of the folder, as they do in a
skills repository, so a checkout of one can be picked as it is. Names are
found in any case (`agents.md`, `skill.md`).

Beside them, the folder may say how a conversation starts, as the agent
settings repository does for the Portal's chat:

```
portal/welcome.md          words under the greeting, in Markdown
portal/cards.yaml          the prompts a new conversation offers
```

The start screen then shows the welcome under the greeting, and the cards
(six, and the rest a click away) in place of the app's own three
suggestions. A card sends its prompt at once, or first asks for what it
needs: one value put in place of `{{input}}`, or a small form whose fields
(text, a longer text, a choice, a file, which is attached) go into its
`template`; an optional field left empty takes its line of the template
with it. The rules are the hosted runtime's (its
`gateway/personalization.py`): at most 12 entries, a card needs a title and
a prompt or a whole form, a form with one bad field is dropped, and of a
source's `params` the first eight are kept in the order the file has them.

A field or an input that names a `source` (the member's Jira issues, pull
requests, branches, failed builds, AWS accounts...) picks from that list, as
the Portal's chat does. Spark asks the Portal for it with the sign-in (its
`/api/desktop/suggestions`, section 15 of the Portal's
`docs/DESKTOP_CONTRACT.md`), and the Portal reads it with the member's own
connector settings: Spark repeats none of that. A card of one value shows
the list under its box as the dialog opens and sends a pick at once; a
form's field opens its list when the box is clicked or reached, and a pick
fills the field and, from the row, the empty fields it knows (a branch
fills the branch it merges into). Typing two letters or more searches the
Portal; what is typed can be sent all the same. A `{{field}}` in `params`
is the value of that field, so a list of paths follows the repository
picked. What the member picked or typed before for that card's field comes
first, kept on this computer as the Portal keeps it in the browser. A
connector not set up says so, with a way to its settings. Not signed in, a
Portal that does not offer the list, and the one list Spark cannot use (the
Portal's hosted mobile test runs) leave a plain text box. The two files are not copied into
the project and the agent never reads them, so changing them starts no
OpenCode again. A `cards.yaml` that is not YAML is listed in the dialog
under what was left out; the kit is used all the same.

**An assistant type of the EFP Portal**, for a member who signed in. The
Portal lists its assistant types with the sign-in, and hands out a type's
instructions and skills as a zip in the same layout. The app keeps the
download in `%APPDATA%\Spark\tools\kits\<type>` and asks the Portal
each time the agent starts whether it has a newer one. When the Portal cannot
be asked (no network, the sign-in ended, the type was withdrawn), the agent
starts with the copy from last time and the dialog says why.

## How the agent gets them

**What the app does with them.** Each time the agent starts, the app copies
the source into `<project>\.spark\kit` and starts the agent's OpenCode
with a configuration (`.spark\opencode.json`) that names the
instruction files and the skills folder. The skills themselves are never
changed; the copy is, where OpenCode needs it: a skill's file is written as
`SKILL.md` with a `name` (lower case, digits and dashes, at most 64
characters) and a `description`, whatever else its front matter holds. A
skill without front matter, with a name another skill has, or one that
cannot be copied is left out, and the dialog lists it with the reason. A
folder with more than 5000 files or 128 MB is refused, so that a home folder
picked by mistake is not copied into a project. A copy that holds the same
files already is left untouched; one that was changed in the project folder
is written again. With
instructions, the agent also gets a short note of the app's own
(`.spark\DESKTOP.md`) that says where it is running and that tools its
instructions name but its tool list lacks do not exist here: instructions
written for assistants the Portal hosts are used unchanged.

**When a change takes hold.** OpenCode reads instructions and skills when it
starts. Saving a source, pressing Update now, or connecting to an agent
brings the source in again; when it differs from what the agent's OpenCode
was started with, that OpenCode is started again. A turn that is running is
not interrupted, and nothing is changed under it: the copy in the project
folder and the configuration stay as that turn's OpenCode was started with,
the agent keeps its connection (and a tool it is running on this computer),
and the dialog says that the agent keeps the earlier set for now. The new
one takes hold once the turn is over, with Update now or the next time the
agent starts. Change the files at their source, not in the project folder,
where they are overwritten.
