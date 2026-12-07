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

- `type` is `spark`.
- `entry` is the first page, `index.html` when left out.
- `permissions` lists what the app asks for; see below. Storage, links and
  copying need none.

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
dark, buttons, inputs, cards); it is optional. `examples/apps/hello` is a
whole app that uses each part of the SDK.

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
- `efp app click 3`, `efp app type 2 "2.4.0" --enter`, `efp app press Escape`,
  `efp app scroll down` use it; a CSS selector works in place of a number.
  Each prints what the page logged meanwhile, so an error a click causes
  shows at once.
- `efp app wait "Saved"` or `efp app wait --selector ".result"` waits for the
  page to show something (`--gone`: until it is gone).
- `efp app shot` takes a picture of the app as it is on the member's screen
  and saves it in `/workspace/.spark/shots/`; read the file to look at it.
  It works while the member has the conversation in front of them, and not
  yet on a Mac.

The app loads again before a command when its files changed, so a command
always sees what you wrote last. A good round: change the files, `efp app
page`, use the part you changed, `efp app logs`, and `efp app shot` when the
look matters. Fix what you find before you tell the member it is ready.

While you drive the app, Spark holds back its calls to the member's files and
connectors (they fail with "held back") unless the member allows them in the
panel: use sample data in the app while you build it, or ask the member to
try that part themselves. Calls that need the member's own click (opening a
link, picking a folder or a file, saving, copying) are refused while you
drive it.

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
| `connector:jira` (also `confluence`, `jenkins`, `nexus`, `heet`, `splunk`) | Jira, as you: read and change things there | `spark.connector.run` of that connector's tool, with the member's own settings |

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
const info = await spark.ready;   // {app: {id, name, owner, version}, permissions, context}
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

**UI**:

```js
await spark.ui.openLink('https://jira.example.com/browse/DEMO-1'); // Spark asks the member first
await spark.ui.copy(text);
```

A click on an `http(s)` link in the page goes through `openLink` by itself.

`openLink`, `copy`, `pickFolder`, `pickFiles` and `save` put something in
front of the member or into their clipboard, so Spark takes them only while
the member is working in the app: its page is shown, it has the focus, and
Spark is asking nothing else. Call them from a click or a key, not from a
timer or as the page loads; otherwise they are refused (`-32001`).

The app stays open while the member looks at another view of Spark, and is
as they left it when they come back.

## What an app cannot do

The page runs in a sandboxed frame with no origin of its own, served by
Spark from the loopback address, under a policy that lets it load only its
own files:

- no network: `fetch`, images, frames and forms elsewhere are refused, so
  data leaves only through a connector the member allowed. This is the
  browser's policy and is best effort: a page could still leak a little
  through channels a policy does not cover (DNS prefetching, WebRTC);
- nothing of Spark's: not its page, its storage or its methods, and no
  `localStorage` (use `spark.storage`);
- no other app's files or storage;
- no camera, microphone or location.

Write the page so that it works in both themes and in the three languages
(`spark.context.language`), and keep it to the job: Spark draws the bar above
it with the app's name, Back and the app's menu.
