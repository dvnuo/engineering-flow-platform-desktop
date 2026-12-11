# The browser and the Mobile tab

Two tabs of the side panel beside a conversation: a web browser that the
member and the assistant share, and the Mobile tab, where an app on a phone is
used, recorded and replayed.

**Contents** ([all documents](../README.md#documentation))

- [The browser beside a conversation](#the-browser-beside-a-conversation)
- [The Mobile tab](#the-mobile-tab)

## The browser beside a conversation

The **Browser** tab of the side panel (or the globe in the conversation's top
bar) holds a web browser of the assistant's own, on this computer
(`internal/desktop/browser.go`, `internal/browser`, `components/panel/Browser.tsx`). The member uses
it as any browser: tabs, an address bar, back, forward, reload. The assistant
drives the same pages with `efp browser` in its sandbox, a command Spark
answers itself, as it answers `efp app`:

```
efp browser open <address> [--new] [--profile <name>]
efp browser page                   efp browser where        efp browser profiles
efp browser tabs                   efp browser tab <n>      efp browser close [<n>] [--all]
efp browser click <n|selector> [--force]
efp browser type <n|selector> <text> [--enter]
efp browser press <key>            efp browser scroll <down|up|top|bottom|n|selector>
efp browser wait <text> [--gone] [--timeout <seconds>]
efp browser wait --selector <css> [--gone] [--timeout <seconds>]
efp browser back | forward | reload
efp browser shot [<file.png>] [--full]
efp browser window [<n>[,<n>...]] [--tile]       efp browser window --back
efp browser signin [<name>]        efp browser logins
```

Every command that acts on a page also takes `--tab <n>`, which acts on that
tab and leaves the tab in use as it was; `open`, `reload`, `back`, `forward`,
`where`, `page`, `shot`, `wait` and `scroll` take several, `--tab 1,2`, and
answer for each (the pages load at the same time; a picture of each is named
after its tab).

`page` gives the page as text with a number for each part that can be
clicked or typed into; the numbers are what `click` and `type` take. Clicks
and keys are the engine's own input, as a person's are (on a Mac a key is
pressed by a script in the page: see "[On a Mac](BUILDING.md#on-a-mac)"), and the page is read in a
script world of Spark's own that the page's scripts cannot see. A download
lands in the project's `downloads` folder (`/workspace/downloads/`).

The browser keeps up to eight tabs, numbered `[1]`, `[2]` and so on; a
number stays with its tab while it is open. One tab is in use at a time:
the panel shows it, and every command but `open --new`, `tabs`, `tab` and
`close <n>` acts on it. `open` goes to an address in the tab in use;
`open --new` opens a tab beside it, which comes into use, so a page the
assistant still needs stays where it was and `tab <n>` goes back to it. A
page that would open a window (a link to a new window, a script's
`window.open`) opens a tab beside its own, and when that page is the one in
use the new tab comes into use; with eight tabs open it opens in its own tab
instead. `close` closes the tab in use (the next one comes into use),
`close <n>` another, and `close --all` the browser. `where` names the tab
in use when more than one is open, and `tabs` lists them with the one in
use marked `*`. When more than one tab is open the panel shows a strip of
them above the address bar: a click brings a tab into use (the assistant is
told so with its next command), the cross or the middle button closes one,
a dot marks a tab still loading or asking the member something, and `+`
opens a new one at the address bar. What happens in a tab that is not in
use (its page does not load, asks the member something, opens a tab, or its
process ends) is told to the assistant with its next command, with the
tab's number.

**Profiles.** Every assistant's tabs share one profile by default, and so
does the member's own use of the panel: a site signed in to once is signed
in for all of them, and signing out signs all of them out. `efp browser
--help` tells the assistant so, and to sign out, switch accounts or clear a
site's data only when the member asks. A **named profile** keeps its sign-ins
apart (two AWS accounts side by side, say): `open --profile "<name>"` opens a
tab in it, making the profile when there is none of that name, and a new tab
opened from a tab in a profile stays in that profile. Named profiles are
shared by every assistant too; `profiles` lists them, `tabs` and `where` name
a tab's profile, and the tab strip marks it with the profile's colour (the
menu beside `+` opens a tab in any of them). On Windows a profile is a
WebView2 profile (`ControllerOptions.ProfileName`; its folder is
`EBWebView\WV2Profile_<id>` in the browser's folder), on a Mac a WebKit data
store of its own.

**Windows of their own.** `window` puts the tab in use (or the tabs named) in
a window of its own on the member's screen, `--tile` lays the assistant's own
windows side by side on the screen its first one is on (another assistant's
stay where they are), and `window --back` puts them back in the
panel; so does the member closing a window, and the layers button in the tab
bar puts the tab in use out or back. A page in its window goes on as before:
the commands act on it, and the panel says where it is, with buttons to bring
it to the front, put it back and lay the windows side by side. What the
assistant asks the member to allow is still answered in the panel: the
window's title says it waits and the window flashes.

**Saved sign-ins.** The member saves sign-ins for the assistants in
Connectors > This computer > Browser: the sites one is for (exact host names,
or `*.example.com` for the sites under a name, but never `*.com.hk` or
another public suffix; `https` only, but `http` on this
computer), the user name, the password, if they want the key of the site's
one-time codes (base32, as the site shows it beside the QR code), the profile
it may be used in (any, the shared one, or a named one) and the assistants
that may use it (all by default). `efp browser logins` lists the ones the
assistant may use, with no password; `efp browser signin [<name>]` fills the
page in and sends it (the user name and the password, on one page or one
after the other, then the code when the page asks for one), and tells the
assistant what was filled in, never the values. Each use asks the member in
the panel first (**Allow once**, **Always allow** for that sign-in, or
**Don't allow**) unless they switched asking off, and a note says each time a
sign-in was used. The sign-ins are sealed for the member's account on this
computer (`internal/secret`, `logins.sealed` in the browser's folder): they
never go to the Portal or into the sandbox, and the assistant's own typing
still never goes into a password field.

What the browser holds back:

- **Passwords and one-time codes** are never typed by the assistant: a
  password field, or a field for a code, is marked "secret" in `page`, and
  `type` and `press` refuse it. The member types it in the panel.
- **What sends, submits or deletes** waits for the member: a click on a
  submit button or on one whose words say send, submit, delete, pay and the
  like, Enter in a field that is not a search, and a page's keyboard
  shortcut (a key with Control, Alt or the Windows key, Command on a Mac,
  other than select all, copy, cut, paste, undo and redo) show a bar in the tab
  with what the assistant would do. **Allow once**, **Allow on <site>**
  (while the tab stays on that site) or **Don't allow**; with no answer
  in five minutes it is not done. The taskbar button flashes while it waits,
  and a note says so when the member looks at another assistant.
- **The member can take it over**: the pointer button in the tab's bar.
  The assistant's commands then wait until it is given back.
- **A page's questions** (confirm, prompt, "leave this page?") are answered
  by the member in the tab; an alert is answered at once and its text is
  told to the assistant.
- **Addresses** are web pages only: `file:` addresses, the engine's own
  pages and other programs' addresses are refused, and so are Spark's own
  servers on this computer (the apps' server, the bridge of the conversation
  windows).
- The browser has **a profile of its own** (`%APPDATA%\Spark\browser`; on a
  Mac a WebKit data store of its own), apart from the member's everyday
  browser and from Spark's own page; on Windows, pages of the member's
  organisation sign in with the account Windows is signed in to.
  Connectors > This computer > **Browser** switches it off for every
  assistant (`efp browser` is then neither listed nor run), keeps the named
  profiles (rename, colour, clear one, delete one) and the saved sign-ins,
  and **Clear browser data** forgets the sign-ins, cookies and what pages
  stored of every profile. Nothing on that page goes to the Portal.

The page is laid over the tab, not part of Spark's page (a window of its
own on Windows, a view beside Spark's page in its window on a Mac): it shows
in the main window only (not in a conversation's own window), and hides
while a menu or a dialog of Spark's lies over it. On Windows it stops a few
pixels short of the window's edges, which Spark's page watches for the
pointer to resize the window by. Each assistant has tabs of its own, and
only the tab in use is shown. It needs no Portal sign-in. On a Mac it needs macOS 11 or later; below
that the tab is not shown and `efp browser` says it is not available.

## The Mobile tab

The phone button beside a conversation (the main window only) opens the
Mobile tab while the member is signed in and the BrowserStack connector is on
and set up, with an account, the phones of this computer, or both. In it the
member starts an app on a phone and uses it through the Appium Inspector,
which comes with Spark; what they do is recorded, saved into the assistant's
project, compiled into a test script and replayed, and the assistant is told
where each result is.

- **Start.** Devices from this computer or BrowserStack, the platform, the
  device (any phone, or one of the list), and the app: on this computer a
  build picked from this computer (an `.apk`; an `.ipa`, or a simulator's
  `.app` zipped) or the package name / bundle id of an app already installed;
  on BrowserStack one of the member's uploaded builds, or a build uploaded from
  here. The first recording may be named. The device starts and the app is
  installed, which can take minutes; BrowserStack holds a device for a time,
  shown in the tab's head, which the member can extend.
- **Record.** The Inspector shows the device and its elements; every tap and
  every text typed through it is an action of the current recording. Save
  writes what was done since the last save into the project as
  `mobile/recordings/<name>.wdlog.json`, under the name chosen, and goes on
  into the next recording on the same device, as it is. A name already in the
  project is replaced, after a warning. Finish lets the device go; when the
  current recording holds actions not saved, it asks first.
- **Compile.** A saved recording compiles into a test script and the report
  that grades it, `mobile/scripts/<platform>/<name>.yaml` and `.report.json`.
- **Replay.** A recording or a script of the device's platform replays on the
  device, from the app restarted, the app reset, or the screen as it is. What
  it types that the recording kept secret (a password) is asked for when the
  replay needs it, used for that replay and never saved. The result, its
  report and what it collected go to `mobile/replays/<id>/`; the device is
  given back to the Inspector afterwards.
- **The assistant.** A saved recording, a compiled script and a finished
  replay each put a line into the message box, which the member sends: the
  file's path, and for a replay how many parts passed and where one failed.
  The list under the start form shows what the project's `mobile/` holds.

The work is done by mobile-auto's recording core (`mobile-auto record
serve`), which Spark runs as the connector's tool, in the job the connector
keeps (so it ends with the connector's settings, when it is switched off, and
at sign-out). It listens on the loopback address and answers only a caller
that shows the key Spark gave it; Spark's Go side is its only caller. The
Inspector is served from a loopback server of Spark's, which passes its
WebDriver calls on to the core and adds the key: the Inspector page never sees
it. A command the core runs for long (starting a device, a replay) is answered
as a job, which Spark follows until it ends. The tab is drawn again from the
core's state, asked every few seconds, so a recording survives the page being
loaded again. Recording a phone of this computer needs the member's Appium
(see "[Tools on this PC](CONNECTORS.md#tools-on-this-pc)").
