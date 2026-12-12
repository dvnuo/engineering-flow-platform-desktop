# Using Spark

Who Spark is for and how it is used day to day: the window, conversations, an
agent's questions, slash commands, what closing the window does, and the
languages.

**Contents** ([all documents](../README.md#documentation))

- [Who it is for](#who-it-is-for)
- [The window](#the-window)
- [Conversations](#conversations)
- [Questions](#questions)
- [Slash commands](#slash-commands)
- [Closing the window](#closing-the-window)
- [Languages](#languages)

## Who it is for

Two kinds of people use the app, and it asks nothing of the first that only
the second needs.

**Anyone who works with Lorica** and wants a window instead of the command
line. Agents, conversations, the MCP servers the platform provides in the
sandbox, the answers to an agent's questions, and instructions and skills
from a folder on their own computer all work with no account anywhere. The
app is downloaded from the Portal's `/desktop/download`, which asks for no
sign-in, and updates itself without one.

**Members of the EFP Portal**, who sign the app in to it (Connectors > EFP
Portal; the Portal decides who may). Signed in, the app adds what the member
has there: their connectors and the tools for them, the Portal's assistant
types as a source of instructions and skills for an agent, and a view of their
apps.

| | Without a sign-in | Signed in to the Portal |
| --- | --- | --- |
| Agents, conversations, questions, slash commands | yes | yes |
| MCP servers of the sandbox | yes | yes |
| Instructions and skills from a folder on this computer | yes | yes |
| Instructions and skills from an assistant type | | yes |
| Connectors of the Portal and their tools on this PC | | yes |
| Apps view | | yes |

## The window

Three columns, as in the EFP Portal:

- a rail that picks the view. At its top are Agents, for someone signed
  in to the Portal Apps, and Scheduled; at its foot, as on the Portal,
  Connectors, then Settings. The keys and commands are behind the link at the
  foot of Settings and behind `/help`;
- the list of that view: the agents with their conversations, the connectors
  (the MCP servers of the selected agent, then the EFP Portal and its
  connectors), the apps, or the scheduled conversations. Picking
  the view that is already open folds this column away. Drag its right
  edge to change the width for all views. Spark remembers the width on
  this computer. Double-click the edge to restore the default. With the
  edge focused, use the left and right arrows to resize or Enter to reset.
- the page the list opens: a conversation, the connectors (the one picked,
  then all of them, each with its switch), the apps as cards, or a schedule
  with its runs.

The list of conversations has a search (`Ctrl+K`, see "Conversations"), and
a conversation's row shows what it is doing: working, waiting for an answer,
or done with a reply not read yet.

The list shows the latest first, under Today, Yesterday and so on, until a
conversation is dragged to another place in it. From then on that
assistant's list keeps the member's order: a reply does not move a
conversation placed in it, and conversations started since come on top, the
latest first, until one is dragged too. *Sort by time* at its top goes back
to the latest first. The order is kept on this computer (the app's
`localStorage`), one for each assistant.

A conversation can be pinned from its row's menu (*Pin*): pinned ones stay at
the top of their assistant's list under *Pinned*, the latest pinned first,
over the headings or the member's order. They are not dragged; *Unpin* puts
one back where it was. A conversation deleted in Spark takes its pin along;
one deleted elsewhere just no longer shows. The pins are kept on this computer (`localStorage`), one list for each
assistant.

A long list folds. The selected assistant's row, clicked again, folds its
whole list away (its arrow points right, and the row shows the mark of the
most pressing of its conversations, as an assistant not selected does); a
heading (*Pinned*, *Today* and so on) folds its rows and shows how many it
holds, with the same mark. The open conversation stays in sight under a
folded heading. A part with more than 20 rows shows 20 and a line, *Show N
more*, that shows the rest until the part is folded; in the member's order
the whole list is that one part. A search lists what it found in a folded
list too. What is folded is kept on this computer (`localStorage`, beside the
order and the pins), and a dragged row dropped between rows with folded ones
in between lands right under the row above.

**Resizing.** On Windows the window has no frame: the page draws its three
buttons and resizes the window when the pointer presses within a few pixels
of an edge (Wails's runtime watches the pointer). A frame of another page
against the right or bottom edge (an app in the App tab, the Mobile tab's
Inspector, a page in Preview) would take the pointer there, so two
transparent strips lie over everything along those edges and keep it the
page's (`components/frame/Window.tsx`); the Browser tab's page, a window of its
own, stops short of the edges instead.

**A window of its own.** A conversation opens in a window of its own, from
its menu in the list or the button at the top of the conversation, so that
several can be worked in side by side. Such a window shows the conversation
and nothing else. Wails draws one window per program, so it is this same
program started again (`internal/desktop/window.go`): it holds nothing of its own and asks
the main window for everything over a connection on 127.0.0.1 that only it
has the key to, and hears what happens the same way (`internal/bridge`), so both
windows show the conversation as it goes. The list marks a conversation that
is open in a window of its own; that window, not the main one, flashes the
taskbar when its turn ends or it asks something. Opened again, the window
comes forward. A fork or a new conversation made in that window stays in
it. Closing the main window closes them all.

## Conversations

What the app does around a conversation, in the manner of the chat apps
people know:

- **Writing.** The **+** in the message box attaches files or a folder;
  files dropped on the window, and a screenshot pasted into the box, are
  attached too (a pasted picture is saved in the project folder's
  `uploads`). With the box empty, `↑` brings back the last message.
  `Ctrl+Z` and `Ctrl+Y` (`⌘Z` and `⇧⌘Z` on a Mac) undo and redo what is being
  written, the files and pasted texts beside it too; what an input method
  composes is undone as one word, not letter by letter.
- **A long pasted text.** A text of 10,000 characters or more pasted into
  the box does not fill it: it is kept beside the message as a chip,
  *Pasted text #1*, with its number of lines. A click opens it in the
  Preview tab, where it is read whole, changed (the chip follows), copied,
  saved as a file, or put back into the box as words. It goes with the
  message whole, and the message shows the chip again: there it opens to be
  read, and **Copy to draft** puts it beside the next message. Changing a
  message, sending it again and `↑` keep its pasted texts; a message being
  changed can have one taken off. In the message's
  own text it comes after what was typed, between a line
  `--- Spark pasted text v1: {"id":…,"name":…,"length":…} ---` and a line
  `--- End Spark pasted text ---`; the length is how the page finds its end
  whatever the text contains, and a text that does not come back as long as
  it was sent is shown as plain words, frame and all.
- **A folder.** A folder inside the project folder is named where it is. A
  folder from elsewhere is copied into the project folder's
  `uploads\<name>` (`<name>-2` and on when that is taken), because the
  sandbox sees the project folder only: at most 500 MB and 20,000 files and
  folders, without `.git`, `node_modules` and links (a link or junction
  could lead outside the folder). A whole drive, and a folder that holds the
  project folder, are refused. The message names the folder with a trailing
  `/`, and the copy stays for later turns.
- **Sending while a turn runs.** A message sent while the assistant works
  waits, as in Claude Code: it is listed above the message box and goes when
  the turn has ended. Several go one by one, each when the turn before it has
  ended. Each has three buttons: **Edit** puts it back into the box (so does
  `↑` in an empty box, for the last one), **Send now** sends it at once, and
  the cross takes it off. Sent at once, a message joins the turn that runs:
  OpenCode takes it at the turn's next step, and the reply answers it before
  the turn ends; `Ctrl+Enter` (`⌘Enter` on a Mac) sends what is in the box
  that way without waiting. A turn that is stopped, or that failed, sends
  nothing of what waited: it comes back into the box, before what was being
  written there, with its files and pasted texts. A turn that itself waits
  for the member (a permission, a question) takes a message at once. What
  has no turn left to wait for comes back into the box too: after a send
  that failed, or when the assistant's connection is lost. What waits is
  kept by the window it was written in: it is lost with a conversation's own
  window when that is closed, and the main window does not send it into a
  conversation that was opened in a window of its own meanwhile (it is back
  in the box there).
- **Context.** Beside the model button, a ring shows how much of the model's
  context window the conversation uses (the last reply's input, output and
  cache against the model's limit from OpenCode); its menu gives the numbers
  and compacts the conversation. It turns amber at 80% and red at 95%. The
  plan's quota is not shown: the model proxy keeps it and offers no way to
  read it.
- **Model and thinking effort.** Below the box on the right, beside the
  context ring, one button names the model
  and the thinking level picked, as in Claude Code. Its menu lists the
  platform's default, then under each provider's name the newest model of
  each family and the one picked; the older ones are under **More models**,
  by provider too. In a provider the families come in the order of their
  newest model's name (numbers read as numbers), each newest first; two
  models of one provider with one name (a dated id beside the plain one)
  show their ids. A family and its
  newest model are OpenCode's (`family` and `release_date` in
  `GET /provider`, from models.dev), by provider; a model without a family
  gets one from its id without its numbers (`gemini-3.7-flash` is a
  `gemini-flash`). **Thinking effort**, for a
  model that has levels, opens the levels OpenCode lists for it (its
  variants: for example off, low, medium, high, extra high, max), so the
  choice differs from model to model. Each assistant keeps its own model and
  level, whichever window picks them: a pick shows at once in the main window
  and in every window of one conversation. The level stays when the model
  changes; a model without it gets the nearest lower level that still thinks,
  and its default when it has none, which the menu says. `/effort` shows or
  changes it, as in Claude Code. For the main assistant the first entry is
  the model named for main assistants, when the build names one (The main
  assistant, Its model), and the platform's default is a model like the
  others in the list.
- **The messages.** A message of the member can be copied, or changed and
  sent again, which takes back what followed it (OpenCode's revert). The last
  reply can be written again, unless the message it answers is an errand's
  outcome, which Spark sent into the main assistant's conversation. The new
  message goes to the top of the window
  and the reply is written below it, without the view moving; a button takes
  the view to the end. Text comes in evenly rather than in the chunks the
  stream delivers, and what appears or opens comes in with a short motion
  (none with animation effects turned off in Windows).
- **Quoting a reply.** Words selected in a reply get a **Quote in reply**
  button over them. It puts them beside the message that is being written,
  as a card above its box, as Claude does: two lines of them, all of them on
  a click, and a cross that takes them off. The box keeps only what is
  typed. More can be quoted, each once, and `Ctrl+Z` takes the last back.
  They go with the message as Markdown quotes (`> ` before each line) before
  its words, or after them when the message is a command, which has to begin
  the message to be run; nothing else is sent than before. A sent message
  shows them as quoted blocks of its own, two lines each until clicked. A
  message that is taken back (edited, brought back with `↑`, one that waits
  for the turn's end, forked) has them as cards again: the quotes a message
  begins with are read as such, also where they were typed by hand, and a
  quote among the words stays among them. Only the words and code of one
  reply are quoted: not its steps, its buttons or a diagram, and not a
  selection that runs into another message. While words are being selected
  the view stays where it is though the reply is still being written; a
  click that selects nothing changes nothing.
- **Pictures.** A picture attached to a message or pasted into it shows as a
  small picture in the message, and so does a picture a reply shows from the
  project folder; a click opens it full size, where two buttons copy the
  picture and save a copy of it. Only pictures inside the project folder are
  shown.
- **Rich replies.** A reply draws math (`$...$` and `\(...\)` in a line,
  `$$...$$` and `\[...\]` as a block, with KaTeX; a dollar sign before a
  number stays a price), a `mermaid` block as a diagram once the reply is
  written (mermaid in its strict mode, on this PC, following the light or
  dark look), and a `csv` or `tsv` block as a table. An `html` or `svg`
  block has a **Preview** button. A file of the project folder named in a
  reply opens in the Preview tab: a link to it (`workspace:output/x.pptx`,
  `/workspace/...` or a path relative to the project folder), and code that
  names one (`src/app.ts`, `src/app.ts:42`).
- **The panel beside the conversation.** The buttons at the top of a
  conversation, next to the one that opens the project folder, open a panel
  in three tabs, Files, Preview and Terminal, as in Claude Code's desktop
  app. Its left edge sets its width, which is kept; Escape closes it (but
  not from the terminal, which takes Escape itself); `` Ctrl+` `` opens and
  closes the terminal from anywhere in the conversation.
- **Files.** The assistant's project folder as a tree, one folder read at a
  time on this PC (the sandbox sees the same folder as `/workspace`).
  Folders come first; the app's own `.spark` folder and `.git` are left
  out, and at most 2,000 entries of a folder are listed. A file opens in the
  Preview tab. The folders shown are read again when a turn of the
  assistant ends, when the window comes back to the front, and with the
  refresh button. A right click on a file offers to copy the file, copy its
  path on this PC, save a copy and show it in its folder; on a folder, its
  path and showing it.
- **Terminal.** A shell inside the assistant's sandbox, in `/workspace`: the
  same machine the assistant works on, with the same files, programs and
  network. One shell per assistant; it keeps running while the panel is
  closed or another tab is shown, and every window that shows the
  assistant (a conversation's own window too) shows the same shell. `Ctrl+C`
  copies what is selected and is `Ctrl+C` to the shell otherwise; `Ctrl+V`
  pastes. When the shell ends (`exit`), **Start again** opens a new one; the
  button at the top of the tab ends it and opens a new one at once. A
  sandbox that is not running shows a Start button instead. How it gets
  there: `lor exec` is plain pipes, not a terminal, and gives the program
  no standard input at all, so a small Python program the app writes into
  `.spark` (`internal/terminal/terminal.py`) gives the shell a pseudo
  terminal inside the sandbox. What the terminal draws comes back on lor's
  output as lines of base64 text; what is typed and the size go the other
  way through the project folder, one small file per message in
  `.spark/terminal/<name>/`, written whole and then renamed, and the
  helper takes them in order. Spark says it is still there every ten
  seconds; the helper hangs the shell up when the terminal is closed, when
  its folder goes away, or after a minute with no word from Spark, and says
  which. It needs `python3` in the sandbox, and says so when there is none.
- **Preview.** The Preview tab shows a file of the project folder, opened
  from a reply, from Files, from a file attached to a message, or from the
  button of a step that wrote one: a page (HTML, with its styles,
  scripts and pictures from the project folder), a PDF in the browser's own
  viewer, a picture, a video or a sound, Markdown, code and text, a table of
  values, an Excel workbook (`.xlsx`, read on this PC: the values as Excel
  shows them, a tab for each sheet, at most 5,000 rows and 200 columns), a
  Word document (`.docx`, turned into HTML on this PC and cleaned), and a
  mermaid file. A page runs its scripts sandboxed, with no network: it loads
  only from the project folder, so the panel shows what an assistant built
  and sends nothing anywhere. A file shown is shown anew when the assistant
  writes it again. The tab's buttons read it again, open it in the
  computer's own app (documents and media only: never a program, a script,
  or a page, whose scripts a browser would run with the network), and show
  it in its folder. A presentation is not drawn: it opens in PowerPoint.
- **Taking it to this computer.** What the Preview tab shows can be taken out
  of the project folder with two buttons at its top. **Copy** puts it on the
  clipboard in the form that pastes best: the text of Markdown, code and
  text; a table of values or the sheet shown of a workbook as cells (text
  with tabs between them, and a table for Excel or a mail up to 50,000
  cells); a Word document as formatted text; a picture, an SVG file or a
  diagram as a PNG picture (an SVG and a diagram drawn on white at 1,200
  pixels wide or more, a diagram in its light colours whatever the look); the
  source of a page a reply wrote; and for a PDF, a video, a sound, a page of
  the project folder or a file Spark does not show, the file itself, as the
  file manager copies one, to paste into a folder, a mail or a chat.
  **Download** asks where and saves a copy of the file, starting in the
  Downloads folder and after that in the folder last saved to; a file with
  the same name is replaced only after the dialog asked. A page, a picture or
  a diagram that is only in a reply is saved as `page.html`, `picture.svg` or
  `diagram.png`. A right click on the tab offers every way there is: the
  other form (the text of a table, the source of a diagram), the text
  selected, the file itself, its path on this PC, *Save as a PNG picture…*
  for an SVG file and a diagram, the source of a diagram of a reply, and the
  two buttons that open the file and show its folder. A page and a PDF keep
  the browser's own menu inside their frame. Where only the start of a large
  file is shown, only that start is copied, and Spark says so; Download and
  *Copy the file* always take the whole file. The page puts text and pictures
  on the clipboard itself, and Go does where the browser engine refuses; a
  file goes on the clipboard, and is saved, through Go. Only a file of the
  project folder can be taken, never a folder; what the page hands over to be
  saved is a picture, a page or text under a name Spark cleans, never a
  program or a script.
- **Fork.** Under a reply, Fork copies the conversation up to that reply into
  a new one. On a message of the member, it copies what came before the
  message and puts the message in the new conversation's box, to change and
  send there. `/fork` copies the whole conversation, without what an undo
  took back (OpenCode's fork, at a message).
- **Sharing.** A member signed in to the Portal can share a conversation,
  from its menu in the list or the button at its top, as conversations are
  shared on the Portal: a read-only copy goes to the Portal and is opened at
  a link in a browser by the member's group, by every member of the Portal,
  or by anyone with the link where the Portal allows that. The copy holds the
  messages, each step as one line and the attached pictures; the model's
  reasoning and what the tools printed stay on this PC. Sharing again brings
  the copy up to date, and the audience can be changed or the copy taken
  back. Without a sign-in to the Portal there is no sharing.
- **The work.** The steps of a turn (one call of the model each, and the
  tools they run) show as they happen and fold into one line once the turn
  ends. A tool row says what it did in words, with its input and output when
  opened; an edit shows its diff, a to-do list its items, and the model's
  reasoning stays folded. Under a reply: the model, its thinking level when
  one was picked, how long the turn took, and, on hover, its tokens and cost.
- **Search.** The search above the list finds the selected assistant's
  conversations by their titles and by what was said in them, the member's
  words and the assistant's: every word, in any order and any case, in the
  title or in one message (a piece of a Chinese sentence is found as it is).
  Each conversation found shows the first message with the words, a piece of
  it around them with the words marked, and how many more messages have
  them, newest conversation first; `↑` `↓` and `Enter` pick one from the
  box. Opening one goes to that message with the find bar on the words. The
  search runs on the Go side (`internal/chat/search.go`) over the copies of
  the conversations kept on this computer, which the app writes when a
  conversation is opened and when a turn ends, so it is quick and works
  while the assistant is stopped; their text stays in memory between
  searches and is read again only when a copy changes. Folded steps (what a
  tool printed, the model's reasoning) are not searched. A conversation with
  no copy yet has only its title searched: while the assistant is connected
  the app fetches those in the background, newest first, and the results
  fill in as they come; while it is stopped the list says how many were left
  out.
- **Find in the conversation.** `Ctrl+F` (`⌘F` on a Mac) opens a small bar
  over the conversation, as a browser's find does: the words in that order,
  in any case, marked where they are, with the count; `Enter` and
  `Shift+Enter` go to the next and the previous, `Esc` closes it. It starts
  at the first place in view and follows the conversation as a reply is
  written. It looks through the conversation as it is drawn, so what an open
  step shows is found and what a folded step holds is not. Words selected in
  the conversation are what it looks for. In the terminal `Ctrl+F` stays the
  shell's. The marks use the CSS Custom Highlight API, which leaves the
  page's elements alone; a web view without it selects the place found
  instead.
- **What the agent waits for.** A permission request or a question comes
  right after the step that asks it and takes the keys: `Enter` answers with
  the button that has them, `Esc` refuses a permission. Which requests come
  depends on the conversation's permission level, picked beside the model
  under the message box (`Shift+Tab` goes to the next one): see
  [Permission levels and plans](PERMISSION-LEVELS.md). When a turn ends or
  asks something while the window is in the background, the taskbar button
  flashes.
- **Pictures and GitHub Copilot.** The company has switched pictures off for
  GitHub Copilot: a request that holds one is turned down ("Vision has been
  disabled for your enterprise, organization or user"). OpenCode keeps a
  picture a tool returned (its read tool on a screenshot) with the
  conversation and sends it with every later request, so one picture left a
  conversation where nothing more could be said. Spark keeps Copilot from
  pictures in two ways (`internal/chat/pictures.go`). The server's
  configuration names each `github-copilot` model as taking text only
  (`provider.github-copilot.models.<id>.modalities.input`), so OpenCode
  sends a line saying it cannot read the picture in its place and the turn
  goes on; the models are those the server listed, kept in
  `.spark\text-only-models.json`, and the server is started once more when
  they change (a model that had a context window and lists none any more is
  one only that configuration keeps, and is left out). And before a message,
  a command or a summary goes to a Copilot model, the pictures kept in the
  conversation are taken out of it (OpenCode's `PATCH
  /session/{id}/message/{id}/part/{id}`): a tool's result keeps its words and
  says the picture was removed. That covers Claude models, which OpenCode
  sends a tool's picture to through Anthropic's interface whatever the
  configuration says, and a conversation begun with a model that sees
  pictures. Gemini on Google Vertex, the sandbox's default, sees pictures and
  is left alone; Copilot's own Gemini is Copilot's. A turn Copilot turned
  down says, under the error, that the next message goes. `efp app shot`,
  `efp browser shot` and mobile-auto's screenshot tell the agent to use
  `inspect-image` on a Copilot model.

Keys: `Enter` sends, `Shift+Enter` breaks the line, `/` opens the command
menu, `Esc` stops the turn or closes a menu or dialog, and with `Ctrl` (`⌘`
on a Mac) `N` a new conversation, `K` the search, `F` finds in the open
conversation, `B` folds the list column, `,` Settings, and `+`, `-` and `0`
make the conversation's text larger, smaller and its usual size.

**Settings** has the language and the look, which take effect when picked,
the size of the conversation's text (80% to 160%, in steps of 10) and its
width (standard, wide, or the whole window), kept on this computer,
and under Advanced, open by itself only while `lor` has not been found,
demo mode, the Portal's address and where `lor` is, which are saved
together.

## Questions

When an agent asks instead of guessing (OpenCode's question tool), the
question appears in the conversation with its options; several questions
can come at once, and a question may allow several answers or an answer in
the member's own words. One question with one answer is answered by the
click. Dismissing a question ends the turn, as it does in OpenCode's own
interface, and stopping a turn takes its question away with it. A question
that was waiting while the app was closed is shown again when the app
connects to the agent.

## Slash commands

`/` in the message box lists three groups: commands, skills and MCP prompts.
Skills, MCP prompts, `/init` and `/review` come from the OpenCode server
(`GET /command`). The commands OpenCode's terminal interface has built in are
not listed by the server, so the app carries them out itself, each through
the server call the terminal interface uses (`frontend/src/commands.ts`):

| Command | What it does |
| --- | --- |
| `/new` (`/clear`) | a new conversation |
| `/compact` (`/summarize`) | summarizes the conversation to free up context |
| `/undo`, `/redo` | takes the last message and its reply back (the text returns to the message box), and brings it back |
| `/fork` | copies the conversation into a new one |
| `/rename <title>` | renames the conversation |
| `/effort [level]` | shows the thinking level and those the model has, or picks one; `auto` goes back to the model's default (Claude Code's command; OpenCode's terminal cycles the levels with `Ctrl+T`) |
| `/export`, `/copy` | the conversation as Markdown, to a file or the clipboard |
| `/mcps` (`/mcp`, `/status`) | opens the Connectors view |
| `/help` | the list of commands and keys |

A skill is sent by the app, as Claude Code sends one: the message is what was
typed (`/pptx a deck on Q3`), and the skill's text (`GET /command` lists it as
the command's `template`) goes with it in a `synthetic` part, which OpenCode
sends to the model and no client shows; the conversation shows it folded
under the message. OpenCode's own command call (`POST
/session/{id}/command`) would make the whole skill the user's message. That
call still runs the other commands and a skill whose text runs a shell
command as it is used (`` !`…` ``), which only OpenCode does; such a message,
whose text is the command's whole template, shows as the command, with the
words typed after it when the template takes them at its end, and its full
text folded under it (`internal/opencode/command.go`).

Left out on purpose: `/models` (the model menu is in the message box),
`/themes` and `/editor` (Settings), `/sessions` (the list), `/connect`
(models are set up by the platform), `/share` (it would upload the
conversation to a public service) and `/exit`. Not done yet: `/agents` and
`/timeline`.

## Closing the window

Closing Spark's window on Windows asks what it should do
(`internal/desktop/background.go`): **Minimize** (keep running in the
notification area), or **Quit**. The question says how many replies are still being
written; Escape or its X keeps the window. **Don't ask again** keeps the
answer, and Settings (**When I close the window**: Ask, Minimize, Quit)
shows and changes it. Should the page not show the question within three
seconds, Spark goes on in the background, as it did before it asked. Kept
running, what goes on keeps going: a reply being written, scheduled
conversations, open apps, terminals and the browser beside a conversation.

- **Windows.** The page's close button, Alt+F4 or the taskbar's Close ask
  (or do what was chosen); kept running, the window is hidden and Spark's
  icon put in the notification area (`internal/nativewin/tray_windows.go`).
  A click on the icon opens Spark; its menu opens or quits it. Starting Spark
  again shows the window too. The first time in each run of Spark, a
  notification says how to quit. A window closed while already hidden stays
  in the background whatever was chosen.
- **While hidden there**, the member hears through the system's
  notifications of a reply that is ready and of an assistant that asks for an
  answer or a permission, titled with the conversation's name; a click opens
  that conversation. Not of a conversation shown in a window of its own, nor
  of a turn a scheduled run follows, which tells of itself. A turn begun at
  another word after the run's, the member's next message or another
  schedule's prompt, is not the run's, and is told of.
- **The icon's mark.** A notification is on the screen for a few seconds,
  and Windows shows none while the member presents or has asked not to be
  disturbed. So from the first thing the member is told of while the window
  is hidden, a scheduled run's end among them, the icon carries a red dot
  and says what waits in place of its own words: the newest, and how many
  conversations there are. Opening Spark from the icon, or by starting it again, shows
  that conversation, and the mark is gone once the window is shown. Windows
  may keep the icon among its hidden ones, behind the arrow, until the
  member drags it onto the taskbar.
- **A Mac.** The red button hides Spark (Wails' `HideWindowOnClose`); its
  Dock icon brings it back and Quit in that icon's menu ends it. No
  notifications of replies: Spark does not learn there that it was hidden.
- **Quitting.** Quit in the icon's menu ends Spark, as does an update that
  replaces the build, and signing out of the computer or shutting it down.

The browser's pages stay in the hidden window, so an assistant can still use
them. A picture of Spark's window (`efp app`) cannot be taken until the
member opens it again: the assistant is told so.

## Languages

English, Simplified Chinese and Traditional Chinese, under the EFP Portal's
codes and rules: `en`, `zh-Hans`, `zh-Hant-HK`. Traditional Chinese uses Hong
Kong vocabulary (設定, 預設, 檔案, 訊息, 伺服器, 網絡) and was written from the
English, not converted from the Simplified table. With nothing chosen in
Settings the app follows the system: Hong Kong, Macau, Taiwan, any `zh-Hant`
and Cantonese get Traditional, other Chinese gets Simplified. The tables are
in `frontend/src/i18n`, a file for each language.
