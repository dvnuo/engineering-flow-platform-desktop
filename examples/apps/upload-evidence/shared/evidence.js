/* evidence.js: the evidence folder as the three evidence apps keep it. It
   holds an Inbox, where new pictures arrive, and a folder per case named by
   its Jira ID and a few words ("DEMO-12 Login"); a file belongs to the case its
   own name holds, else to its folder's. The names part needs no page and is
   tested with node (examples/apps/evidence_test.js); the folder part needs
   Spark. Each app has its own copy, the same in each. */
(function (root) {
  "use strict";

  var INBOX = "Inbox";
  // What Jira, Zephyr and Confluence take as one attachment.
  var LIMIT = 20 * 1024 * 1024;

  // ---- names --------------------------------------------------------------------------

  var ID = /(^|[^A-Za-z0-9])([A-Z][A-Z0-9]+-[1-9][0-9]*)(?![0-9A-Za-z])/g;

  // A day as a number (20261207): what chat apps name pictures by
  // ("IMG-20261207-WA0001.jpg"), not an issue.
  var DAY = /-(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])$/;

  // The Jira IDs a name holds, each once, in the order they come. An
  // underscore parts words, as testers name their folders ("AOS_DEMO-12"),
  // so a project key with one in it is not read.
  function jiraIds(name) {
    var out = [];
    String(name || "").replace(ID, function (_, lead, id) {
      if (!DAY.test(id) && out.indexOf(id) < 0) out.push(id);
      return _;
    });
    return out;
  }

  function stem(name) {
    var dot = String(name).lastIndexOf(".");
    return dot > 0 ? name.slice(0, dot) : String(name);
  }

  function extension(name) {
    var dot = String(name).lastIndexOf(".");
    return dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
  }

  // HEIC is left out: the page cannot show or draw it.
  var PICTURES = ["png", "jpg", "jpeg", "webp", "gif", "bmp"];
  var VIDEOS = ["mp4", "mov", "m4v", "webm", "3gp", "mkv"];

  function kindOf(name) {
    var ext = extension(name);
    if (PICTURES.indexOf(ext) >= 0) return "picture";
    if (VIDEOS.indexOf(ext) >= 0) return "video";
    if (ext === "zip") return "zip";
    return "other";
  }

  // Names compared as people read them: "2" before "10".
  function naturalCompare(a, b) {
    var x = String(a).toLowerCase().match(/(\d+|\D+)/g) || [];
    var y = String(b).toLowerCase().match(/(\d+|\D+)/g) || [];
    for (var i = 0; i < Math.min(x.length, y.length); i++) {
      if (x[i] === y[i]) continue;
      var nx = /^\d/.test(x[i]), ny = /^\d/.test(y[i]);
      if (nx && ny) return Number(x[i]) - Number(y[i]) || x[i].length - y[i].length;
      return x[i] < y[i] ? -1 : 1;
    }
    return x.length - y.length;
  }

  // Compares Jira IDs: project, then number.
  function compareIds(a, b) {
    var pa = a.lastIndexOf("-"), pb = b.lastIndexOf("-");
    var p = a.slice(0, pa).localeCompare(b.slice(0, pb));
    return p || Number(a.slice(pa + 1)) - Number(b.slice(pb + 1));
  }

  // Case folders in the order the cases are run: Jira ID descending, folders without one after.
  function compareFolders(a, b) {
    var ia = jiraIds(a)[0], ib = jiraIds(b)[0];
    if (ia && ib) return compareIds(ib, ia) || naturalCompare(a, b);
    if (ia || ib) return ia ? -1 : 1;
    return naturalCompare(a, b);
  }

  // Files in the order they were taken, oldest first.
  function compareTaken(a, b) {
    return a.modified < b.modified ? -1 : a.modified > b.modified ? 1 : naturalCompare(a.name, b.name);
  }

  // A file or folder name every computer can write: what Windows refuses goes.
  function safeName(name) {
    var out = String(name || "")
      .replace(/[<>:"/\\|?*\u0000-\u001f]/g, " ")
      .replace(/\s+/g, " ")
      .trim()
      .replace(/[. ]+$/, "");
    if (/^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\..*)?$/i.test(out)) out = "_" + out;
    // Cut, then trimmed again: a cut can end on a dot or a space, which Windows refuses.
    return out.slice(0, 120).replace(/[. ]+$/, "");
  }

  // A case folder's name: its ID and summary.
  function caseFolderName(id, summary) {
    return safeName(safeName(id + (summary ? " " + summary : "")).slice(0, 80)) || id;
  }

  // The day in Hong Kong, where every member works: YYYYMMDD.
  function hkDay(date) {
    var t = new Date(date.getTime() + 8 * 3600 * 1000);
    var m = String(t.getUTCMonth() + 1), d = String(t.getUTCDate());
    return t.getUTCFullYear() + (m.length < 2 ? "0" : "") + m + (d.length < 2 ? "0" : "") + d;
  }

  // The time of day in Hong Kong: HH:MM:SS.
  function hkTime(date) {
    var t = new Date(date.getTime() + 8 * 3600 * 1000);
    return [t.getUTCHours(), t.getUTCMinutes(), t.getUTCSeconds()].map(function (n) { return (n < 10 ? "0" : "") + n; }).join(":");
  }

  // Names for files put somewhere together: none twice, none over a name
  // already there (taken), compared without case as Windows does.
  function uniqueNames(names, taken) {
    var used = {};
    (taken || []).forEach(function (n) { used[String(n).toLowerCase()] = true; });
    return names.map(function (name) {
      var candidate = name, i = 2;
      while (used[candidate.toLowerCase()]) {
        var ext = extension(name);
        candidate = stem(name) + " (" + i++ + ")" + (ext ? "." + ext : "");
      }
      used[candidate.toLowerCase()] = true;
      return candidate;
    });
  }

  // ---- the folder, through Spark ---------------------------------------------------------

  function rel(dir, name) { return dir ? dir + "/" + name : name; }

  // A file's path on this computer, for a connector's tool to read.
  function abs(folder, dir, name) {
    var sep = folder.path.indexOf("\\") >= 0 ? "\\" : "/";
    var parts = [folder.path.replace(/[\\/]+$/, "")];
    if (dir) parts.push(dir.split("/").join(sep));
    parts.push(name);
    return parts.join(sep);
  }

  // The evidence folder the app was given before, or null.
  async function find(id) {
    if (!id) return null;
    var folders = await spark.files.folders();
    return folders.filter(function (f) { return f.id === id; })[0] || null;
  }

  // Asks the member for the evidence folder, and makes its Inbox.
  async function pick(title) {
    var folder = await spark.files.pickFolder(title);
    if (folder) await spark.files.mkdir(folder.id, INBOX);
    return folder;
  }

  async function list(folder, dir) {
    return (await spark.files.list(folder.id, dir)).entries;
  }

  // The pictures, recordings and zips of a folder, oldest first (those whose
  // name starts with a dot left out); none when it is not there.
  async function media(folder, dir) {
    var entries = await list(folder, dir).catch(function () { return []; });
    return entries.filter(function (e) { return !e.dir && e.name[0] !== "." && kindOf(e.name) !== "other"; })
      .map(function (e) { return { dir: dir, name: e.name, size: e.size, modified: e.modified, kind: kindOf(e.name) }; })
      .sort(compareTaken);
  }

  // The case folders, in the order the cases are run (the Inbox and
  // folders whose name starts with a dot left out): their names, or with
  // counted, [{name, count}] with how many files each holds.
  async function caseFolders(folder, counted) {
    var names = (await list(folder, "")).filter(function (e) { return e.dir && e.name !== INBOX && e.name[0] !== "."; })
      .map(function (e) { return e.name; })
      .sort(compareFolders);
    if (!counted) return names;
    var out = [];
    for (var i = 0; i < names.length; i++) out.push({ name: names[i], count: (await media(folder, names[i])).length });
    return out;
  }

  // The folder of a case: the first whose name holds its ID.
  function folderOf(names, id) {
    return names.filter(function (n) { return jiraIds(n).indexOf(id) >= 0; })[0] || "";
  }

  var urls = {};

  function urlKey(folder, dir, file) { return folder.id + "|" + rel(dir, file.name) + "|" + file.size + "|" + file.modified; }

  // An address the page can show a file at, the same while the file is.
  async function url(folder, dir, file) {
    var key = urlKey(folder, dir, file);
    if (!urls[key]) urls[key] = await spark.files.url(folder.id, rel(dir, file.name));
    return urls[key];
  }

  // The address when it was asked for before, else "": a page drawn again shows it at once.
  function knownUrl(folder, dir, file) { return urls[urlKey(folder, dir, file)] || ""; }

  // An img or video element (a box for a zip) that shows the file when its address comes.
  function thumb(folder, dir, file) {
    if (file.kind === "zip") {
      var box = document.createElement("div");
      box.className = "thumb";
      box.textContent = "ZIP";
      return box;
    }
    var el = document.createElement(file.kind === "video" ? "video" : "img");
    el.className = "thumb";
    if (file.kind === "video") {
      el.muted = true;
      el.preload = "metadata";
    } else {
      el.alt = "";
      el.loading = "lazy";
      el.draggable = false;
    }
    var known = knownUrl(folder, dir, file);
    if (known) el.src = known;
    else url(folder, dir, file).then(function (u) { el.src = u; }).catch(function () {});
    return el;
  }

  var api = {
    INBOX: INBOX, LIMIT: LIMIT,
    jiraIds: jiraIds, stem: stem, extension: extension, kindOf: kindOf, naturalCompare: naturalCompare,
    compareIds: compareIds, compareFolders: compareFolders, compareTaken: compareTaken, safeName: safeName,
    caseFolderName: caseFolderName, hkDay: hkDay, hkTime: hkTime, uniqueNames: uniqueNames,
    rel: rel, abs: abs, find: find, pick: pick, list: list, media: media, caseFolders: caseFolders, folderOf: folderOf,
    url: url, thumb: thumb,
  };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.Evidence = api;
})(this);
