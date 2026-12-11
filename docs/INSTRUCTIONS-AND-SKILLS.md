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
needs only one of these:

```
AGENTS.md                            what the agent is told
instructions/*.md                    more of the same, one subject a file
instructions/skills/<name>/SKILL.md  a guide: part of the instructions, loaded when needed
skills/<name>/SKILL.md               one folder a skill, with whatever the skill needs
```

The skill folders may also sit at the top of the folder, as they do in a
skills repository, so a checkout of one can be picked as it is. Names are
found in any case (`agents.md`, `skill.md`).

A guide is a part of the instructions that an agent loads only when its
instructions say it needs it: a folder under `instructions/skills` that
holds `SKILL.md` (or `skill.md`), as the agent settings repository lays
them out. An assistant the Portal hosts reads a guide as a file, at the
path its instructions give. Here a guide is a skill named as its folder,
read after the skills folder's own. It is copied to
`.spark\kit\skills\<name>` with the other skills and nowhere under the
instructions, so the model is sent its name and description with the list
of skills, and its text only when it loads it with the skill tool. A guide
is left out, and the dialog lists it under what was left out with its path
(`instructions/skills/<name>`) and the reason, when:

- a skill of the skills folder has its name (the skill stays). That skill
  is then where the note says the guide is, so the note says, on a line of
  its own, that the kit's own skill of that name is not the guide and that
  the guide cannot be loaded here;
- its front matter says `hosted_only: true`, which marks a guide for
  assistants the Portal hosts (`yes`, `on`, `y` and `1` count as true, and
  the key is found in any case and with a dash or a space for the
  underscore), or gives `hosted_only` a value that is neither true nor
  false;
- its folder's name is not a skill's name as it stands (lower case, digits
  and single dashes, at most 64 characters), since the instructions name a
  guide by its folder; the `name` its front matter gives is not used;
- its folder's name is one Windows keeps for a device (`con`, `prn`, `aux`,
  `nul`, `com0` to `com9`, `lpt0` to `lpt9`), which only a Mac or Linux
  folder can have;
- it would be refused as a skill: no front matter, or front matter that is
  not YAML. A description with a colon and a space in it has to be in
  quotes, though OpenCode itself reads such a file.

As with skills, a hidden folder, a folder that is a link and a `SKILL.md`
that is not a file are not read, and are not listed. A `SKILL.md` below the
top of a guide's folder is not copied, and is listed: OpenCode would offer
it as a skill of its own. A file at the top of `instructions` is an
instruction as before, and `instructions/skills` is none.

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
instruction files and the skills folder. OpenCode keeps one list of folders
of skills, and Spark's would replace the one the project's own configuration
gives (`skills.paths` in `opencode.json`, `opencode.jsonc` and the same in
`.opencode`), so Spark's list holds those folders too, after the kit's. The
skills themselves are never
changed; the copy is, where OpenCode needs it: a skill's file is written as
`SKILL.md` with a `name` (lower case, digits and dashes, at most 64
characters) and a `description`, whatever else its front matter holds. A
skill without front matter, with a name another skill has, or one that
cannot be copied is left out, and the dialog lists it with the reason. A
folder with more than 5000 files or 128 MB is refused, so that a home folder
picked by mistake is not copied into a project. A copy that holds the same
files already is left untouched; one that was changed in the project folder
is written again. With
instructions or guides, the agent also gets a short note of the app's own
(`.spark\DESKTOP.md`). It says where the agent is running, and that tools
its instructions name but its tool list lacks do not exist here. It also
says that a guide its instructions give as
`instructions/skills/<name>/SKILL.md` is here only the skill `<name>` whose
location ends in `.spark/kit/skills/<name>/SKILL.md` (in the sandbox,
`/workspace/.spark/kit/skills/<name>/SKILL.md`); that the location is to be
checked in the skill list before the guide is loaded with the skill tool;
that a skill of that name with any other location is the project's own and
not the guide, is not to be loaded or answered from, and the guide is then
said not to be found here, as when a skill that was loaded names a base
directory outside `.spark/kit/skills`; that a guide is never read from the
project folder; and that a guide the skill list does not have with such a
location cannot be loaded here, does not apply when the instructions mark it
for Portal-hosted assistants only, and is otherwise said to be missing. The
note gives the location by its end: the path a sandbox's OpenCode shows has
not been seen, and an OpenCode the tests run on this computer shows it under
the project folder, on Windows with `\` between its parts. Instructions written
for assistants the Portal hosts are used unchanged. The note is written
again each time the kit is brought in, and its text is no part of what
decides whether OpenCode is started again, but for the skills it names of
the project's own (below).

OpenCode (1.19.6) also offers the skills a project folder holds itself:
every `SKILL.md`, in any case, however deep, in `.opencode/skill`,
`.opencode/skills`, `.claude/skills` and `.agents/skills`, and in the
folders the project's own configuration names under `skills.paths`. It
follows links to folders (`npx skills add` links `.claude/skills/<name>` to
`.agents/skills/<name>`), and searches `node_modules` too. It skips hidden
folders under `.opencode` and in the configuration's folders, but not under
`.claude/skills` and `.agents/skills`. It names a skill by the `name` in its
front matter, which it reads leniently: front matter that is not valid YAML,
such as an unquoted value with `: ` in it or one that starts with a
backtick, it puts right and reads again, and an opening `---` may have more
after it on its line. One with a guide's name may be offered in place of the
guide, and its location then shows that it is not the guide. Each time the
kit is brought in, Spark searches the project folder as OpenCode does,
through links (a link back into a folder it lies in is not followed round
again) and reading front matter as leniently: where it is not valid YAML, the
name is taken from its `name:` line. The note names every such skill on a
line of its own, with its folder: it has the name of the guide and is not
the guide, and when the skill list gives the guide's name that location, the
skill is not to be loaded and the guide is said not to be had here. The same
goes for a skill of the project's own with the name of a guide that the kit
left out for a skill of its own. The line is there only while such a skill
is. OpenCode reads skills when it starts, so the skills the note names are
part of what decides whether it is started again: the skills it offers are
then the ones the note names. OpenCode also reads skills in the home folder
and in every folder above the project up to its git repository's top (or the
file system's, outside a repository); in a sandbox those are the sandbox's
own and `/`, which Spark cannot see.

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
