# Building, releases and the Mac

How Spark is built and run, tried without Lorica, released and updated, and
what differs on a Mac.

**Contents** ([all documents](../README.md#documentation))

- [Build and run](#build-and-run)
- [Trying it without Lorica](#trying-it-without-lorica)
- [Releases and updates](#releases-and-updates)
- [On a Mac](#on-a-mac)

## Build and run

Needs Go 1.26 or newer and Node.js (20.19+ or 22.12+) with npm. The Wails
build tool is pinned in `go.mod` and runs as `go tool wails`, so there is
nothing else to install, and no C compiler is needed.

The frontend's `prebuild` step puts the Appium Inspector's web build (the
`dist-browser` folder of the npm package `appium-inspector-plugin`, Apache-2.0,
a pinned version) into `internal/mobilehost/inspector/dist`, where Go embeds it
for the Mobile tab; it comes from the npm registry this machine is set up for,
and nothing in it is run while building. `SPARK_INSPECTOR_TGZ=<file>` takes the
package from a tarball instead, and `SPARK_INSPECTOR_SKIP=1` builds without the
Inspector (the Mobile tab then replays but does not record).

```
go tool wails build      # -> build\bin\Spark.exe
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
go vet -tags desktop,production . ./internal/desktop
go test ./internal/... ./tools/...
go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -platform windows/amd64
go run ./tools/release describe      # the version, size and SHA-256; see "Releases and updates"
go run ./tools/release publish       # with a GitHub token: the release the Portal pulls
```

The EFP Portal a build talks to, and updates itself from, is set when it is
built, and a member can name another in Settings:

```
go tool wails build -ldflags "-X main.PortalURL=https://portal.example"
```

The model a main assistant works with is named the same way
(`-X main.MainModel=google-vertex/gemini-3.7-pro`, the pipeline's
`DESKTOP_MAIN_MODEL`); a build that names no model has GPT-6.1 Sol, and
`-X main.MainModel=none` has the platform's default (see [The main
assistant, Its model](MAIN-ASSISTANT.md#what-it-is-told-and-its-model)).
When `DESKTOP_MAIN_MODEL` is left unset for the Mac release, it is left
unset for the Windows build of the same version too, not set to `none`, as
`tools/mac/release.sh` says.

The frontend comes first because the app embeds `frontend\dist`. Behind a
company proxy, point `GOPROXY` and npm's `registry` at it; every Go module,
the build tool's included, is pinned in `go.sum`. `frontend/package.json`
overrides `tinyexec` (which mermaid brings in, and which is not part of the
built page) to 1.4.0, for every package that asks for it: that release
downloads through the company's Nexus, and 1.5.0, which the lock held
before, does not. What the Jenkins job needs from an agent, and its
settings, are described at the top of `Jenkinsfile`.
The executable carries no code-signing certificate.

The Mac app is built on a Mac, which also needs Xcode's command line tools
(`xcode-select --install`): there the window is the system's own WebKit,
reached through cgo.

```
go tool wails build -platform darwin/arm64         # -> build/bin/Spark.app
codesign --force --deep --sign - build/bin/Spark.app  # signed ad hoc
go run ./tools/release pack build/bin/Spark.app       # -> build/bin/Spark-darwin-arm64.zip
```

The zip is what members download and what installed apps update from. The
Jenkins job runs these steps on a Mac agent when one is named
(`DESKTOP_MAC_AGENT_LABEL`). Without one, `tools/mac/release.sh` runs the
same steps on a Mac, publishing included (see "A release for a Mac").

The interface alone, in a browser, with a scripted stand-in for the Go side:

```
cd frontend
npm install
npm run dev          # http://localhost:5199
```

What the stand-in shows is chosen in the address: `?lang=en|zh-Hans|zh-Hant-HK`,
`?theme=light|dark`, `?os=mac`, `?lor=missing`, `?empty=1`, `?portal=in|none`,
`?update=1|manual|must`, `?kit=error|pending`, `?apps=none|off|fail`,
`?boot=<ms>|fail` (holds the start that long, or fails
it, to show the start screen).

## Trying it without Lorica

On first start, if `lor` is not found, the app offers **Try the demo** (also
under Settings). In demo mode the app's own executable stands in for `lor`
and a scripted OpenCode answers, so every screen can be seen: streaming
replies, tool cards, a permission request ("please commit and push"), a
question from the agent ("ask me before you start"), an MCP lookup ("look up
my Jira tickets"), a failed turn ("simulate error"), a turn whose model is
retried three times and then answers ("simulate retry"), commands and skills
(`/`), MCP servers with their switches, an errand ("hand this over to
another assistant", said to the main assistant), and what a sign-in to the Portal
adds: a stand-in Portal inside the app signs the demo in, a connector's
switch downloads its (stand-in) tool, "use the tools on this PC to look up
Jira" makes the agent call it, New agent offers two assistant types, and the
Apps view lists what the stand-in holds. Demo data is kept apart
from real data and nothing leaves the machine.

## Releases and updates

**For the member.** The app asks the EFP Portal which build of it is on
offer: a few seconds after it starts, every hour, and from Settings ("Check
for updates"). No sign-in is needed for that. When a newer build is there, a
mark appears at the bottom of the rail; its dialog has one button, "Update
and restart". The app downloads the build, checks it, puts it in its own
place and starts it. An agent that is working at that moment is interrupted,
and the dialog says so.

**What is checked** before a download takes the app's place: that the build
on offer is for this kind of computer, that its version is greater than the
app's own (an app is never taken back to an older build), that the download
has the size and SHA-256 the Portal stated, and that the new program runs on
this PC and says it is that version (`Spark.exe --self-check` prints
the version and ends). The Portal is trusted for the app's builds as it is
for the connectors' tools: builds carry no signature of their own, and what
the Portal the app talks to offers, over that connection, is what is
installed. Whoever can change the Portal's files, or the GitHub release an
administrator pulls there, decides what installed apps run.
So the app installs a build by itself only from a Portal it reaches over
HTTPS (or on this computer); with a plain `http://` address it shows the
newer build and opens the Portal's download page instead.

**The swap.** Windows lets a running program be renamed, not overwritten. The
running build becomes `Spark.old.exe`, the download
(`Spark.new.exe`) takes its name, the new build is started, waits for
the old one to end and removes it. Nothing is installed and no administrator
rights are needed, as long as the app's own folder can be written to. Where
it cannot (Program Files, a read-only share), the dialog opens the Portal's
download instead, and the member puts the new program in place by hand.

**The program's name.** The program is `Spark.exe`, and on a Mac the app is
`Spark.app` with the program `Contents/MacOS/Spark`; the menu bar and the
window say Spark. An update puts the new build where the running one is,
under the name it has there, so a renamed program or app and its shortcuts
keep working; on a Mac the app's contents are replaced whole.

**From a build before 0.9.0.** Those builds installed only a release signed
with a key compiled into them, and none was built with one: they show that a
newer build is on the Portal and open its download page, and the member puts
the new program in place by hand once. From then on the app updates itself.

**Too old for the Portal.** A Portal can name the oldest version it still
answers (`EFP_DESKTOP_MINIMUM_VERSION` there; the app says its version in
`User-Agent: Spark/<version>`). An older app is refused when it signs
in or asks for its connectors. It then shows the update without being asked,
keeps a red mark on the rail, and its tools on this PC are paused until it
is updated. The sign-in and the switches are kept.

**Making a release.**

1. Raise the version in `internal/version/version.go` and in `wails.json`; a
   test keeps the two equal. Apps take a release only when its version is
   greater than theirs.
2. Build. `go run ./tools/release describe` writes `Spark.release.json`
   next to the executable: the version, the size and the SHA-256.
3. Publish. `go run ./tools/release publish` attaches both files to the
   GitHub release `v<version>` of this repository, which it makes when it
   is not there. It reads a token from `GITHUB_TOKEN` (one that may write
   the repository's releases), refuses a build whose statement is missing,
   does not describe it or is for another version, and leaves a version
   alone that is published already. The Jenkins job does this for builds of
   `master` once `DESKTOP_GITHUB_CREDENTIAL` names the token's credential.
4. On the Portal, an administrator opens Administration > Spark
   releases (`/desktop/releases`) and pulls the release. The Portal
   downloads the two files with its own token and offers them from then
   on: its download page (`/desktop/download`, open to anyone who can reach
   the Portal) has the download, and installed apps update. No member needs
   access to GitHub, and the Portal needs no new
   image. The page also goes back to the release before, which changes
   what a new download gets; an installed app never goes back.

A Portal can still be built with the two files in its image instead (its
`scripts/prepare-desktop-tools.sh` takes them from `DESKTOP_APP_SOURCE`); a
pulled release is offered before the image's.

**A release for a Mac** is the same release with two more files. On the Mac
agent, `go run ./tools/release describe "build/bin/Spark.app"` packs
the app into `Spark-darwin-arm64.zip` and writes
`Spark-darwin-arm64.release.json` beside it. The statement names the
platform, and a Mac takes no Windows release and Windows no Mac's. `publish` then adds the
two files to the release `v<version>` the Windows build made (or makes it,
when the Mac comes first). One pull on the Portal takes what the release
holds for each platform. A release may hold one platform alone: the other
then stays on the Portal as it was.

**Without a Mac agent in Jenkins**, a release for a Mac is made on any Mac
with Go, Node.js and Xcode's command line tools, in a checkout of
`origin/master` at the version to release (the Windows release's, when that
was published first):

```
tools/mac/release.sh               # checks, build, ad hoc signature, describe, publish
tools/mac/release.sh --no-publish  # everything but the publishing
```

It does what the Jenkins job's Mac stages do and reads the same settings
from the environment (`DESKTOP_PORTAL_URL` and `DESKTOP_MAIN_MODEL`, which
must be the Windows build's, `DESKTOP_GOPROXY`, `DESKTOP_NPM_REGISTRY` and
the rest; `--help`
lists them). To publish, it asks for the GitHub token before the build starts,
without showing it, unless `GITHUB_TOKEN` is set, and it publishes only a
commit on `origin/master` with no uncommitted changes. Then pull the release
again on the Portal.

## On a Mac

For a Mac with Apple silicon (`darwin-arm64`), macOS 11 or newer. The app
does what it does on Windows; this is what differs.

**Getting it.** The Portal's download page (`/desktop/download`) offers
`Spark-darwin-arm64.zip`. Unpack it and move `Spark.app` to the
Applications folder, or to another folder of your own. The app is signed ad
hoc: it carries no Apple Developer ID and is not notarised, so macOS refuses
it the first time it is opened. Open it once, close the message, then allow
it under System Settings > Privacy & Security ("Open Anyway"). Where that
button does not appear, `xattr -dr com.apple.quarantine /Applications/Spark.app`
in a terminal does the same. Updates the app fetches itself
are not asked about again.

**The window** keeps the Mac's own title bar and its three buttons; the page
draws none.

**The browser** beside a conversation needs macOS 11 or later. Its page is
a WKWebView, the Mac's own WebKit, beside Spark's page in the main window
(`internal/browser/view_darwin.go`, `webkit_darwin.go`). WebKit has no
DevTools protocol, so what the commands ask of the page is done with
WebKit's own calls (`webkit.go`), in a content world of Spark's own that the
page's scripts cannot see. Where it differs from Windows:

- A **click** is a mouse event handed to the page's view alone: the page
  takes it for the member's hand, the pointer does not move, and macOS asks
  for no permission.
- A **key** is pressed by a script in the page (`webkit.js`), not by the
  keyboard: a key WebKit hands back unused would reach Spark's own page (Enter
  would send the member's half-written message) and the menu (Command+Q).
  The page hears keydown, keypress and keyup made by a script, and the script
  does what a browser does with the key (Enter submits the form, Tab moves
  on, the arrows move the caret or scroll). Some pages ignore keys a script
  made, and a page may not let what follows a key alone (opening a window,
  playing sound) happen. Text goes in through the page's own editing, never
  through the member's input method; keys reach the page's own document,
  not a frame inside it; copy, cut and paste do not touch the clipboard.
- **Sign-ins last** from one start to the next on macOS 14 and later, in a
  data store Spark names (one for each named profile); on macOS 11 to 13
  they last only while Spark runs. **Clear browser data** empties the store
  and removes it. A page in a window of its own is in an NSWindow of
  Spark's.
- **Downloads** need macOS 11.3 or later; below that a download is refused
  and the assistant is told.
- A page's "leave this page?" question and a site's own sign-in box (HTTP
  authentication) are not shown: the page is left, and the site's refusal
  shows. The camera and the microphone are refused. A click on a list opens
  the Mac's own menu, which waits for the member; `type` picks an option
  without it.
- `shot --full` draws the page from the PDF WebKit makes of it.

**Scheduled conversations** run only while Spark is open: there is no icon
in the menu bar to keep it running after its window closes (see "[Scheduled
conversations](SCHEDULES.md)"). Whether the member is away is read from CoreGraphics (the
seconds since the last input, and the session's locked screen); a Spark
built without cgo cannot tell.

**lor.** The app looks for `lor` on its PATH. A Mac gives an app started
from the Dock only the system's folders, so the app adds `/opt/homebrew/bin`,
`/usr/local/bin`, `~/.local/bin` and `~/bin`; a `lor` anywhere else is named
in Settings. `lor run` is given a terminal of the app's own (a pseudo
terminal), as on Windows, 120 columns by 40 rows; the size is given once both
ends are open, since macOS clears it when the terminal's own end is first
opened, and lor refuses a terminal of 0x0.

**Project folders.** Lorica shares with a sandbox only folders inside one
folder: `C:\workspace` on Windows, `workspace` in the member's home folder on
a Mac (`/Users/<name>/workspace`). Spark puts project folders there and has no
setting for it. The app assumes that `lor` on a Mac takes the
commands it takes on Windows.

**Files.** Settings, the agent list and cached history are in
`~/Library/Application Support/Spark`; downloaded tools are in
`~/Library/Caches/Spark/tools`, and are fetched again when macOS
clears that folder. The Portal sends a Mac its own builds of the tools (the
app says `platform=darwin-arm64` when it asks); a tool that is one program
has no `.exe` in its name.

**Credentials.** The sign-in and what the Portal sent are encrypted
(AES-256-GCM) with a key the login keychain keeps (service `com.efp.spark`,
account `data-key`), read and written through `/usr/bin/security`. When the
keychain refuses, the sign-in is not kept, and the member signs in again
after a restart. The connectors' proxy's password is sealed with the same key.

**Network.** With the System proxy choice the tools use the proxy servers and
the exceptions entered in System Settings (as `scutil --proxy` prints them).
An automatic proxy configuration (PAC) script is **not** run on a Mac: it is
a program from the network, and the app has nothing to run it in safely.
Behind one, pick This proxy under Connectors > This computer > Proxy, or start
the app with the proxy named, which wins over the system's settings as on
Windows:

```
HTTPS_PROXY=http://proxy.example:8080 "/Applications/Spark.app/Contents/MacOS/Spark"
```

**Updates.** The whole app is replaced. The zip is downloaded next to the
app and unpacked there, the new app is asked for its version
(`Contents/MacOS/Spark --self-check`), the running app is moved aside,
the new one takes its name and is opened, and it removes what was left. The
folder the app is in must be one the member can write to. An app opened
straight from the Downloads folder may be run by macOS from a read-only copy
(App Translocation); it then says that it cannot write to its own folder,
and moving it to Applications settles that.
