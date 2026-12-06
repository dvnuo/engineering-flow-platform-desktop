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

At most 1000 files and 24 MB in all, with plain relative names.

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

## Publishing

Register the app on the EFP Portal as for any app, from its folder in a
GitHub repository, and deploy it. The Portal sees `"type": "spark"`, packs
the folder, and offers it to Spark; nothing is hosted. Sharing (the owner's
group, named members) is set on the Portal. Members see the app in Spark's
Apps view once they sign in to the Portal; Spark downloads it, checks it
against what the Portal says of it, and keeps it until the Portal stops
listing it.

To try an app before deploying it, use **Open an app from a folder…** at the
foot of the Apps view. The app runs with the same rules and questions; its
files are read from the folder each time, so **Reload** in the app's menu
shows a change.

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
