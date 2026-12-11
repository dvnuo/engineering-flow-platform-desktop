# Apps in Spark

Spark apps in Spark: the Apps view, and apps made, tried and published from
Spark. How to write an app is [docs/APPS.md](APPS.md), the guide Spark gives
an assistant that writes one.

**Contents** ([all documents](../README.md#documentation))

- [The Apps view](#the-apps-view)
- [Making and publishing an app](#making-and-publishing-an-app)
- [Trying an app while it is made](#trying-an-app-while-it-is-made)

## The Apps view

A view that a sign-in to the Portal adds.

**Apps** shows the member's Spark apps on the Portal and the ones shared
with them, as cards. A Spark app is a fixed flow in a page of its own (a
form, a few steps, a report), with no chat box. Open runs it here, full-page
in the main window: the first time, Spark names what it asks to use (folders
the member picks, the phones plugged in, the member's image model, a
connector as them) and the member allows it or not. The app reaches past its
page only by asking Spark, which checks each request
(`internal/desktop/apps.go`, `internal/apps`).

Phones are reached by their kind's own way (`internal/devices`): an Android
phone through the member's own adb, Android's platform-tools, which Spark
looks for on the PATH, in the Android SDK and where Homebrew puts it; a
HarmonyOS phone through the member's own hdc, from the HarmonyOS SDK's
toolchains, looked for on the PATH, where the SDK's variables point and where
DevEco Studio puts it; an iPhone through Apple's own device service (which
iTunes or Apple Devices installs on Windows, and a Mac has), spoken to
directly with the pairing the phone made when the member trusted this
computer. Spark carries none of them (Google's licence does not allow handing
adb on). An app sees a phone's screenshots and screen recordings only: on
Android in the folders phones keep them in, on HarmonyOS in the gallery's
screenshot and screen recording albums (before API 21, which shows no
albums, the media library's newest pictures and videos), on an iPhone the
PNG screenshots and MP4 screen recordings of its camera roll. It copies them
into a folder the member gave it, removes them from the member's click (not
from an iPhone, nor from a HarmonyOS phone before API 21), and takes a
screenshot (not of an iPhone, which takes one only by its buttons): each
phone says its kind and what it can do. adb's and hdc's own servers are left
running, as Android Studio and DevEco Studio leave them. The demo mode has a
made-up phone of each kind.

Assistants reach the same phones with `efp phone` in their sandbox, a
command Spark answers itself, as it answers `efp app`
(`internal/desktop/phone.go`): `list`, `media` (the newest first), `pull`
(copied into the project, into `/workspace/phone` unless `--to` names
another folder of it) and `shot` (a picture of what the phone shows, into
the project). It removes nothing from a phone. Settings' *Phones* switch
takes it away from every assistant at once. The model is the Image analysis connector's: one
picture and a question at a time, answered by `inspect-image` on this
computer (`internal/hosttools/askimage.go`), counted as one of its runs.

## Making and publishing an app

Apps are made and published here too (`internal/desktop/appmake.go`,
`internal/apppublish`).
**New app** makes the app's folder in an assistant's project, with a first
page and the guide (`.spark/spark-apps.md` and `.spark/example-app` in the
project), and hands it to that assistant to write. **Publish** sends the
folder to a private repository of the member's on GitHub through their
GitHub connector, invites the Portal's service account to read it, registers
the app on the Portal and deploys it (the Portal's
`docs/DESKTOP_CONTRACT.md`, section 11.3); **Manage** changes who may open
it, rolls it back or deletes it. The GitHub token stays in Spark's own
process. **Open an app from a folder…** runs one from this computer, for its
author. How to write one: `docs/APPS.md`; a whole example:
`examples/apps/hello`.

An app's pages are laid out with the parts of Spark's own style sheet
(`internal/apps/sdk/spark-app.css`, served to every app as
`_spark/spark-app.css`), so that an app has no layout of its own to write:
two shapes of page (a column of cards; a bar, a list and what is chosen),
buttons, inputs and selects of one height, a labelled field (`.field`),
fields side by side whose labels, controls and hints each stay on one line
whatever wraps (`.form`), settings with their labels beside them (`.fields`),
tables whose headings stand over their columns and whose cells a control
fills, notices, pills, an empty state, dialogs, menus, tabs. The guide's
"Laying out a page" gives the rules and pages to copy, a new app's first page
names the parts in a comment, and the examples in `examples/apps` are built
from the parts alone. `internal/apps/kit_test.go` keeps the guide and the
hello example to parts the kit has.

## Trying an app while it is made

An app being made is tried beside its assistant's conversation
(`internal/appdev`, `frontend/src/trial.ts`, `components/panel/Trial.tsx`). **Try** opens it in the
**App** tab of the side panel, under the same rules and questions as a
published app, and loads it again by itself when its files change; what it
throws or logs as an error shows in a bar under it, with **Send to
assistant**. The assistant tries it too, with `efp app` in its sandbox (open,
logs, the page as text with numbered parts, the layout measured, click,
type, press, scroll, wait, a picture), a command Spark answers itself over
the same channel as the tools on this PC, for an app in that assistant's
project only. `efp app check` measures the page as it stands (`check` in
`internal/apps/sdk/dev.js`) and says in words what is out of line, with the
numbers and what puts each right: controls of one row that differ in height
or stand at different heights, words above a control that do not start where
it does, what sticks out of its box or of the page or is cut off, controls
that overlap or nearly touch, a tick box that is not on a line with its
words, a field too narrow to show what is in it, a field of a form that holds
two controls or two hints, words that do not fit their button, words under
11px. What a folded part of the page hides is left out. So an assistant puts a crooked page right without
looking at a picture; `efp app open` says how many things the check counts.
It measures and does not judge the look as a whole, which a picture shows. While the
assistant drives the app, its calls to the member's files, phones, connectors
and model are held back unless the member allows them in the panel, and calls that need the
member's own click are refused. The member can mark places on the page
(**Mark**: click an element or drag a box), write what should change at each,
and send them to the assistant: the composer gets each mark's element and
note, with a picture of the app with the marks' numbers, to read over before
sending. The pages of a tried app get a helper script
(`internal/apps/sdk/dev.js`) that the pages of a published app never get, and
its files are read from the folder as publishing would send them: no hidden
files, no links (`internal/apps/folderfs.go`). The picture is taken of Spark's
own window (`internal/nativewin`); on a Mac there is none yet.

What Spark runs by itself on this computer is under "[Scheduled
conversations](SCHEDULES.md)". The Portal's own tasks are not shown in Spark (0.36.1): they
are started and followed on the Portal.
