# How Spark works

How Spark creates and starts sandboxes and talks to OpenCode in them, what it
tells the Portal of its use, where the code is, and how the window looks.

**Contents** ([all documents](../README.md#documentation))

- [Creating and starting sandboxes](#creating-and-starting-sandboxes)
- [How it talks to OpenCode](#how-it-talks-to-opencode)
- [Usage on the Portal](#usage-on-the-portal)
- [Layout](#layout)
- [Look](#look)

## Creating and starting sandboxes

`lor run`, which creates a sandbox and starts a stopped one, expects a person
at a terminal and refuses to work through pipes. The app gives it a console of
its own that has no window (a Windows pseudo console), so nobody has to run
`lor` in a terminal first:

- **New agent** asks for the project folder's name under that folder
  (Browse picks one inside it; one outside is refused where it was picked)
  and, if the member likes, a display name, makes the folder when missing,
  and runs
  `lor run opencode -w <folder> --name <name> -- --version`
  there; the trailing `--version` makes the agent print its version and return
  instead of opening its full screen;
- connecting to an agent whose sandbox is stopped runs
  `lor run <name> -- --version` the same way, then checks with `lor exec` that
  the sandbox answers;
- if lor opens the agent's screen all the same and never returns, the app
  closes the console once `lor ls` shows the sandbox running;
- what lor prints in that console is what the app shows when a step fails.

If lor still refuses, the New agent dialog shows the command to run in a
terminal, and **Add** takes the sandbox over afterwards.

**Names.** An assistant has a name and may have a display name. The name is
fixed: it is its sandbox's name, the key of everything Spark keeps of it,
and what the main assistant writes in `efp assistant send`. Spark makes it of
the project folder's name (`nameFromFolder` in `internal/desktop/agents.go`):
ASCII letters, digits, `-` and `_` are kept, each run of anything else
becomes one `-`, a `-` at either end is dropped, and what is left is cut to
60 characters; a folder's name with none of them gives `assistant`. When an
assistant of Spark's has that name, its display name or one of its last five
display names, or a sandbox that `lor ls` lists has that name, as names are
compared (below), it gets `-2`, `-3` and so on; so does a name Windows keeps
for a device (`CON`, `PRN`, `AUX`, `NUL`, `COM0` to `COM9`, `LPT0` to
`LPT9`, in any case), which no folder can have, and `opencode`, the word
`lor run` takes for its agent. Spark's copy of an assistant's conversations
is kept in a folder named after it, with a `~` after a device's name for a
sandbox added under one. When `lor ls` fails, no name is made, as it could
be a sandbox's: the dialog says that Spark could not list the sandboxes and
that trying again usually works.

The dialog shows the name under its fields as the page works it out from
the list it has (`newName` in `frontend/src/names.ts`, read again as the
dialog opens), number included. When the number is there because a sandbox
Spark does not manage has the plain name, as after an assistant was removed
with its sandbox kept, the dialog says so under the name: if that sandbox is
this folder's, **Add** takes it over; Create makes a new one with the number.
After a Create that failed, the command the dialog shows names the sandbox
as that Create named it (Spark keeps the name for ten minutes): lor may have
made it before it failed, and then it is in the list to be added.

The display name is what the member calls it, and the page shows it in the
assistant's place everywhere: the list, the conversation, pickers, cards,
notices and dialogs. Where which assistant it is matters (its dialogs, a
row's tooltip) the name is beside it in muted text. **Rename…** in the
assistant's menu changes it; cleared, the assistant is shown by its name
again. A display name is one line of at most 64 characters, with a letter,
a digit or a sign that shows and without a character that shows nothing (a
Unicode format character: a zero-width space or joiner, a mark of
direction, a soft hyphen, a byte order mark). It is not another assistant's
name or display name, nor the name of a sandbox `lor ls` lists (when `lor
ls` fails, only the assistants are asked). Names are compared after NFKC,
without the characters that show nothing (and Hangul and Braille fillers
and variant marks), in lower case (`nameKey` in `internal/desktop/titles.go`
and in `names.ts`): `ｏｐｓ` is `ops`, and `é` written as one character is
`é` written as two. The assistant's own name as a display name is no
display name. Spark keeps the last five it had (`titles` in `agents.json`)
to tell the main assistant who is meant when it writes one of them. Left
empty when the assistant is made, the display name is the folder's name,
trimmed, if that differs from the name made of it, no assistant or sandbox
has it and no assistant was shown so before, so a folder called `账单 v2`
gives the name `v2`, shown as "账单 v2", and a folder `billing` beside a
sandbox `billing` gives `billing-2`, shown by that name. The check of a new assistant's names and
the writing of it are one step: a display name another window gives another
assistant while the sandbox is made is not kept, and the new assistant is
shown by its name. **Add** refuses a sandbox named as another assistant is
shown.

A project folder is one assistant's. **New agent** and **Add** refuse a folder
that another assistant already has, before a folder or a sandbox is made and
before anything is written into the folder. The refusal names that assistant
and its folder and says what to do: choose another folder, or remove that
assistant first. After it the New agent dialog shows no command to run in a
terminal, since a sandbox made that way would be refused by Add. Two
assistants over one folder would share its `.spark`: each would answer the
other's tool calls, so a call would run twice and as the wrong assistant, and
each would write its commands and instructions over the other's.

One folder is one folder however its path is written (`sameFolder` in
`internal/desktop/agents.go`). For the part of a path that exists the system
is asked (`os.SameFile`), and it sees through a separator at the end, a link
or a junction, another case where case does not count, a short name, and the
`\\?\` and UNC ways of writing a Windows path. What a path names below that
part is not there yet, so those names are compared, without regard to case on
Windows and on a Mac. This holds for a folder that is to be made and for the
folder of an assistant that is not there now: it stays that assistant's, and a
refused New agent does not make it. When not even the drive is there, the
whole paths are compared as names.

A folder inside another assistant's folder, or one that holds it, is refused
too, as New agent and as Add (since 0.62.0): the outer assistant's sandbox
would see the inner one's `.spark` among its files and write it. The two are
compared as written and with their links and junctions followed, without
regard to case on Windows and on a Mac, and the refusal names the other
assistant and its folder. A list made before this may hold such assistants;
they go on as they were, under the guards below.

The outer sandbox of such a pair can write there, and Spark runs what is written into
the inner one's `.spark/host` as the inner assistant. For the main assistant
that would make its own commands another assistant's. So while another
assistant's project folder is the main assistant's (in a list made before
this check), holds it, lies in its `.spark` folder, or holds where that
`.spark` folder leads when it is a link, `efp assistant`, `efp memory`,
`efp recall` and `efp connector` are off for the main assistant. Each says
why, and names that assistant as the Assistants view shows it. Folders are
compared as Spark's list writes them, and through links and junctions,
another case and short names: the outer sandbox can put a link in place of
the main assistant's folder, and the list still says which folder holds it.
Removing that assistant, or adding it again over another folder, turns them
back on (`internal/desktop/mainfolder.go`). The outer sandbox can also put a
link in place of the inner assistant's whole folder. What an errand copies
from or into the inner folder, and the README the roster quotes of it, are
opened through the outer folder (`attach.Project`), so a link that leads out
of the outer folder is refused; a project folder that no other one holds is
opened through whatever link the member reaches it by, such as a junction to
code kept on another drive. Spark's other work for the inner assistant, its
sandbox and the `.spark` folder it writes there, still goes where the link
leads.

Assistants that shared a folder before this check go on as they were. Nothing
is refused when Spark starts, and each keeps its folder when it is added
again; a third assistant is refused that folder. Spark does not point such a
pair out.

## How it talks to OpenCode

The host cannot reach ports inside a sandbox, so everything goes through
`lor exec`:

- the app starts `opencode serve` inside the sandbox, bound to 127.0.0.1;
- each request is one `lor exec <sandbox> -- curl ...` to that server;
- one long-lived `curl` on `/event` carries the live stream;
- request bodies are passed as files in `<project>\.spark\` (the project
  folder is shared with the sandbox as `/workspace`); that folder ignores
  itself in git;
- if the stream is quiet or never arrives, the app asks for the state instead,
  so a turn still completes on screen.

Jira and Confluence can be reached two ways, each with its own switch: the
MCP servers the platform provides inside the sandbox, and the tools on this
PC (see "[Connectors](CONNECTORS.md#connectors)"). GitHub is reached through the tools on this PC only
(`gh`, see "[Tools on this PC](CONNECTORS.md#tools-on-this-pc)").

The app writes down what it started an agent's OpenCode with
(`.spark\server.gen`: the way it starts servers, a mark of the
configuration, and one of the instructions and skills). On connecting, a
server that was started another way (by an earlier version of the app, which
did not put the tools' folder on its PATH) or with other instructions and
skills is replaced, when no conversation is busy.

## Usage on the Portal

Spark tells the EFP Portal how much it is used, so that the Portal's Usage
pages count Spark with the assistants the Portal hosts (`internal/desktop/usage.go`,
`internal/usage`; the Portal's `docs/DESKTOP_CONTRACT.md`, section 14). It
sends numbers only, never what was said:

- each model request once it has ended: the message's id, the member's
  message it answers (none for a subagent's request, so a turn counts once),
  the model, the token counts as OpenCode gives them, OpenCode's price, how
  long it took and whether it failed (a request the member stopped did not);
- per day, how often each connector's tool ran (an assistant's or an app's)
  and how often each Spark app from the Portal was opened;
- the installation's id, Spark's version and the platform.

The installation's id names one person on one computer: a UUID made from
the computer's own id (Windows' MachineGuid, a Mac's IOPlatformUUID) and the
account Spark runs under, hashed so that neither can be read from it
(`internal/usage/machine.go`). It stays the same when Spark is installed
again or its folder is emptied, two accounts on one computer are two people,
and it is random, kept in `usage.json`, only where either cannot be read.
Windows copies cloned without sysprep share a MachineGuid, so one local
account on all of them is one person. A request recorded while Spark is
signed in goes with the member's sign-in; one recorded while it is not goes
for the installation alone; so does one Spark first sees more than ten
minutes after it ended (in a conversation loaded later), which may be older
than the sign-in. The Portal counts an installation nobody signed in on as
one anonymous person, listed on its own; once a member signs in on it, what
it reported and reports without a sign-in counts for that member. A tool
request the app refused is not a run. Changing the Portal's address drops
what waits: it is not the new Portal's to have. The records wait in
`usage.json` in the app's folder,
written every minute and when the app ends, and go up 30 seconds after the
start and every 5 minutes after that, at most 500 requests to a report. A
Portal that cannot be reached, or has no desktop side yet, leaves them to
wait; what is older than 35 days, or past 5,000 requests, is dropped. The
Portal prices the requests itself from the token counts. The demo mode
records and sends nothing.

## Layout

| Path | What it is |
| --- | --- |
| `main.go` | what has to be at the top of the module: the built page (`frontend/dist`) and what the pipeline names: the Portal (`-X main.PortalURL`) and the main assistant's model (`-X main.MainModel`); the program itself is `internal/desktop` |
| `internal/desktop` | the window and the methods the page can call (`window.go.desktop.App`), one file for each part of the interface: `app.go` (the App and its start and end), `run.go` (the window's options, and which program this run is), `settings.go`, `agents.go`, `sessions.go`, `attach.go`, `system.go` (dialogs, the file manager, the taskbar), and the files named below |
| `internal/desktop/window.go`, `internal/bridge` | a conversation in a window of its own: the second process that draws the window, and the bridge on 127.0.0.1 between it and the main window's process |
| `internal/nativewin` | what Spark asks of the system about its own window: its handle, the taskbar button's flash, a picture of what it shows, its icon in the notification area (`tray_windows.go`, the dot that marks it in `traydot_windows.go`), and the thread Windows' notifications are set up on (`notify_windows.go`) |
| `internal/schedule`, `internal/computer`, `internal/desktop/schedules.go`, `internal/desktop/schedules_chat.go`, `internal/desktop/background.go`, `internal/chat/standing.go` | scheduled conversations: when each is due and what its condition allows, what the computer says of its member and keeping it awake, the runs and watches, `efp schedule` and the proposals it adds, the window hidden to the notification area and the notifications |
| `internal/desktop/mainassistant.go`, `internal/desktop/errands.go`, `internal/desktop/memory.go`, `internal/desktop/recall.go`, `internal/desktop/connectors_chat.go`, `internal/store/errand.go`, `internal/store/note.go`, `internal/store/proposal.go`, `frontend/src/store/main.ts`, `frontend/src/components/connectors/Proposal.tsx` | the main assistant: which assistant it is and its one conversation, `efp assistant` and the errands Spark follows and reports back, what an errand asks the member before, `efp memory` and the member's notes, `efp recall`, `efp connector` with the changes it proposes and the card the member saves them on, and the page's entry for it |
| `internal/attach` | files and folders put into a project: copies under a name not taken yet, what was pasted, a folder made with no link on the way |
| `internal/desktop/images.go`, `internal/desktop/share.go`, `internal/share` | pictures from the project folder, and the copy of a conversation shared on the Portal |
| `internal/desktop/files.go`, `internal/desktop/terminal.go`, `internal/terminal` | the Files and Terminal tabs: a folder of the project as the tree lists it, and the shell in the sandbox (the helper `terminal.py` and the lines it speaks) |
| `internal/desktop/preview.go`, `internal/apps/preview.go`, `internal/sheet` | the Preview tab: what it is given of a file, pages and PDFs served to its frame by the apps' loopback server, and Excel workbooks read with the standard library |
| `internal/desktop/take.go`, `internal/clipboard`, `frontend/src/store/take.ts`, `frontend/src/clipboard.ts`, `frontend/src/pictures.ts` | taking what the panel shows to this computer: a copy saved where the member says, a file and a picture on the clipboard as Windows and macOS keep them, and in the page the ways to copy each kind and an SVG drawn as a PNG |
| `frontend/src/pastedText.ts`, `frontend/src/quotes.ts`, `frontend/src/components/chat/PastedText.tsx`, `Quote.tsx`, `responseSelection.ts`, `typing.ts` | a long pasted text: how it travels in a message's text, its chip and its editor in the Preview tab; quoting the words selected in a reply: how quotes travel with a message and are read back from one, and their card; the undo steps of what is being written and where the caret goes after one |
| `internal/lorica` | running `lor`: list, create, start, stop, remove, exec |
| `internal/opencode` | OpenCode's HTTP API and event stream, over a `lor exec` runner |
| `internal/chat` | one hub per agent: connect, sessions, messages, permissions, questions, the agent's instructions and skills, recovery |
| `internal/kit` | copies instructions and skills from a folder into the project folder, as OpenCode reads them; a guide of the instructions becomes a skill |
| `internal/store` | settings, the agent list (with each agent's source of instructions and skills) and cached transcripts |
| `internal/hosttools` | what a sign-in to the Portal brings: the sign-in as this computer keeps it, tools on this PC (downloads, the sandbox's `efp` script, the runner, the call log), and the instructions and skills of assistant types |
| `internal/portalapi` | the calls to the Portal's desktop side, with what their answers and errors mean: signing in, the member's profile, shared conversations, connector forms, Spark apps and publishing them, assistant types' files and usage; `hosttools` holds the sign-in and hands out a client for it |
| `internal/sysroots` | the certificate authorities this computer trusts (Windows' certificate stores, a Mac's System keychain), which `internal/hosttools/certs.go` adds to the Portal's list for the tools |
| `internal/sysproxy` | the system's proxy, which the app's own requests go through, and the tools' with the System proxy choice: the app's proxy variables, or else the system's setting (WinHTTP on Windows, `scutil --proxy` on a Mac) |
| `internal/secret` | what is kept of the member's sign-in and connectors, sealed for this account of this computer (DPAPI on Windows, a key in the login keychain on a Mac) |
| `internal/desktop/tools.go`, `internal/desktop/work.go` | what the page can call for them, and the demo's stand-in Portal |
| `internal/desktop/apps.go`, `internal/desktop/appmake.go`, `internal/apps`, `internal/apppublish`, `frontend/src/apphost.ts` | Spark apps: download and check, the loopback server their frames load from, what they may ask for (storage, files, phones, the image model, connectors) and the permissions; phones through `internal/devices`; the SDK is `internal/apps/sdk`, the guide `docs/APPS.md` (given to an assistant that makes an app, through `docs/embed.go`), an example `examples/apps/hello` |
| `internal/appdev`, `internal/desktop/appdev.go`, `internal/hosttools/builtin.go`, `internal/hosttools/shot.go`, `internal/apps/folderfs.go`, `internal/apps/sdk/dev.js`, `frontend/src/trial.ts`, `frontend/src/components/panel/Trial.tsx` | an app being made, tried beside its assistant's conversation: `efp app` (a command Spark answers itself), the picture of the window, the folder read as publishing sends it, the helper in its pages, the App tab with its errors and the member's marks |
| `internal/desktop/browser.go`, `internal/browser`, `frontend/src/components/panel/Browser.tsx` | the browser beside a conversation: `efp browser`, the page laid over the Browser tab (WebView2 on Windows, driven through the DevTools protocol, `view_windows.go`; WKWebView on a Mac, `view_darwin.go`, `webkit*.go`, with the keys of `webkit.js`), the helper it reads pages with (`internal/browser/helper.js`), what the member allows |
| `internal/desktop/mobile.go`, `internal/mobilehost`, `internal/localdevices`, `internal/hosttools/localdevices.go`, `internal/hosttools/background.go`, `frontend/src/components/panel/Mobile.tsx`, `frontend/src/components/connectors/LocalDevices.tsx`, `frontend/scripts/fetch-inspector.mjs` | the Mobile tab and the phones of this computer: mobile-auto's recording core run for the tab and followed through its jobs, the Inspector (fetched when building, embedded) and the loopback server between it and the core, the member's Appium and adb found, checked, started and stopped, and the check in the connector's card |
| `internal/selfupdate`, `internal/desktop/update.go` | the app's own updates: the check, the download and what is checked of it, the swap and the restart |
| `internal/desktop/usage.go`, `internal/usage` | what was used, kept until the Portal has it (see "Usage on the Portal") |
| `internal/version` | the version, in one place |
| `internal/platform` | what differs between Windows and a Mac in the names of files and of the Portal's addresses |
| `internal/archive` | unpacking a download and packing a Mac's app, with nothing let out of its folder |
| `tools/release` | describes a build and publishes it as a GitHub release |
| `internal/ghrelease` | the calls to GitHub's API that publishing needs, with the standard library alone |
| `internal/demo` | the stand-ins behind demo mode and the tests: `mocklor` (lor; asked to, with a real OpenCode in its sandboxes), `fakeopencode` (OpenCode in a sandbox), `fakemodel` (a model provider, for a real OpenCode), `fakeportal` (the EFP Portal), `fakegithub` (GitHub), `mocktool` (the connectors' tools) |
| `frontend/src` | the interface: `store/` (the state and what changes it, a file for each part of the page), `api/` (the Go side as the page sees it), `commands.ts` (the app's slash commands), `i18n/` (a file for each language), `components/` (by the part of the window: `frame`, `agents`, `chat`, `panel`, `apps`, `connectors`, `schedules`), `mock/` (the stand-in of `npm run dev`), `brand.tsx`, `styles.css` |
| `brand/Spark` | where the app's icons, flame and wordmark come from, in the Spark A08 brand package |
| `tools/smoke`, `internal/desktop/smoke*.go` | the end-to-end check of the built app |
| `tools/e2e` | a script that serves the EFP Portal's own code for `TestAgainstARealPortal`, and a stand-in GitHub (`internal/demo/fakegithub`) on two local ports, to try a release from publishing to the update; and `opencode.mjs`, which asks a real OpenCode what Spark takes for granted about it (see [Tests](TESTS.md)) |

Settings, the agent list and cached history are in `%APPDATA%\Spark`
(demo data in its `demo` folder); the downloaded tools are in
`%LocalAppData%\Spark\tools`. For a Mac's folders see "[On a Mac](BUILDING.md#on-a-mac)".
Removing an agent from the app does not delete its sandbox unless asked to.

What the app expects of the EFP Portal is written down in the Portal's
repository, `docs/DESKTOP_CONTRACT.md`; `internal/demo/fakeportal` is the same
contract as a stand-in.

## Look

Spark's flame, wordmark and icons come from the Spark A08 brand package
(v2); `brand/Spark/README.md` says which of its files the app uses and where
each went, and the rest of the package (the PNG sizes, the 90 standalone
animations, the lockups) is not in this repository. The colours, corner radii
and the 224 px list column are the ones the app had before: black, white and
greys, light and dark, 8 px buttons, 12 px cards, 16 px message box. The flame
is the one colourful thing in the window. The lists and controls are one step
smaller than a 14 px body and rows are low: the app is a dense tool. What is
read at length, the messages and the message box, is 15 px in a column of at
most 768 px. Settings can make the conversation's text 80% to 160% of that
and its column wider (992 px) or as wide as the window; only the
conversation's own text grows, not the lists, the header or the panel beside
it. Colour is otherwise kept for the state of an agent, errors and code.

The flame is the package's own web component, `<efp-flame>`
(`frontend/src/assets/spark/efp-flame.js`, used through
`frontend/src/brand.tsx`). It draws every state in one element, so no
animation file is shipped. Its states follow what the agent does:

| State | When |
| --- | --- |
| idle | waiting for the member (the opening screens) |
| wink | now and then while the app starts, and on the first-run welcome |
| thinking | a request went out, the model works, the agent starts |
| focus | a tool that reads (read, grep, glob, list, web fetch) runs |
| running | any other tool runs, the tools on this PC among them |
| waiting | a permission or a question is open |
| done | the turn ended well, for a moment |
| error | the turn failed, or the app could not start |
| sleep | the agent is stopped |

A turn that was stopped goes back to idle. The flame at the end of a
conversation moves only while its turn runs (and for the moment of done);
then it stands faint and still, so only the conversation at work moves. With
animation effects turned off, or the window hidden, the component draws the
state's pose and stops. The text beside a flame always says the state.

The component changes a state at once, face and outline alike, and starts
its motion over, so the app never changes the state of a flame on screen: a
new state is a new flame fading in over the old one (0.18 s), while the old
one goes on moving (or standing still, if it stood still) and fades out
(0.25 s), and is then taken away. A change that comes while the new flame
is still fading in changes that flame instead, so a burst of quick changes
(fast tools, quick taps) does not pile up half-faded flames. With animation
effects turned off the new one replaces the old at once.

A flame at rest (idle, or the welcome's wink) answers a pointer for a
moment, with more of the package's own states:

| The pointer | The flame |
| --- | --- |
| rests on it (a mouse or a pen) | curious: it tilts its head and looks, and after a while winks once |
| clicks or taps it | laugh: a little hop with a laughing face |
| taps it three times quickly | excited: starry eyes and sparks |
| keeps tapping (seven quick taps) | confused: a dizzy look, until the tapping stops |

A tap's reaction plays out even if the pointer leaves; then the flame is
curious again if the pointer is still on it, otherwise back in its own state.
A touch has no resting, so only its tap counts. The faint flame at the end of
a conversation brightens and moves while it reacts, then stands faint and
still again. A flame at work (thinking, a tool, a question, done) or showing
an error never answers, and with animation effects turned off none does. A
tap on the flame selects no text and takes the focus from nothing, so the
message box keeps it.

While the app starts, the flame winks now and then over the wordmark, the
tagline "Think it. Build it." and "Starting…", with "Powered by Engineering
Flow Platform" at the foot of the window; the tagline and the foot are in
English in every language. When the start fails the flame shows the error
and the reason is under it.

The app starts in the theme and language it had when last used (kept in
`localStorage`), so the start screen is not light for a member who works
dark, and speaks their language before the settings are read.

The window has no title bar from Windows. The top row of the page is the
title bar: the window is moved by it, a double click on it maximises, and the
minimise, maximise and close buttons in its right corner are drawn by the
page (`frontend/src/components/frame/Window.tsx`).

The icons are the package's. The Windows icon is the flame alone, without
the white tile, so the taskbar shows through it: `build/windows/icon.ico`
holds the package's `Flame/A08-16.png` to `A08-256.png` (16, 20, 24, 32, 40,
48, 64, 128 and 256 px). A Mac keeps the tile, as Mac icons have one:
`Desktop/Mac.png` is `build/appicon.png`, from which Wails makes a Mac icon,
and the Mac build then puts the package's `Desktop/Spark.icns`
(`build/darwin/Spark.icns`) in its place (`tools/mac/release.sh`, the
Jenkinsfile).
