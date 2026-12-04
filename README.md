# EFP Desktop

A Windows desktop app for working with OpenCode agents that run in Lorica
sandboxes. Lorica has only a command line (`lor`); this app puts a chat window
on top of it: pick or create an agent (a sandbox bound to a project folder),
talk to it, watch its tools run, approve what policy says needs approval.

The connectors' command-line tools (jira, confluence, jenkins, ...) do not run
in the sandbox, whose network cannot reach most of those systems: they run on
this PC, on its own network, and the agent in the sandbox calls them through
the app (see "Tools on this PC"). The app keeps itself current from the EFP
Portal (see "Releases and updates").

Built with Wails v2 (Go) and React (TypeScript). Version 0.5.0 is an early
version: its tests run end to end against a stand-in for `lor`. Version 0.2.0
was used on a real Lorica installation, where it creates and starts sandboxes
itself; what 0.3.0, 0.4.0 and 0.5.0 add has not been tried there yet (see
"Not verified yet").

## Build and run

Needs Go 1.26 or newer and Node.js (20.19+ or 22.12+) with npm. The Wails
build tool is pinned in `go.mod` and runs as `go tool wails`, so there is
nothing else to install, and no C compiler is needed.

```
go tool wails build      # -> build\bin\efp-desktop.exe
go tool wails dev        # the app with live reload
```

`go tool wails build` installs the frontend's packages and builds the frontend
first. The same steps one at a time, as the Jenkins job (`Jenkinsfile`) runs
them from a clean checkout:

```
cd frontend
npm ci
npm run build            # type check and bundle -> frontend\dist
cd ..
go vet ./internal/... ./tools/...
go vet -tags desktop,production .
go test ./internal/... ./tools/...
go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -platform windows/amd64
go run ./tools/release sign          # with the release key; see "Releases and updates"
go run ./tools/release publish       # with a GitHub token: the release the Portal pulls
```

The EFP Portal a build talks to is set when it is built, and a member can
name another in Settings. So is the key it takes its own updates from:

```
go tool wails build -ldflags "-X main.PortalURL=https://portal.example -X main.UpdateKey=<public half>"
```

The frontend comes first because the app embeds `frontend\dist`. Behind a
company proxy, point `GOPROXY` and npm's `registry` at it; every Go module,
the build tool's included, is pinned in `go.sum`. What the Jenkins job needs
from an agent, and its settings, are described at the top of `Jenkinsfile`.
The executable carries no code-signing certificate.

The interface alone, in a browser, with a scripted stand-in for the Go side:

```
cd frontend
npm install
npm run dev          # http://localhost:5199  (?lang=en|zh-Hans|zh-Hant-HK, ?theme=light|dark, ?lor=missing, ?empty=1, ?portal=in|none, ?update=1|manual|must)
```

## Trying it without Lorica

On first start, if `lor` is not found, the app offers **Try the demo** (also
under Settings). In demo mode the app's own executable stands in for `lor`
and a scripted OpenCode answers, so every screen can be seen: streaming
replies, tool cards, a permission request ("please commit and push"), an MCP
lookup ("look up my Jira tickets"), a failed turn ("simulate error"), commands
and skills (`/`), MCP servers with their switches, and tools on this PC: a
stand-in Portal inside the app signs the demo in, a connector's switch
downloads its (stand-in) tool, and "use the tools on this PC to look up Jira"
makes the agent call it. Demo data is kept apart from real data and nothing
leaves the machine.

## The window

Three columns, as in the EFP Portal:

- a rail that picks the view (Agents, Connectors) and holds Help and Settings;
- the list of that view: the agents with their conversations, or the
  connectors (the tools on this PC, then the MCP servers of the selected
  agent). Picking the view that is already open folds this column away;
- the page the list opens: a conversation, or one connector.

## Connectors

The Connectors view has two groups, and a system such as Jira can be in both.

**Tools on this PC** are the connectors a member has on the EFP Portal: Jira,
Confluence, Jenkins, Nexus, HEET, AWS, Splunk and PostgreSQL. Each has a
switch, off to begin with. The next section says how they work.

**MCP servers** are the ones of the selected agent's OpenCode (on Lorica, the
ones the platform provides inside the sandbox), each with its state and a
switch. Switching one off disconnects it, so the model no longer sees its
tools; the app remembers the choice per agent and applies it again whenever
it starts that agent's OpenCode. The app holds no credentials for these: a
server that needs sign-in is signed in to where the platform says.

## Tools on this PC

**Signing in.** The EFP Portal row of the Connectors view signs the app in:
the app opens the Portal's approval page in the browser, the member presses
Allow there, and the Portal sends the browser back to a port the app opened
on this PC (127.0.0.1) with a code, which the app trades for a sign-in
together with a secret that never left it (PKCE). Sign out there, or remove
the PC on the Portal (account menu > EFP Desktop computers).

**What comes from the Portal.** The member's connectors, as their assistants
on the Portal get them: their own values where they customized a connector,
their group's or the platform's defaults where they follow those. The app
only reads; a connector is set up or changed on the Portal. For each
connector the Portal sends the tools' configuration with every credential set
apart, and the list of tools to download. The app asks again when it starts,
every 15 minutes, and when Refresh is pressed in the Connectors view.

**Switching a connector on** downloads its tools from the Portal (size and
SHA-256 checked) into `%LocalAppData%\EFP Desktop\tools\<tool>\<build>`.
Nothing is downloaded before that, and nothing is bundled with the app. A
tool the Portal rebuilt is fetched again; the old build keeps working until
the new one is there. The switches are per PC, for all agents.

**How the agent calls a tool.** The app writes a small script, `efp`, into
`<project>\.efp-desktop\bin` (and the same script under each tool's name) and
puts that folder on the PATH of the agent's OpenCode, with a short
instruction file (`.efp-desktop\TOOLS.md`) that lists the commands. In the
sandbox `jira issue get ABC-1 --json` (or `efp jira ...`; `aws` only as
`efp aws ...`, so the name stays free for the sandbox) writes the arguments
to a folder under `.efp-desktop\host`; the app, which watches that folder,
runs the real program on this PC and writes back what it printed and its
exit code. There is no question before a tool runs: a connector that is
switched on may be used. Exit codes of the app's own: 124 the tool ran over
30 minutes, 126 refused (not signed in, connector off, unknown tool), 130
cancelled. Every call is one line in `%APPDATA%\EFP Desktop\logs\tools.log`
(arguments, exit code, duration; never output).

**Credentials** stay on this PC and never enter the sandbox. The sign-in and
what the Portal sent are kept encrypted for this Windows account (DPAPI) in
`%APPDATA%\EFP Desktop\tools`. A tool gets a configuration file without
credentials (`tools\config\<connector>.yaml`, read-only) and the credentials
in its environment, and only those of its own connector. AWS credentials and
the kubeconfig that `aws-auth` writes are kept in `tools\aws` and
`tools\kube`, apart from the member's own `~\.aws` and `~\.kube`.

**Network.** The tools use this PC's proxy settings (Windows' own, a proxy
script included), turned into `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` for
each tool; when the app itself was started with those variables, they win.
So does the app when it talks to the Portal.

## Releases and updates

**For the member.** The app asks the EFP Portal which build of it is on
offer: a few seconds after it starts, every hour, and from Settings ("Check
for updates"). No sign-in is needed for that. When a newer build is there, a
mark appears at the bottom of the rail; its dialog has one button, "Update
and restart". The app downloads the build, checks it, puts it in its own
place and starts it. An agent that is working at that moment is interrupted,
and the dialog says so.

**What is checked** before a download takes the app's place: that the release
was signed with the key this app was built for, that its version is greater
than the app's own (an app is never taken back to an older build), that the
download has the signed size and SHA-256, and that the new program runs on
this PC and says it is that version (`efp-desktop.exe --self-check` prints
the version and ends). The Portal only hands the files on. Whoever can change
them there can offer an old build again, which is refused, and nothing more.

**The swap.** Windows lets a running program be renamed, not overwritten. The
running build becomes `efp-desktop.old.exe`, the download
(`efp-desktop.new.exe`) takes its name, the new build is started, waits for
the old one to end and removes it. Nothing is installed and no administrator
rights are needed, as long as the app's own folder can be written to. Where
it cannot (Program Files, a read-only share), and in a build made without a
key, the dialog opens the Portal's download instead, and the member puts the
new program in place by hand.

**Too old for the Portal.** A Portal can name the oldest version it still
answers (`EFP_DESKTOP_MINIMUM_VERSION` there; the app says its version in
`User-Agent: EFP-Desktop/<version>`). An older app is refused when it signs
in or asks for its connectors. It then shows the update without being asked,
keeps a red mark on the rail, and its tools on this PC are paused until it
is updated. The sign-in and the switches are kept.

**Making a release.**

1. Once: `go run ./tools/release keygen update.key` makes the key pair. The
   private half goes into the pipeline's credentials and the file is removed;
   the public half is printed and goes into every build
   (`-X main.UpdateKey=...`). The Jenkins job takes them from
   `DESKTOP_UPDATE_KEY_CREDENTIAL` and `DESKTOP_UPDATE_PUBLIC_KEY`. Whoever
   holds the private half can make every installed app run a program. If it
   is lost, the apps already installed take no release from a new key: their
   members have to fetch a build by hand once (a minimum version on the
   Portal sends them to the download).
2. Raise the version in `internal/version/version.go` and in `wails.json`; a
   test keeps the two equal. Apps take a release only when its version is
   greater than theirs.
3. Build. `go run ./tools/release sign` writes `efp-desktop.release.json`
   next to the executable: the version, the size, the SHA-256 and the
   signature. It reads the key from `EFP_DESKTOP_UPDATE_KEY`, and fails when
   the public half the app was built with is not that key's.
4. Publish. `go run ./tools/release publish` attaches both files to the
   GitHub release `v<version>` of this repository, which it makes when it
   is not there. It reads a token from `GITHUB_TOKEN` (one that may write
   the repository's releases), refuses a build that is not signed or whose
   statement is for another version, and leaves a version alone that is
   published already. The Jenkins job does this for builds of `master`
   once `DESKTOP_GITHUB_CREDENTIAL` names the token's credential.
5. On the Portal, an administrator opens Administration > EFP Desktop
   releases (`/desktop/releases`) and pulls the release. The Portal
   downloads the two files with its own token and offers them from then
   on: its EFP Desktop computers page has the download, and installed apps
   update. No member needs access to GitHub, and the Portal needs no new
   image. The page also goes back to the release before, which changes
   what a new download gets; an installed app never goes back.

A Portal can still be built with the two files in its image instead (its
`scripts/prepare-desktop-tools.sh` takes them from `DESKTOP_APP_SOURCE`); a
pulled release is offered before the image's.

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
| `/export`, `/copy` | the conversation as Markdown, to a file or the clipboard |
| `/mcps` (`/mcp`, `/status`) | opens the Connectors view |
| `/help` | the list of commands and keys |

Left out on purpose: `/models` (the model menu is in the message box),
`/themes` and `/editor` (Settings), `/sessions` (the list), `/connect`
(models are set up by the platform), `/share` (it would upload the
conversation to a public service) and `/exit`. Not done yet: `/agents` and
`/timeline`.

## Creating and starting sandboxes

`lor run`, which creates a sandbox and starts a stopped one, expects a person
at a terminal and refuses to work through pipes. The app gives it a console of
its own that has no window (a Windows pseudo console), so nobody has to run
`lor` in a terminal first:

- **New agent** runs `lor run opencode -w <folder> --name <name> -- --version`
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

## How it talks to OpenCode

The host cannot reach ports inside a sandbox, so everything goes through
`lor exec`:

- the app starts `opencode serve` inside the sandbox, bound to 127.0.0.1;
- each request is one `lor exec <sandbox> -- curl ...` to that server;
- one long-lived `curl` on `/event` carries the live stream;
- request bodies are passed as files in `<project>\.efp-desktop\` (the project
  folder is shared with the sandbox as `/workspace`); that folder ignores
  itself in git;
- if the stream is quiet or never arrives, the app asks for the state instead,
  so a turn still completes on screen.

Jira and Confluence can be reached two ways, each with its own switch: the
MCP servers the platform provides inside the sandbox, and the tools on this
PC (see "Connectors"). GitHub is not part of this version.

An OpenCode that an earlier version of the app started does not have the
tools' folder on its PATH. On connecting, the app replaces such a server
once, when no conversation is busy.

## Layout

| Path | What it is |
| --- | --- |
| `main.go`, `app.go` | the window and the methods the page can call |
| `internal/lorica` | running `lor`: list, create, start, stop, remove, exec |
| `internal/opencode` | OpenCode's HTTP API and event stream, over a `lor exec` runner |
| `internal/chat` | one hub per agent: connect, sessions, messages, permissions, recovery |
| `internal/store` | settings, the agent list and cached transcripts |
| `internal/hosttools` | tools on this PC: the Portal sign-in, downloads, the sandbox's `efp` script, the runner, the proxy, the call log |
| `tools.go` | what the page can call for them, and the demo's stand-in Portal |
| `internal/selfupdate`, `update.go` | the app's own updates: the check, the signature, the download, the swap and the restart |
| `internal/version` | the version, in one place |
| `tools/release` | makes the release key, signs a build and publishes it as a GitHub release |
| `internal/ghrelease` | the calls to GitHub's API that publishing needs, with the standard library alone |
| `internal/mocklor`, `internal/fakeopencode`, `internal/fakeportal`, `internal/mocktool` | the stand-ins behind demo mode and the tests |
| `frontend/src` | the interface: `store.ts` (state), `commands.ts` (the app's slash commands), `components/`, `brand.tsx`, `styles.css` |
| `brand/EFP-Desktop` | the files of the brand package the app is made from |
| `tools/smoke`, `smoke.go` | the end-to-end check of the built app |
| `tools/e2e` | a script that serves the EFP Portal's own code for `TestAgainstARealPortal`, and a stand-in GitHub (`internal/fakegithub`) on two local ports, to try a release from publishing to the update |

Settings, the agent list and cached history are in `%APPDATA%\EFP Desktop`
(demo data in its `demo` folder); the downloaded tools are in
`%LocalAppData%\EFP Desktop\tools`. Removing an agent from the app does not
delete its sandbox unless asked to.

What the app expects of the EFP Portal is written down in the Portal's
repository, `docs/DESKTOP_CONTRACT.md`; `internal/fakeportal` is the same
contract as a stand-in.

## Look

The look follows the EFP Desktop 1.0 brand package. `brand/EFP-Desktop` holds
the files of it the app is made from, and the package's `README.md`; the rest
of the package (the icons of other systems, the tray icons, the dark tiles,
the guide) is not in this repository. From `Theme/theme.css` come the colours of the
light and the dark theme (black, white and greys), the corner radii (8 px
buttons, 12 px cards, 16 px message box) and the 224 px list column. The type
is one step smaller than the package's 14 px body, and rows are lower than
its 36 px controls: the app is a dense tool. Colour is kept for the state of
an agent, errors and code.

The mark is a prompt, `>_`, drawn without a tile inside the window
(`frontend/src/brand.tsx`); the still mark is the drawing of
`Logo/mark-light.svg`. Its four motions are the package's own files
(`Motion/*-light.svg`, copied to `frontend/src/assets/motion`), used as the package
says: idle while the app waits for input (the opening screens), a wink when a
message goes out, thinking while the model or a tool works, a nod when the
turn ends well, and the still mark after a failed or stopped turn. With
animation effects turned off in Windows the mark is always still; the text
beside it still says what is going on.

The window has no title bar from Windows. The top row of the page is the
title bar: the window is moved by it, a double click on it maximises, and the
minimise, maximise and close buttons in its right corner are drawn by the
page (`frontend/src/components/Window.tsx`).

The Windows icon is the package's light tile: `Windows/EFP-light.ico` copied
to `build/windows/icon.ico`, and `Windows/EFP-light-1024.png` to
`build/appicon.png`.

## Languages

English, Simplified Chinese and Traditional Chinese, under the EFP Portal's
codes and rules: `en`, `zh-Hans`, `zh-Hant-HK`. Traditional Chinese uses Hong
Kong vocabulary (設定, 預設, 檔案, 訊息, 伺服器, 網絡) and was written from the
English, not converted from the Simplified table. With nothing chosen in
Settings the app follows the system: Hong Kong, Macau, Taiwan, any `zh-Hant`
and Cantonese get Traditional, other Chinese gets Simplified. The tables are
in `frontend/src/i18n.ts`.

## Tests

```
go test ./internal/... ./tools/...
go vet ./internal/... ./tools/...
go vet -tags desktop,production .
cd frontend && npm run typecheck
```

The chat tests run a whole conversation (streaming, a permission request, a
skill, stopping, a failed turn, reconnecting, history while offline, undo and
redo, compacting, forking, an MCP switch that survives a restart, a tool that
the agent runs on this PC) against the stand-ins. The `hosttools` tests cover
the sandbox's script (run by a real `sh` when Git for Windows is installed),
the runner (time limit, cancelling, a caller that went away, paths under
`/workspace`), the Windows proxy rules, and the whole of signing in, switching
on, downloading and handing a tool its settings, against the stand-in Portal.
The `selfupdate` tests cover the signature and the version rules, every
refusal (an older build, another key, a download that was changed, a build
that says it is another version, a folder that cannot be written to), and one
whole update with real programs: the test program, standing in for the app,
downloads a newer copy of itself, takes its place while it is running, starts
it, and the new one removes what was left.

One test runs against the Portal's own code and a real tool, and is skipped
unless a Portal was started for it:

```
python tools\e2e\portal.py <portal checkout> <work dir> <dir with jira.exe> 18741 18742
set EFPD_E2E_PORTAL=http://127.0.0.1:18741
set EFPD_E2E_COOKIE=e2e_session=alice
set EFPD_E2E_SEEN=<work dir>\jira-seen.txt
go test ./internal/hosttools -run TestAgainstARealPortal -v
```

The end-to-end check drives the real window:

```
go tool wails build -tags smoke -o efp-desktop-smoke.exe
powershell -File tools\smoke\run.ps1
```

The `smoke` tag adds a hook that runs `tools/smoke/drive.js` in the page and
writes a report; it is never part of a normal build.

An update of the built app is driven the same way. It needs a Portal that
offers a newer signed build (`tools\e2e\portal.py` serves the Portal's own
code from a folder its `scripts/prepare-desktop-tools.sh` filled), and a
smoke build of the older version made for that Portal and that key, in a
folder of its own:

```
go tool wails build -tags smoke -o efp-desktop-smoke.exe -ldflags "-X main.PortalURL=http://127.0.0.1:18741 -X main.UpdateKey=<public half>"
powershell -File tools\smoke\run.ps1 -Script tools\smoke\update.js -Exe <folder>\efp-desktop-smoke.exe
```

The report ends with the newer version running and nothing newer on offer.

## Not verified yet

These depend on a real Lorica installation and were built from its
documentation:

- the exact output of `lor ls` (parsed as a text table);
- whether `lor run` accepts the app's hidden console as a terminal, and
  whether `-- --version` keeps the agent's screen from opening for an existing
  sandbox (see "Creating and starting sandboxes" for what the app does either
  way). The tests cover this against a stand-in that refuses pipes the way the
  Lorica guide describes, not against lor itself;
- how quickly `lor exec` streams output (this decides how live the reply
  feels);
- OpenCode 1.19.3's event and permission shapes, `/permission` and `/mcp`;
- the calls added in 0.3.0, written from OpenCode 1.19.3's source and tested
  against the stand-in only: `/session/:id/summarize`, `/revert`, `/unrevert`
  and `/fork`, and `/mcp/:name/connect` and `/disconnect`.

Tools on this PC (0.4.0) were tested against stand-ins, and once against the
Portal's own code with the real `jira` tool and a stand-in Jira. Not tried:

- on a real Lorica sandbox: whether the shared project folder lets the
  sandbox run the `efp` script in place (the app falls back to a copy in
  `/tmp`), how quickly a file written on one side is seen on the other, and
  whether PATH and `OPENCODE_CONFIG_CONTENT` reach the OpenCode server that
  `lor exec` starts;
- a deployed Portal with the company's sign-in in front of the approval page;
- the real tools other than `jira`, and `aws-auth` with its AWS and
  kubeconfig files kept apart;
- a proxy that asks for a password (NTLM or Kerberos): the tools get the
  proxy's address and cannot answer its challenge;
- a PC whose policy refuses programs started from the user's own folders
  (AppLocker and the like).

Updates (0.5.0) were tested against the stand-in Portal, and once with two
real builds against the Portal's own code: 0.5.0 updated itself to a signed
0.5.1 and restarted, and 0.5.1 left an older signed build alone. Not tried:

- the Jenkins steps that compile the public half in, sign with the
  credential and publish with the token;
- publishing to the real GitHub: `tools/release publish` was run against
  the stand-in only, which answers the way GitHub's documentation says;
- a PC whose policy or antivirus holds back a program that was just
  downloaded: the app then reports that the new build did not run and stays
  as it is, which has not been seen on such a PC;
- the app in a folder it cannot write to, on a real PC (the tests use a
  folder that does not exist);
- a download through a proxy that asks for a password.

Not in this version: the EFP kit (instructions, skills and tools mounted
read-only at `/mnt/efp`; the app already mounts a kit folder if one is set in
Settings), a files panel, a terminal, and OpenCode's question prompts.
