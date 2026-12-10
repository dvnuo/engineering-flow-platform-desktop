# Writing a Spark app

A Spark app is a fixed flow in a page of its own: a form, a few steps, a
report. It runs in Spark's main window, full-page, on the member's computer.
It has no chat box; open-ended work is for an assistant and its skills.

An app is plain HTML, CSS and JavaScript. It reaches past its own page only
by asking Spark, through `spark-app.js`, and Spark checks every request
against what the member allowed.

## The folder

```
my-app/
  efp-app.json
  index.html
  app.js
  icon.png
```

`efp-app.json`:

```json
{
  "name": "Evidence",
  "description": "Collects the evidence of a change into a folder.",
  "icon": "icon.png",
  "type": "spark",
  "entry": "index.html",
  "permissions": ["files", "connector:jira"]
}
```

(Other permissions: `device` for the phones plugged in, `model` for the
member's image model, `browser` for a browser of its own, `assistant` for
the member's assistants; see Permissions.)

- `type` is `spark`.
- `entry` is the first page, `index.html` when left out.
- `permissions` lists what the app asks for; see below. Storage, links and
  copying need none.
- `scheduled`, optional, lists work the app can do on a schedule with no one
  watching; see Scheduled tasks.

At most 1000 files and 20 MB in all, with plain relative names. Hidden files
and folders (a name that starts with `.`) and links are left out. A name not
every computer can write (one of `<>:"|?*\`, a trailing dot or space, `CON`,
`NUL`, `COM1` and the like) stops a publication until it is renamed.

The page loads the SDK from the reserved `_spark/` folder of its own
address:

```html
<link rel="stylesheet" href="./_spark/spark-app.css">
<script src="./_spark/spark-app.js"></script>
<script src="./app.js"></script>
```

`spark-app.css` gives the page Spark's look (fonts, colours in light and
dark) and the parts it is laid out with: see Laying out a page.
`examples/apps/hello` is a whole app that uses each part of the SDK. Three working ones share a QA
member's evidence folder, one step of a test run each:
`examples/apps/phone-screenshots` copies the screenshots and screen recordings
from an Android phone (or watches an Inbox that another phone's are imported
into) and sorts them into a folder per case; `examples/apps/stitch-and-compress`
stitches a case's pictures, compresses its recordings, zips and renames its
files; `examples/apps/upload-evidence` has the model check each case's
pictures against its check points and uploads them to a Zephyr test cycle or
a table on a Confluence page with each case's status. They find each other's
work by the folder's layout alone: an `Inbox`, and a folder per case whose
name begins with its Jira ID. Each keeps its own copy of the parts they share
(`shared/`). Their pure parts are tested with
`node examples/apps/evidence_test.js`.

`examples/apps/asg-refresh-check` watches the instance refresh of Auto
Scaling groups in the member's AWS accounts, by hand or as a scheduled task.
It reads which AMI each refresh rolls out before it starts (the member may
confirm it, and a refresh that rolls out another fails the run), follows the
refresh on the command line and in the console pages it opens signed in, side
by side, hands a refresh with no progress for 5 to 60 minutes (10 unless set)
to an assistant with its pictures and scaling activities, and at the end
writes a page on Confluence with a table of the groups, the pictures and the
command line's summary. `node examples/apps/refresh_test.js` tests its pure
parts.

## Laying out a page

`spark-app.css` is the page's whole layout: Spark's colours and type in light
and dark, and the parts a page is built from. Build the page from its parts
and write no layout of your own. A page whose controls differ in height,
whose labels do not start where their controls do, or whose columns are set
by hand in pixels reads as broken however well it works; `efp app check`
measures exactly that, and it must find nothing out of line before the member
sees the app.

The rules:

1. **Two shapes of page.** `<main class="page stack">` is a column of cards
   that scrolls as a whole; `<div class="app">` is a bar along the top, a
   list on the left and what is chosen on the right, each part scrolling by
   itself. Pick one; do not build a third.
2. **Leave the controls as they come.** A button, an input and a select are
   32px high and line up in any row. Never set a height, a padding, a border,
   a line height or a font on one.
3. **A control with a label is a field:**
   `<label class="field">Name <input></label>`. The label is above, the
   control fills the width, a `<small>` under it is its hint. A label is a
   few words; what explains goes into the hint. A field holds one control and
   one hint: controls that belong together go in a `<div class="row">` inside
   it.
4. **Fields side by side go into `<div class="form">`.** It fits as many
   columns as there is room for and keeps the labels on one line, the
   controls on the next and the hints on a third, whatever wraps. What is
   not a field (a tick box, a heading, a row of buttons) and a field with
   `class="field wide"` take a line of their own. A button goes in a `row`,
   not straight into the form. Never lay fields out with a grid, a flex row
   or widths of your own.
5. **A tick box** is `<label class="check"><input type="checkbox"> Words</label>`.
6. **Things in a line go into `<div class="row">`:** buttons, a button and
   what it says afterwards, a field and its button. They stand 8px apart and
   wrap when the page is narrow. `row end` puts them on the right, `row
   spread` at both ends; `class="grow"` on one makes it take the room left.
7. **Things under each other go into `class="stack"`** (12px apart). No
   margins and no `<br>` to space things.
8. **Rows of the same things are a `<table>` with a `<thead>`,** whether
   they are read or edited: each heading stands over its column by itself,
   and a control in a cell fills it. If a column needs a width, set it once,
   on its `<th>`, in percent; `class="fit"` on a `<th>` and its cells makes
   a column as narrow as what it holds (a button, a number, a pill). Never
   line a row of headings up with rows of controls by widths, and never use
   `size=` on an input.
9. **No width in pixels on what holds words or controls.** The app shows in
   a panel some 400px wide and in a window as wide as the screen. `.form`,
   `.row`, `.grow`, percent and `minmax()` adapt; a pixel width does not.
10. **Colours are the kit's.** `var(--text)`, `--muted`, `--faint`,
    `--border`, `--surface`, `--sunken`, `--hover`, `--primary`, `--ok`,
    `--warn`, `--bad`, or the classes `muted`, `faint`, `ok`, `warn`, `bad`.
    The page then follows Spark's light and dark by itself; a colour of your
    own does not.
11. **One `class="primary"` button to a card or a bar.** What removes is
    `class="danger"`; an icon alone is `class="ghost icon-only"` with a
    `title`; `class="small"` is for a button inside a table or a list.
12. **What the kit has no part for** (a grid of pictures, a chart) is the
    page's own, in a `<style>` after the kit's: keep it to that.

A page of cards, with a form, a line of buttons and a table:

```html
<main class="page stack">
  <header class="row spread nowrap">
    <h1>Release notes</h1>
    <button class="primary" id="draft">Draft</button>
  </header>

  <section class="card stack">
    <h2>What goes in</h2>
    <div class="form">
      <label class="field">Project key <input id="project" placeholder="DEMO"></label>
      <label class="field">Version
        <select id="version"></select>
        <small>The fix version of the issues.</small>
      </label>
      <label class="field">Since <input id="since" type="date"></label>
      <label class="field wide">Opening words <textarea id="opening" rows="3"></textarea></label>
      <label class="check"><input id="internal" type="checkbox"> Leave out internal issues</label>
    </div>
    <div class="row">
      <button class="primary" id="save">Save</button>
      <span class="muted" id="saved"></span>
    </div>
  </section>

  <section class="card stack">
    <h2>Issues</h2>
    <table>
      <thead><tr><th>Key</th><th>Summary</th><th class="fit">Status</th><th class="fit"></th></tr></thead>
      <tbody>
        <tr>
          <td>DEMO-1</td><td>Sign-in fails after an update</td>
          <td class="fit"><span class="pill ok">Done</span></td>
          <td class="fit"><button class="small">Leave out</button></td>
        </tr>
      </tbody>
    </table>
    <p class="notice" id="none" hidden>No issue has this fix version.</p>
  </section>
</main>
```

Rows the member edits are the same table, with a control in each cell
(`aria-label` names it, as its heading is not its label):

```html
<table>
  <thead><tr><th>Account</th><th>Region</th><th>Group name</th><th class="fit"></th></tr></thead>
  <tbody>
    <tr>
      <td><select aria-label="Account"></select></td>
      <td><input aria-label="Region" placeholder="ap-east-1"></td>
      <td><input aria-label="Group name"></td>
      <td class="fit"><button>Remove</button></td>
    </tr>
  </tbody>
</table>
<div class="row"><button id="add">Add a group</button></div>
```

A field and its button on one line: in a `row`, the button stands beside the
control, not beside the label. Keep a hint out of such a field.

```html
<div class="row">
  <label class="field grow">Issue key <input id="issue" placeholder="DEMO-1"></label>
  <button id="lookup">Look it up</button>
</div>
```

A list of settings with each label beside its control is `class="fields"`:
a `<label for>` and its control, in turn.

```html
<div class="fields">
  <label for="space">Space key</label> <input id="space" type="text">
  <label for="parent">Parent page</label>
  <div class="row"><input id="parent" type="text" class="grow"> <button>Find</button></div>
</div>
```

The other shape, for an app that lists things and shows the one chosen:

```html
<div class="app">
  <header class="bar">
    <span class="title">Evidence</span>
    <span class="grow"></span>
    <button class="primary">Upload</button>
  </header>
  <div class="split">
    <nav class="side">
      <div class="list">
        <div class="group">Cases</div>
        <button class="item on"><span class="text"><span class="name">DEMO-12 Sign-in</span>
          <span class="sub">4 pictures</span></span><span class="count">4</span></button>
      </div>
      <div class="foot"><button class="ghost">New case</button></div>
    </nav>
    <main class="main">
      <div class="head"><div class="heading"><h2>DEMO-12 Sign-in</h2><span class="sub">4 pictures</span></div>
        <button>Rename</button></div>
      <div class="content">…</div>
      <div class="actions-bar"><button class="primary">Upload</button> <button>Zip</button></div>
    </main>
  </div>
</div>
```

The smaller parts:

| For | Write |
| --- | --- |
| A line that says how things are | `<p class="notice">`, with `bad`, `warn` or `ok` |
| A state beside a name | `<span class="pill ok">Done</span>` (`ok`, `warn`, `bad`, or none) |
| Something is going on | `<span class="spinner"></span>` |
| Nothing yet | `<div class="empty"><h2>No runs yet</h2><p>…</p><button class="primary">…</button></div>` |
| Two or three choices | `<div class="seg"><button class="on">Day</button><button>Week</button></div>` |
| Tabs | `<div class="tabs" role="tablist"><button role="tab" aria-selected="true">…</button>…</div>` |
| A question over the page | `<dialog id="ask"><h2>…</h2><p class="text">…</p><div class="buttons"><button>Cancel</button><button class="primary">Remove</button></div></dialog>`, opened with `showModal()` |
| A note that goes away | `<div class="toast">Saved.</div>` |
| Parts of a card | `<div class="section"><h3>…</h3>…</div>`, a line between them |
| Words cut with an ellipsis | `class="clip"` |
| A table too wide for a narrow page | `<div class="scroll">` round it, and a `min-width` on the table |

`examples/apps/hello` uses the form, the row and the table;
`examples/apps/asg-refresh-check` has a table of rows that are edited;
`examples/apps/upload-evidence` is the `app` shape with `fields`.

## Making and publishing it in Spark

**New app** in Spark's Apps view makes the app's folder in an assistant's
project, `apps/<name>` (`/workspace/apps/<name>` in the sandbox), with a
first page that opens already, and puts a message to that assistant in the
message box: the assistant writes the rest from what the member described.
The app is listed under **Being made**. **Try** opens it in the **App** tab
of the panel beside that assistant's conversation, with the same rules and
questions as a published app. It loads again by itself when its files
change, and its files are read as **Publish** would send them: hidden files
and links are not served. **Keep working on it** goes back to the assistant.

## Trying it, for the assistant: `efp app`

Check your own work as you go, the way the member will use it: run
`efp app` in the sandbox (`efp app --help` lists its commands). The app opens
in the panel beside your conversation with the member, so they see what you
do.

- `efp app open apps/<name>` opens it, or loads it again; with no folder it
  opens the one you are in, or the app you tried last.
- `efp app logs` shows what it logged since it was loaded: console messages,
  errors it threw, files it could not load, and Spark calls that failed.
- `efp app page` shows the page as text, indented as its parts nest. What
  can be clicked or typed into carries a number: `[3] button "Save"`.
- `efp app check` measures the layout as the page stands now and says what
  is out of line, each with its numbers and what puts it right: controls of
  one row that differ in height or stand at different heights, words above
  a control that do not start where it does, what sticks out of its box or
  of the page or is cut off, controls that overlap or touch, a tick box
  that is not on a line with its words, a field too narrow to show what is
  in it, a field of a form that holds two controls or two hints, words that
  do not fit their button, words under 11px. `efp app open` says how many
  it counts. It measures; it does not judge the look as a whole, which a
  picture shows.
- `efp app click 3`, `efp app type 2 "2.4.0" --enter`, `efp app press Escape`,
  `efp app scroll down` use it; a CSS selector works in place of a number.
  Each prints what the page logged meanwhile, so an error a click causes
  shows at once.
- `efp app wait "Saved"` or `efp app wait --selector ".result"` waits for the
  page to show something (`--gone`: until it is gone).
- `efp app shot` takes a picture of the app as it is on the member's screen
  and saves it in `/workspace/.spark/shots/`; read the file to look at it.
  A GitHub Copilot model sees no pictures: on one, run `inspect-image` on
  the file instead, when that tool is offered.
  It works while the member has the conversation in front of them, and not
  yet on a Mac.

The app loads again before a command when its files changed, so a command
always sees what you wrote last. A good round: change the files, `efp app
page`, use the part you changed, `efp app logs`, `efp app check` whenever
the page's layout changed (and once for each state it has: empty, filled, a
dialog open), and `efp app shot` when the look matters. Fix what you find
before you tell the member it is ready: no errors in the logs, and nothing
out of line in the check.

While you drive the app, Spark holds back its calls to the member's files,
phones, connectors and model (they fail with "held back") unless the member
allows them in the panel: use sample data in the app while you build it, or
ask the member to try that part themselves. Calls that need the member's own
click (opening a link, picking a folder or a file, saving, copying, removing
a phone's files) are refused while you drive it.

The member can mark places on the page in the panel and send them to you,
each with what should change there: a mark names the element (a CSS selector
and its text), and a picture with the marks' numbers comes with them.

**Publish** takes it to the EFP Portal with no visit there:

1. Spark reads the folder by the rules above and checks the member's GitHub
   connector: it has to be set up for the GitHub the Portal reads apps from.
2. The files go to a private repository of the member's on that GitHub,
   `spark-app-<folder name>` (`-2`, `-3`… when the name is taken), as one
   commit on its default branch. Spark makes the repository the first time.
   It uses GitHub's API, so no git is needed, and the token stays in Spark.
   The `efp-app.json` it sends lists the member's Portal username under
   `owners` (added when it is missing): the Portal registers an app from
   Spark only for a member its manifest names.
3. The Portal's service account is invited to read the repository; the
   Portal accepts the invitation itself.
4. The app is registered on the Portal as the member's, with who may open
   it: only the member, their group, or every member signed in to the
   Portal.
5. The Portal deploys it, and it shows under **Mine**. Nothing is hosted:
   the Portal packs the folder, and Spark downloads it, checks it against
   what the Portal says of it, and keeps it until the Portal stops listing
   it.

**Publish again** sends what changed to the same repository and deploys it.
**Manage**, on the app's card or in its menu, changes who may open it, lists
its versions, deploys the latest push again, returns to the version before,
or deletes the app. A deleted app's repository and folder stay; publishing
it again makes a new app.

An app can still be registered on the Portal from any GitHub repository, and
sharing with named members is set there. **Open an app from a folder…** at
the foot of the Apps view tries an app from any folder.

## Permissions

| Permission | What the member is told | What it allows |
| --- | --- | --- |
| `files` | Folders and files you pick | `spark.files.*` on folders the member picked for the app |
| `device` | Phones plugged into this computer (Android, HarmonyOS, iPhone): take a screenshot of what they show, and see, copy and remove their screenshots and screen recordings | `spark.device.*` |
| `model` | Your Image analysis model: send it pictures the app was given or made, with the app's questions | `spark.model.ask` |
| `connector:jira` (also `confluence`, `jenkins`, `nexus`, `heet`, `splunk`) | Jira, as you: read and change things there | `spark.connector.run` of that connector's tool, with the member's own settings |
| `connector:aws` | AWS, as you: read your accounts (describe and list, never change), see how your sign-ins stand, and sign in again | `spark.connector.run` of `aws` (reads only) and `aws-auth` (account list, status, login); with `browser`, AWS consoles opened signed in |
| `browser` | A browser of its own on this computer, as an assistant's: open pages, read them, click and type, take pictures, and put pages in windows on your screen. A step that may send something waits for you; with no one watching, it is not done | `spark.browser.*` |
| `assistant` | Your assistants: start a conversation with one of them, with what the app sends, and read its reply. You are told of each | `spark.assistant.*` |

The first time an app opens, Spark names it, its owner and each permission,
and the member allows them or not. It asks again when the owner changes or a
new version asks for more. What an app may use is what it asks for now and
the member allowed. The app's menu shows it, and **Take it all back** ends
the app and forgets the folders it was given.

## The SDK

Every call returns a promise. A refusal rejects with an error whose `code`
says why: `-32001` not allowed, `-32602` bad parameters, `-32002` not found,
`-32000` failed, `-32601` no such call.

```js
const info = await spark.ready;   // {app: {id, name, owner, version}, permissions, context, scheduled}
spark.context;                     // {theme: 'light'|'dark', language: 'en'|'zh-Hans'|'zh-Hant-HK'}
spark.onContext((ctx) => ...);     // Spark's theme or language changed
```

**Storage**: JSON values kept for this app on this computer, 5 MB in all.

```js
await spark.storage.set('draft', {title: 'x'});
await spark.storage.get('draft');   // null when there is none
await spark.storage.delete('draft');
await spark.storage.keys();
```

**Files** (`files`): a folder the member picks is remembered for the app and
named by an id. The id `"app"` is the app's own work folder, always allowed.
Paths are relative to the folder, with `/`; nothing outside it can be named,
links included.

```js
const folder = await spark.files.pickFolder('Where is the evidence?'); // {id, name, path} or null
await spark.files.folders();                       // the folders it was given
await spark.files.list(folder.id, 'logs');         // {entries: [{name, dir, size, modified}], truncated}
await spark.files.stat(folder.id, 'a.txt');
await spark.files.readText(folder.id, 'a.txt');    // readBase64 for bytes; 20 MB at most
await spark.files.writeText('app', 'out/report.md', text); // writeBase64; mkdir
await spark.files.move(folder.id, 'inbox/a.png', 'DEMO-1/a.png'); // inside one folder; never over a file
const src = await spark.files.url(folder.id, 'shot.png');  // for <img>, <video>, until the app closes
```

Files the member picks one by one, and saving, need no permission, since the
member chooses in Spark's own dialog:

```js
const picked = await spark.files.pickFiles({multiple: true}); // [{file, name, size}]
await spark.files.readPicked(picked[0].file, 'text');
await spark.files.pickedUrl(picked[0].file);
await spark.files.save('report.md', text);        // {as: 'base64'} for bytes
```

**Connectors** (`connector:<id>`): runs the connector's tool, as the member,
in the app's work folder.

```js
const r = await spark.connector.run('jira', ['issue', 'view', 'DEMO-1', '--json']);
// {out, err, exit, truncated}
```

At most 200 arguments of 32 KB, 4 MB of `stdin`, two runs of one app at a
time, five minutes and 4 MB of output each. Every argument is read as a
path, and so are an option's value (`--file=x`, `-fx`) and what follows an
`@`: each must stay inside the work folder or a folder the member gave the
app. Text that is no path is fine; write `-R o/r` rather than `-Ro/r`. A run ends
when the app closes. The tool has to be switched on under Connectors.

**AWS** (`connector:aws`): the AWS connector's command line and sign-ins,
held to reading, since the member's role may change far more than an app
needs.

```js
const accounts = (await run('aws-auth', ['account', 'list', '--json'])).accounts; // [{name, account_id, profile, regions, enabled}]
const status = await run('aws-auth', ['status', '--account', 'prod', '--json']);  // {profiles: [{account, present, expired, seconds_remaining}]}
await run('aws-auth', ['login', '--account', 'prod', '--json']);                  // when it is not signed in, or about to lapse
const r = await spark.connector.run('aws', ['autoscaling', 'describe-instance-refreshes',
  '--auto-scaling-group-name', 'web-asg', '--profile', 'efp-prod', '--region', 'ap-east-1', '--output', 'json']);
```

(`run` here is the app's own helper that adds nothing but parsing: aws-auth
answers `{ok, data}` or `{ok: false, error}` with `--json`.)

- `aws` runs the `describe-*` and `list-*` commands of `autoscaling`, `ec2`
  (but `describe-instance-attribute`, which shows user data), `elb`, `elbv2`
  and `cloudwatch`, CloudWatch's `get-metric-data` and
  `get-metric-statistics`, Systems Manager's `describe-parameters`,
  `get-parameter`, `get-parameters` and `get-parameters-by-path` (never
  decrypted), and `sts get-caller-identity`. Before the service only
  `--profile`, `--region`, `--output`, `--query`, `--color`, the timeouts and
  `--no-paginate` are taken; `--endpoint-url`, `--debug`, `--no-verify-ssl`,
  `--ca-bundle`, `--cli-input-*`, `--with-decryption`, `--outfile` and any
  `file://` or `http(s)://` argument are refused. Spark adds
  `--no-cli-pager`. Name the account's profile (`aws-auth account list`
  gives it) and the region.
- `aws-auth` runs `account list`, `status [--account <name>]` and `login
  --account <name>` (or `--all`). A sign-in uses the member's directory
  password: an app signs in to one account once in 10 minutes at most, so a
  sign-in that keeps failing does not lock the member out. Check `status`
  first.
- Nothing else of the connector: no `aws configure`, no credentials, no
  console link.

**Browser** (`browser`): a browser of the app's own on the member's computer
and network, apart from the assistants' and never shown in Spark's panel. It
does what an assistant does with `efp browser`, with the same commands, and
keeps the pages until the app closes.

```js
const t = await spark.browser.open(url, {aws: 'prod', region: 'ap-east-1'}); // {tab, profile, url, title, loading, window}
await spark.browser.open(other, {profile: t.profile});      // a second page, signed in the same
await spark.browser.wait('', {selector: 'table', timeout: 20, tab: t.tab}); // true when it came; 60 seconds at most
await spark.browser.page(t.tab);                             // the page as text, [n] marking what can be clicked
await spark.browser.click('[3]', t.tab);                     // or a CSS selector; type, press, scroll alike
await spark.browser.shot(t.tab, 'app', 'shots/refresh.png'); // {name, size}; {full: true} for the whole page
await spark.browser.reload(t.tab);
await spark.browser.window([], {tile: true});                // its pages in windows of their own, side by side; {back: true} hides them
await spark.browser.command(['scroll', 'bottom', '--tab', String(t.tab)]); // any efp browser command; ['help'] lists them
await spark.browser.close(t.tab);
```

- `aws` (with `connector:aws`) opens that account's console signed in:
  Spark asks the AWS connector for a sign-in link and opens it, so the app
  never sees it, and the page lands on `url` when it is a console address, or
  the console's home in `region` (the account's first when left out).
- The app's pages never open in the member's profiles, which hold what the
  member and the assistants signed in to: the app's browser has profiles of
  its own, empty when made and gone when the app is closed. `profile` names
  one, made when it is not there (left out, the app's first); a console
  opened with `aws` is in the one named after the account.
- A click, a key or a form that may send something waits for the member:
  Spark asks them in a dialog of its own, as it asks for an assistant. In a
  scheduled run, with no one to ask, the step is refused. A page's own
  dialogs (alert, confirm) are dismissed; downloads go to `downloads/` in the
  app's folder.
- `command` takes the same commands as `efp browser` (open, page, click,
  type, press, scroll, wait, shot, tabs, tab, close, window...) with
  `--tab <n>`; it answers what the command says, as text. A picture it takes
  goes to `shots/` in the app's folder, or to the `.png` path it names there.
- The member's saved sign-ins (Connectors → This computer → Browser) are
  for their assistants: an app uses none (`signin` and `logins` are refused).

**Assistants** (`assistant`): an assistant looks at what the app cannot
judge by itself: a refresh with no progress, a failed run. The app starts a
conversation of the assistant's and reads how it stands; the member is told
of each, and finds it in the assistant's conversations, named after the app.

```js
const list = await spark.assistant.list();                // [{id, name, connected}]
const c = await spark.assistant.start(list[0].id, 'Why does this refresh wait?',
  {title: 'web-asg', files: [{folder: 'app', path: 'runs/1/activities.json'}]}); // {assistant, conversation}
const r = await spark.assistant.reply(c.assistant, c.conversation); // {busy, waiting, text, error}
```

The message is at most 32 KB, the title 120 characters, and the files 10 of
20 MB at most, from the app's folders; they go into the assistant's project
as a message's attachments do. The conversation uses the assistant's own
model and thinking level. An app starts six conversations an hour at most,
and reads only those it started (its last 50). `busy` is true while the
assistant works, `waiting` when it asks the member something; `text` is its
last answer.

**Phones** (`device`): the phones plugged into the member's computer by USB.
Only screenshots and screen recordings are reached, never anything else.

- Android, through the member's own adb (Android's platform-tools; Spark does
  not carry it): the folders phones keep them in (`DCIM/Screenshots`,
  `Pictures/Screenshots`, `Movies` and the makers' screen-recorder folders),
  never the camera's photos.
- HarmonyOS, through the member's own hdc (DevEco Studio's; not carried
  either), with developer options on. From API 21 the gallery's screenshot
  and recording albums are reached, and can be removed. Before, mediatool
  gives the gallery's files with no album: the newest 500 pictures and
  recordings are listed, the camera's too, and none can be removed from
  here.
- iPhone, through Apple's own device service (the Apple Devices app or iTunes
  on Windows; every Mac has it), once the phone trusts the computer (tap
  Trust on it when Apple Devices, iTunes or the Finder asks). The DCIM
  folders' PNG files (screenshots) and MP4 files (screen recordings) are
  listed, never the camera's HEIC, JPG and MOV. An iPhone takes a screenshot
  only by its own buttons, and nothing is removed from it here.

```js
const phones = await spark.device.phones();          // [{serial, model, state, platform, canScreenshot, canRemove}]
const files = await spark.device.media(serial);      // [{path, name, size, modified, kind: 'picture'|'video'}], newest first
await spark.device.pull(serial, [files[0].path], folder.id, 'inbox'); // [{path, name, size, skipped}]
await spark.device.remove(serial, files.map((f) => f.path));          // from the member's click only
await spark.device.screenshot(serial, folder.id, 'inbox/now.png');    // {name, size}
```

`pull` copies into a folder the app was given (`"app"` or one the member
picked, under `dir`), keeping the time each was taken. A file already there
with the same size is skipped, so pulling again brings only what is new; one
of another size gets a name of its own (`name (2).png`). A path the phone
does not list now is refused. An error says what the member can do: nothing
to reach the phone with (`-32002`), a phone that has not allowed this computer yet
(unlock it and allow USB debugging), a phone unplugged. `state` other than
`"device"` (`"unauthorized"`, `"offline"`, an iPhone's `"locked"`) means the phone
cannot be used yet. `platform` is `"android"`, `"harmony"` or `"ios"`; show
the screenshot and remove buttons only where `canScreenshot` and `canRemove`
say so. With nothing on the computer to reach any kind of phone, `phones`
fails with `-32002`, saying what each kind needs.
`remove`, like `pickFolder`, is taken only while the member works in the app:
call it from their click, after showing them what goes.

**The model** (`model`): the member's Image analysis model looks at one
picture and answers a question about it.

```js
const r = await spark.model.ask('List the check points this picture shows. Answer JSON: {"covered": [], "missing": []}',
  {folder: 'app', path: 'review/DEMO-1.jpg'});
// {answer, result, model}: answer is the model's answer as text (JSON text when it gave an object)
```

The picture is a file in the app's own folder or one the member gave it:
JPEG, PNG, WEBP or GIF, at most 3 MB unless the connector says otherwise, so
scale a large picture down first. A question counts as a tool run: an app
runs two at a time. The member's Image analysis
connector must be switched on under Connectors; the error says so when it is
not. The question is at most 32 KB.

**UI**:

```js
await spark.ui.openLink('https://jira.example.com/browse/DEMO-1'); // Spark asks the member first
await spark.ui.copy(text);
```

A click on an `http(s)` link in the page goes through `openLink` by itself.

`openLink`, `copy`, `pickFolder`, `pickFiles` and `save` put something in
front of the member or into their clipboard, and `device.remove` empties a
phone, so Spark takes them only while the member is working in the app: its
page is shown, it has the focus, and Spark is asking nothing else. Call them
from a click or a key, not from a timer or as the page loads; otherwise they
are refused (`-32001`).

The app stays open while the member looks at another view of Spark, and is
as they left it when they come back.

## Scheduled tasks

An app can offer work to do on a schedule: pull the new screenshots every
evening, say, or check a page each morning. It lists its tasks in
`efp-app.json`:

```json
"scheduled": [
  {"id": "pull-evening", "name": "Pull today's screenshots", "description": "From every phone plugged in, into the evidence folder."}
]
```

At most 10. An `id` is lower-case letters, digits and dashes, at most 40, and
the app's code uses it; `name` (at most 80 characters) and `description` (at
most 300) are what the member reads. A list Spark cannot read stops the app
opening from a folder, and the Portal's version from being offered on a
schedule.

The member picks when, in Spark's Scheduled view (**What runs: An app's
task**), with the same times as a scheduled chat (once, daily, weekdays, some
days, every few hours, cron), the same condition, and the same longest run;
an app's task has no "until done". Only an app the member has opened and
allowed is offered: a scheduled run cannot ask them anything.

When a task is due, Spark reads the Portal's list again (an app taken off it
does not run), checks that the member still allows what the app asks for,
and loads the app's entry page in a frame that is never shown, at
1024 × 768, while the member does anything else or Spark waits in the
notification area. The page learns what to do from `spark.ready`, does it,
and ends the run:

```js
const info = await spark.ready;
if (info.scheduled) {               // {task: 'pull-evening', name, due}; due is null for Run now
  try {
    const n = await pullToday();
    await spark.schedule.done(`Pulled ${n} screenshots`); // shown with the run, and told when asked
  } catch (err) {
    await spark.schedule.fail(err.message);              // the run fails with this, and the member is told
  }
}
```

The line is at most 500 characters. A page that has not asked `spark.ready`
within two minutes, or not ended within the longest run, fails or stops. With
no one watching, `openLink`, `copy`, `pickFolder`, `pickFiles`, `save` and
`device.remove` are refused (`-32001`), and so is a browser step that may
send something (Spark has no one to ask); everything else works as in a page
shown, the folders the member gave the app and conversations with an
assistant included. The page is real but hidden, so `document.hidden` may be
true and timers may run slower: wait on promises, not on animation frames,
and wait once for a long time rather than many times for a short one (a
hidden page's chain of short timers may fire once a minute). Set the longest
run above the time the task needs, its report included.

## What an app cannot do

The page runs in a sandboxed frame with no origin of its own, served by
Spark from the loopback address, under a policy that lets it load only its
own files:

- no network: `fetch`, images, frames and forms elsewhere are refused, so
  data leaves only through a connector, the browser or an assistant the
  member allowed. This is the
  browser's policy and is best effort: a page could still leak a little
  through channels a policy does not cover (DNS prefetching, WebRTC);
- nothing of Spark's: not its page, its storage or its methods, and no
  `localStorage` (use `spark.storage`);
- no other app's files or storage;
- no camera, microphone or location.

Write the page so that it works in both themes and in the three languages
(`spark.context.language`), and keep it to the job: Spark draws the bar above
it with the app's name, Back and the app's menu.
