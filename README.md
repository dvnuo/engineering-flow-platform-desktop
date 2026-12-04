# EFP Desktop

A Windows desktop app for working with OpenCode agents that run in Lorica
sandboxes. Lorica has only a command line (`lor`); this app puts a chat window
on top of it: pick or create an agent (a sandbox bound to a project folder),
talk to it, watch its tools run, approve what policy says needs approval.

Built with Wails v2 (Go) and React (TypeScript). Version 0.2.0 is an early
version: its tests run end to end against a stand-in for `lor`. On a real
Lorica installation version 0.1.0 worked once the sandbox had been started by
hand in a terminal; 0.2.0 starts it itself, which has not been tried there yet
(see "Not verified yet").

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
go test ./internal/...
go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -platform windows/amd64
```

The frontend comes first because the app embeds `frontend\dist`. Behind a
company proxy, point `GOPROXY` and npm's `registry` at it; every Go module,
the build tool's included, is pinned in `go.sum`. What the Jenkins job needs
from an agent, and its settings, are described at the top of `Jenkinsfile`.
The executable is not signed.

The interface alone, in a browser, with a scripted stand-in for the Go side:

```
cd frontend
npm install
npm run dev          # http://localhost:5199  (?lang=en|zh-Hans|zh-Hant-HK, ?theme=light|dark, ?lor=missing, ?empty=1)
```

## Trying it without Lorica

On first start, if `lor` is not found, the app offers **Try the demo** (also
under Settings). In demo mode the app's own executable stands in for `lor`
and a scripted OpenCode answers, so every screen can be seen: streaming
replies, tool cards, a permission request ("please commit and push"), an MCP
lookup ("look up my Jira tickets"), a failed turn ("simulate error"), skills
(`/`). Demo data is kept apart from real data and nothing leaves the machine.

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

Jira and Confluence are reached only through the MCP servers that the
platform provides inside the sandbox; the app shows their state under
Connectors and holds no credentials. GitHub, Jenkins and AWS are not part of
this version.

## Layout

| Path | What it is |
| --- | --- |
| `main.go`, `app.go` | the window and the methods the page can call |
| `internal/lorica` | running `lor`: list, create, start, stop, remove, exec |
| `internal/opencode` | OpenCode's HTTP API and event stream, over a `lor exec` runner |
| `internal/chat` | one hub per agent: connect, sessions, messages, permissions, recovery |
| `internal/store` | settings, the agent list and cached transcripts |
| `internal/mocklor`, `internal/fakeopencode` | the stand-ins behind demo mode and the tests |
| `frontend/src` | the interface: `store.ts` (state), `components/`, `brand.tsx`, `styles.css` |
| `brand/` | the brand files the look is taken from |
| `tools/icon` | draws `build/appicon.png` from the brand mark |
| `tools/smoke`, `smoke.go` | the end-to-end check of the built app |

Settings, the agent list and cached history are in `%APPDATA%\EFP Desktop`
(demo data in its `demo` folder). Removing an agent from the app does not
delete its sandbox unless asked to.

## Look

The look follows the monochrome brand files in `brand/` (`EFP-Mono.*`): ink
`#212121`, greys `#686868` `#8C8C8C` `#DADADA`, white. The light theme is
white with a pale grey sidebar; the dark theme is a soft dark grey with white
marks. Colour is kept for the state of an agent, errors and code. The mark
has no tile behind it; it draws itself on the opening screens and carries
light along its branches while an agent works. With animation effects turned
off in Windows the mark stays still and work in progress shows as a slow
pulse instead. (`brand/EFP.*` is the earlier colour version of the brand.)

The window has no title bar from Windows. The top row of the page is the
title bar: the window is moved by it, a double click on it maximises, and the
minimise, maximise and close buttons in its right corner are drawn by the
page (`frontend/src/components/Window.tsx`).

The Windows icon is `brand/EFP-Mono.ico`, copied to `build/windows/icon.ico`;
`go run ./tools/icon` draws `build/appicon.png` to match.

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
go test ./internal/...
go vet ./internal/... ./tools/...
go vet -tags desktop,production .
cd frontend && npm run typecheck
```

The chat tests run a whole conversation (streaming, a permission request, a
skill, stopping, a failed turn, reconnecting, history while offline) against
the stand-ins.

The end-to-end check drives the real window:

```
go tool wails build -tags smoke -o efp-desktop-smoke.exe
powershell -File tools\smoke\run.ps1
```

The `smoke` tag adds a hook that runs `tools/smoke/drive.js` in the page and
writes a report; it is never part of a normal build.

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
- OpenCode 1.19.3's event and permission shapes, `/permission` and `/mcp`.

Not in this version: the EFP kit (instructions, skills and tools mounted
read-only at `/mnt/efp`; the app already mounts a kit folder if one is set in
Settings), a files panel, a terminal, and OpenCode's question prompts.
