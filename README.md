<p align="center">
  <img src="build/appicon.png" alt="" width="112">
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/wordmark-dark.svg">
    <img src="frontend/src/assets/spark/wordmark.svg" alt="Spark" height="56">
  </picture>
</p>

<p align="center">
  A chat window for OpenCode agents that run in Lorica sandboxes,<br>
  on Windows and on a Mac.
</p>

## What it is

A desktop app, for Windows and for a Mac with Apple silicon, for working with
OpenCode agents that run in Lorica
sandboxes. Lorica has only a command line (`lor`); this app puts a chat window
on top of it: pick or create an agent (a sandbox bound to a project folder),
talk to it, watch its tools run, approve what policy says needs approval.
The interface calls an agent an assistant (助手), as the EFP Portal does; this
README and the code say agent. The program is `Spark.exe` (`Spark.app` on a Mac).

The connectors' command-line tools (jira, confluence, jenkins, ...) do not run
in the sandbox, whose network cannot reach most of those systems: they run on
this PC, on its own network, and the agent in the sandbox calls them through
the app (see "[Tools on this PC](docs/CONNECTORS.md#tools-on-this-pc)"). The app keeps itself current from the EFP
Portal (see "[Releases and updates](docs/BUILDING.md#releases-and-updates)").

Built with Wails v2 (Go) and React (TypeScript). Spark is an early version:
its tests run end to end against a stand-in for `lor`, and much of it has not
yet been tried on a real Lorica installation or on a Mac. What was tried where
is in "[Not verified yet](docs/NOT-VERIFIED.md)"; the Mac build is described in
"[On a Mac](docs/BUILDING.md#on-a-mac)".

## How it fits together

### The parts

Spark runs on the member's computer. The agent runs in a Lorica sandbox that
shares the project folder; the connectors' tools run on this computer. The
EFP Portal brings what a sign-in adds, and the app's updates.

```mermaid
flowchart LR
  subgraph pc["This computer"]
    page["Spark's window<br/>(a WebView page)"]
    go["Spark's Go side"]
    folder[("Project folder")]
    tools["Connectors' tools<br/>(jira, gh, aws, ...)"]
  end
  subgraph sandbox["Lorica sandbox"]
    oc["OpenCode server"]
    mcp["MCP servers of the platform"]
  end
  portal["EFP Portal<br/>sign-in, connectors, assistant types,<br/>apps, usage, updates"]
  model["Model provider"]
  systems["Jira, Confluence, GitHub, AWS, ..."]

  page <--> go
  go -- "lor run, lor exec" --> oc
  go --- folder
  folder -- "shared as /workspace" --- oc
  oc --> model
  oc --- mcp
  go -- "HTTPS" --> portal
  go -- "runs them for the agent" --> tools
  tools --> systems
```

### A message's way

The host cannot reach ports inside a sandbox, so every request to OpenCode is
one `lor exec` that runs `curl` there
([How it talks to OpenCode](docs/ARCHITECTURE.md#how-it-talks-to-opencode)).

```mermaid
sequenceDiagram
  actor M as Member
  participant P as Spark's page
  participant H as The agent's hub (Go)
  participant O as OpenCode in the sandbox
  participant AI as Model provider
  M->>P: types a message, Enter
  P->>H: SendMessage
  H->>O: POST /session/{id}/prompt_async
  Note over H,O: each request is one lor exec ... curl,<br/>its body a file in .spark
  O->>AI: model request
  AI-->>O: the reply, streamed
  O-->>H: the /event stream (one long-lived curl)
  H-->>P: events
  P-->>M: the reply as it is written, with its tool cards
```

### The main assistant and errands

The main assistant hands a piece of work, an errand, to another assistant,
and Spark brings the outcome back
([The main assistant](docs/MAIN-ASSISTANT.md#errands)).

```mermaid
sequenceDiagram
  actor M as Member
  participant MA as Main assistant
  participant S as Spark
  participant B as billing (another assistant)
  M->>MA: asks about the billing project
  MA->>S: efp assistant send billing, the words on standard input
  S-->>MA: the errand's id, at once
  S->>B: starts it if stopped, sends the brief<br/>in a conversation of its own
  B->>B: works on it
  B-->>S: the turn ends
  S->>MA: the outcome as an event row,<br/>the reply folded under it
  MA-->>M: what came of it
```

### A connector's tool call

The sandbox and this computer share only the project folder. A tool runs on
this computer, on its network, with the member's credentials
([Tools on this PC](docs/CONNECTORS.md#tools-on-this-pc)).

```mermaid
sequenceDiagram
  participant A as Assistant in the sandbox
  participant F as .spark/host in the project folder
  participant S as Spark on this PC
  participant T as The tool (jira)
  participant J as Jira
  A->>F: jira issue get ABC-1 (the efp script writes the request)
  F->>S: Spark sees the request
  S->>T: runs it with its settings, credentials in its environment
  T->>J: on this PC's network
  J-->>T: the answer
  T-->>S: output and exit code
  S->>F: out, err, exit
  F-->>A: the script prints the output and exits with the code
  Note over A,F: credentials never enter the sandbox
```

### Releases and updates

Spark updates itself from the EFP Portal
([Releases and updates](docs/BUILDING.md#releases-and-updates)).

```mermaid
flowchart LR
  build["Jenkins job, or<br/>tools/mac/release.sh"] -- "publish" --> gh["GitHub release"]
  gh -- "pulled on<br/>/desktop/releases" --> portal["EFP Portal"]
  portal -- "/desktop/download" --> fresh["A new install"]
  portal -- "at the start,<br/>then every hour" --> app["Installed Spark"]
  app -- "newer, size, SHA-256,<br/>--self-check" --> swap["Swap and restart"]
```

## What it does

- **[Conversations](docs/USING.md#conversations)**: streaming replies, tool
  cards, permissions and questions, attachments, slash commands, a
  conversation in a window of its own.
- **[Permission levels and plans](docs/PERMISSION-LEVELS.md)**: Plan, Ask,
  Accept edits, Auto and Bypass for each conversation, under the company's
  rules, and plans reviewed beside the conversation.
- **[Connectors](docs/CONNECTORS.md)**: the sandbox's MCP servers, and the
  Portal's connectors, whose tools run on this PC with the member's
  credentials.
- **[Instructions and skills](docs/INSTRUCTIONS-AND-SKILLS.md)**: from a folder
  on this computer or from an assistant type of the Portal.
- **[The main assistant](docs/MAIN-ASSISTANT.md)**: one conversation that goes
  on and hands errands to the other assistants.
- **[Scheduled conversations](docs/SCHEDULES.md)**: prompts Spark sends to an
  assistant by itself, set up in the Scheduled view or from the chat.
- **[The browser and the Mobile tab](docs/BROWSER-AND-MOBILE.md)**: a browser
  the assistant drives beside the conversation, and apps on phones used,
  recorded and replayed.
- **[Apps](docs/APPS-IN-SPARK.md)**: Spark apps from the Portal, and apps made,
  tried and published from Spark.
- **[Updates](docs/BUILDING.md#releases-and-updates)**: Spark keeps itself
  current from the Portal, on Windows and on a Mac.

## Build and run

Needs Go 1.26 or newer and Node.js (20.19+ or 22.12+) with npm. The Wails
build tool is pinned in `go.mod` and runs as `go tool wails`, so there is
nothing else to install, and no C compiler is needed.

```
go tool wails build      # -> build\bin\Spark.exe
go tool wails dev        # the app with live reload
```

The interface alone, in a browser, with a scripted stand-in for the Go side:

```
cd frontend
npm install
npm run dev          # http://localhost:5199
```

The tests:

```
go test ./internal/... ./tools/...
```

The steps one at a time, the Portal a build talks to, the Mac build and
releases are in [Build and run](docs/BUILDING.md#build-and-run); every test is
in [Tests](docs/TESTS.md). Without Lorica, the app offers a demo
([Trying it without Lorica](docs/BUILDING.md#trying-it-without-lorica)).

## Documentation

| Document | What it covers |
| --- | --- |
| [Using Spark](docs/USING.md) | who it is for, the window, conversations, questions, slash commands, closing the window, languages |
| [Permission levels and plans](docs/PERMISSION-LEVELS.md) | the five levels, the company's rules, Spark's check at Auto, Always, plans and Plan Review |
| [Connectors and tools on this PC](docs/CONNECTORS.md) | MCP servers, the Portal's connectors, signing in, how an agent calls a tool, credentials, network, the logs of a tool that fails |
| [Instructions and skills](docs/INSTRUCTIONS-AND-SKILLS.md) | a folder on this computer or an assistant type of the Portal, and how an agent gets them |
| [The main assistant](docs/MAIN-ASSISTANT.md) | its one conversation, errands, its note and model, what it keeps, its connectors, whose turn it is |
| [Scheduled conversations](docs/SCHEDULES.md) | the Scheduled view, schedules set up from a conversation, their settings, runs and notices |
| [The browser and the Mobile tab](docs/BROWSER-AND-MOBILE.md) | `efp browser`, tabs, profiles and saved sign-ins; phones, recording and replay |
| [Apps in Spark](docs/APPS-IN-SPARK.md) | the Apps view, making, publishing and trying an app |
| [Writing a Spark app](docs/APPS.md) | the guide Spark gives an assistant that writes an app |
| [Building, releases and the Mac](docs/BUILDING.md) | build and run, the demo, releases and updates, on a Mac |
| [How Spark works](docs/ARCHITECTURE.md) | creating and starting sandboxes, how it talks to OpenCode, usage on the Portal, the code's layout, the look |
| [Tests](docs/TESTS.md) | the Go tests, the main assistant with a model, real Portal and tools, the end-to-end check |
| [Not verified yet](docs/NOT-VERIFIED.md) | what was tried where, and what was not |
| [Brand files](brand/Spark/README.md) | which files of the Spark A08 brand package the app uses, and where |
