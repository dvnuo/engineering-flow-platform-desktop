/* app.js: the test evidence app. Evidence: a phone's screenshots and the
   pictures imported into the Inbox, sorted into case folders, stitched,
   zipped and compressed. Cases: the files whose names hold a Jira ID,
   reviewed by the model if the member wants, uploaded to a Zephyr test cycle
   or a Confluence table, with each case's status. */
(function () {
  "use strict";
  var L = window.EvidenceLogic, M = window.EvidenceMedia, T = window.EvidenceText;
  var INBOX = "Inbox";
  var LIMIT = 20 * 1024 * 1024;
  var MODEL_BYTES = 2800 * 1024;

  var state = {
    lang: "en",
    settings: {
      rootId: "", perRow: 15, format: "png", rule: "{folder}_{nn}", target: "zephyr", attachIssue: false, review: true,
      zephyr: { project: "", versionId: "", cycleId: "" }, confluence: { url: "" }, pages: {},
    },
    root: null,
    tab: "evidence",
    folders: [],
    current: INBOX,
    files: [],
    signature: "",
    selected: [],
    urls: {},
    phones: [],
    serial: "",
    autoPull: false,
    pulled: {},
    busy: false,
    message: "",
    zephyr: { versions: [], cycles: [], executions: [] },
    confluence: null,
    cases: [],
    several: [],
  };

  function t(key, vars) { return T.t(state.lang, key, vars); }
  var $ = function (id) { return document.getElementById(id); };

  // ---- small DOM helpers -------------------------------------------------------------

  function h(tag, attrs, children) {
    var el = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      var v = attrs[k];
      if (v === undefined || v === null || v === false) return;
      if (k === "text") el.textContent = v;
      else if (k === "class") el.className = v;
      else if (k.slice(0, 2) === "on") el.addEventListener(k.slice(2), v);
      else if (k === "value") el.value = v;
      else if (k === "checked") el.checked = Boolean(v);
      else el.setAttribute(k, v === true ? "" : v);
    });
    (children || []).forEach(function (c) {
      if (c === null || c === undefined || c === false) return;
      el.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
    });
    return el;
  }

  function fill(el, children) {
    el.textContent = "";
    children.forEach(function (c) { if (c) el.appendChild(c); });
  }

  function option(value, text, selected) {
    var o = h("option", { value: value, text: text });
    if (selected) o.selected = true;
    return o;
  }

  function say(text, bad) {
    state.message = text || "";
    var el = $("message");
    el.textContent = state.message;
    el.className = bad ? "message bad" : "message";
  }

  function sizeText(n) {
    if (n >= 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + " MB";
    return Math.max(1, Math.round(n / 1024)) + " KB";
  }

  // A question in the page: a sandboxed frame may not open the browser's own.
  function ask(text, options) {
    options = options || {};
    return new Promise(function (resolve) {
      var input = options.input !== undefined ? h("input", { type: "text", value: options.input, class: "wide" }) : null;
      var box = h("div", { class: "modal", role: "dialog" }, [
        h("div", { class: "card stack modal-body" }, [
          h("p", { class: "pre", text: text }),
          input,
          h("div", { class: "row end" }, [
            h("button", { text: options.no || t("cancel"), onclick: function () { done(null); } }),
            h("button", { class: "primary", text: options.yes || t("ok"), onclick: function () { done(input ? input.value : true); } }),
          ]),
        ]),
      ]);
      function done(value) {
        document.body.removeChild(box);
        resolve(value);
      }
      document.body.appendChild(box);
      if (input) {
        input.focus();
        input.select();
        input.addEventListener("keydown", function (e) { if (e.key === "Enter") done(input.value); });
      }
    });
  }

  // One step at a time: a second click while one runs is told to wait.
  async function step(fn) {
    if (state.busy) {
      say(t("busy"));
      return;
    }
    state.busy = true;
    document.body.classList.add("busy");
    // An error is about the click before; this one starts afresh.
    if ($("message").classList.contains("bad")) say("");
    try {
      await fn();
    } catch (err) {
      say(t("failed", { error: err && err.message ? err.message : String(err) }), true);
    } finally {
      state.busy = false;
      document.body.classList.remove("busy");
    }
  }

  async function save() {
    await spark.storage.set("settings", state.settings);
  }

  // What was copied from each phone, kept between openings: a picture moved
  // out of the Inbox is not copied again.
  async function savePulled() {
    await spark.storage.set("pulled", state.pulled);
  }

  // ---- the evidence folder -----------------------------------------------------------

  function abs(dir, name) {
    var sep = state.root.path.indexOf("\\") >= 0 ? "\\" : "/";
    var parts = [state.root.path.replace(/[\\/]+$/, "")];
    if (dir) parts.push(dir.split("/").join(sep));
    parts.push(name);
    return parts.join(sep);
  }

  function rel(dir, name) { return dir ? dir + "/" + name : name; }

  async function findRoot() {
    if (!state.settings.rootId) return null;
    var folders = await spark.files.folders();
    return folders.filter(function (f) { return f.id === state.settings.rootId; })[0] || null;
  }

  async function pickRoot() {
    var folder = await spark.files.pickFolder(t("pickRoot"));
    if (!folder) return;
    state.root = folder;
    state.settings.rootId = folder.id;
    await spark.files.mkdir(folder.id, INBOX);
    await save();
    state.current = INBOX;
    state.selected = [];
    await refreshFolders();
    await refreshFiles(true);
    renderAll();
  }

  async function list(dir) {
    var r = await spark.files.list(state.root.id, dir);
    return r.entries;
  }

  async function refreshFolders() {
    var entries = await list("");
    state.folders = entries.filter(function (e) { return e.dir && e.name !== INBOX && e.name[0] !== "."; })
      .map(function (e) { return e.name; })
      .sort(L.compareFolders);
    if (state.current !== INBOX && state.folders.indexOf(state.current) < 0) state.current = INBOX;
  }

  async function refreshFiles(force) {
    if (!state.root) return false;
    var dir = state.current;
    var entries;
    try {
      entries = await list(dir);
    } catch (err) {
      if (dir === INBOX) await spark.files.mkdir(state.root.id, INBOX);
      entries = [];
    }
    // Another folder was opened meanwhile: this listing is not of it.
    if (state.current !== dir) return false;
    var files = entries.filter(function (e) { return !e.dir && L.kindOf(e.name) !== "other"; })
      .map(function (e) { return { name: e.name, size: e.size, modified: e.modified, kind: L.kindOf(e.name) }; })
      .sort(function (a, b) { return a.modified < b.modified ? -1 : a.modified > b.modified ? 1 : L.naturalCompare(a.name, b.name); });
    var signature = state.current + "|" + files.map(function (f) { return f.name + ":" + f.size + ":" + f.modified; }).join("|");
    if (!force && signature === state.signature) return false;
    state.signature = signature;
    state.files = files;
    var names = files.map(function (f) { return f.name; });
    state.selected = state.selected.filter(function (n) { return names.indexOf(n) >= 0; });
    return true;
  }

  async function urlOf(dir, file) {
    var key = rel(dir, file.name) + "|" + file.size + "|" + file.modified;
    if (!state.urls[key]) state.urls[key] = await spark.files.url(state.root.id, rel(dir, file.name));
    return state.urls[key];
  }

  // ---- the phone -----------------------------------------------------------------------

  function phone() {
    return state.phones.filter(function (p) { return p.serial === state.serial; })[0] || null;
  }

  async function refreshPhones() {
    try {
      state.phones = await spark.device.phones();
    } catch (err) {
      state.phones = [];
      if (err.code === -32002) {
        say(t("noADB"), true);
        return;
      }
      throw err;
    }
    if (!phone()) state.serial = state.phones.length ? state.phones[0].serial : "";
  }

  function usable() {
    var p = phone();
    return p && p.state === "device" ? p : null;
  }

  async function pullNew(quiet) {
    var p = usable();
    if (!p || !state.root) return 0;
    var media = await spark.device.media(p.serial);
    var fresh = media.filter(function (m) { return !state.pulled[p.serial + "|" + m.path + "|" + m.size]; });
    if (!fresh.length) {
      if (!quiet) say(t("pulledNone"));
      return 0;
    }
    var got = await spark.device.pull(p.serial, fresh.map(function (m) { return m.path; }), state.root.id, INBOX);
    fresh.forEach(function (m) { state.pulled[p.serial + "|" + m.path + "|" + m.size] = true; });
    await savePulled();
    var copied = got.filter(function (g) { return !g.skipped; }).length;
    if (copied || !quiet) say(t("pulled", { n: copied }));
    return copied;
  }

  async function clearPhone() {
    var p = usable();
    if (!p) return;
    var media = await spark.device.media(p.serial);
    if (!media.length) {
      say(t("clearPhoneNone"));
      return;
    }
    if (!(await ask(t("clearPhoneAsk", { n: media.length, model: p.model }), { yes: t("clearPhone") }))) return;
    var removed = await spark.device.remove(p.serial, media.map(function (m) { return m.path; }));
    Object.keys(state.pulled).forEach(function (k) { if (k.indexOf(p.serial + "|") === 0) delete state.pulled[k]; });
    await savePulled();
    say(t("cleared", { n: removed }));
  }

  async function screenshot() {
    var p = usable();
    if (!p) return;
    var now = new Date();
    var stamp = L.hkDay(now) + "-" + String(now.getTime()).slice(-6);
    var r = await spark.device.screenshot(p.serial, state.root.id, INBOX + "/Screenshot_" + stamp + ".png");
    say(t("pulled", { n: 1 }) + " " + r.name);
  }

  // ---- what is done with the selected files ---------------------------------------------

  function selectedFiles() {
    return state.selected.map(function (n) {
      return state.files.filter(function (f) { return f.name === n; })[0];
    }).filter(Boolean);
  }

  function folderId() {
    var ids = L.jiraIds(state.current);
    return ids.length === 1 ? ids[0] : "";
  }

  async function moveSelected(to) {
    var files = selectedFiles();
    if (!files.length || to === state.current) return;
    var there = (await list(to === INBOX ? INBOX : to).catch(function () { return []; })).map(function (e) { return e.name; });
    var names = L.uniqueNames(files.map(function (f) { return f.name; }), there);
    for (var i = 0; i < files.length; i++) {
      await spark.files.move(state.root.id, rel(state.current, files[i].name), rel(to, names[i]));
    }
    state.selected = [];
    say(t("moved", { n: files.length }));
  }

  async function newCaseFolder() {
    var name = await ask(t("newCaseAsk"), { input: "", yes: t("newCase") });
    name = L.safeName(name || "");
    if (!name) return null;
    await spark.files.mkdir(state.root.id, name);
    await refreshFolders();
    return name;
  }

  async function renameOne() {
    var files = selectedFiles();
    if (files.length !== 1) return;
    var f = files[0];
    var name = await ask(t("renameAsk"), { input: f.name, yes: t("rename") });
    name = L.safeName(name || "");
    if (!name || name === f.name) return;
    if (L.extension(name) !== L.extension(f.name) && L.extension(f.name)) name += "." + L.extension(f.name);
    await spark.files.move(state.root.id, rel(state.current, f.name), rel(state.current, name));
    state.selected = [name];
  }

  function outputName(ext) {
    var base = state.current === INBOX ? (selectedFiles()[0] ? L.stem(selectedFiles()[0].name) + "-all" : "evidence") : state.current;
    return L.safeName(base) + "." + ext;
  }

  async function freeName(name) {
    var there = (await list(state.current)).map(function (e) { return e.name; });
    return L.uniqueNames([name], there)[0];
  }

  async function stitchSelected() {
    var pictures = selectedFiles().filter(function (f) { return f.kind === "picture"; });
    if (!pictures.length) {
      say(t("needPictures"), true);
      return;
    }
    var ext = state.settings.format === "jpeg" ? "jpg" : "png";
    var name = await ask(t("stitchName"), { input: outputName(ext), yes: t("stitch") });
    name = L.safeName(name || "");
    if (!name) return;
    if (L.extension(name) !== ext) name = L.stem(name) + "." + ext;
    name = await freeName(name);
    say(t("working"));
    var urls = [];
    for (var i = 0; i < pictures.length; i++) urls.push(await urlOf(state.current, pictures[i]));
    var out = await M.stitch(urls, state.settings.perRow, state.settings.format);
    if (out.blob.size > LIMIT) throw new Error(t("tooBig", { name: name }));
    await spark.files.writeBase64(state.root.id, rel(state.current, name), await M.blobToBase64(out.blob));
    state.selected = [name];
    say(out.scale < 1 ? t("stitchedSmaller", { name: name, w: out.width, h: out.height, p: Math.round(out.scale * 100) })
      : t("stitched", { name: name, w: out.width, h: out.height }));
  }

  async function zipSelected() {
    var files = selectedFiles();
    if (!files.length) return;
    var total = files.reduce(function (a, f) { return a + f.size; }, 0);
    if (total > LIMIT) {
      say(t("zipTooBig"), true);
      return;
    }
    var name = await ask(t("stitchName"), { input: outputName("zip"), yes: t("zipIt") });
    name = L.safeName(name || "");
    if (!name) return;
    if (L.extension(name) !== "zip") name += ".zip";
    name = await freeName(name);
    var entries = [];
    for (var i = 0; i < files.length; i++) {
      var data = await spark.files.readBase64(state.root.id, rel(state.current, files[i].name));
      entries.push({ name: files[i].name, data: Uint8Array.from(atob(data), function (c) { return c.charCodeAt(0); }), modified: files[i].modified });
    }
    var bytes = L.zip(entries);
    await spark.files.writeBase64(state.root.id, rel(state.current, name), await M.bytesToBase64(bytes));
    state.selected = [name];
    say(t("zipped", { name: name }));
  }

  async function compressSelected() {
    var files = selectedFiles().filter(function (f) { return f.kind === "video"; });
    if (files.length !== 1) {
      say(t("needVideo"), true);
      return;
    }
    var f = files[0];
    if (f.size <= LIMIT) {
      say(t("compressSmall", { name: f.name }));
      return;
    }
    var name = await freeName(L.stem(f.name) + " (compressed).mp4");
    var url = await urlOf(state.current, f);
    var bytes;
    try {
      bytes = await M.compressVideo(url, LIMIT - 512 * 1024, function (p) {
        say(t("compressing", { name: f.name, p: Math.round(p * 100) }));
      });
    } catch (err) {
      throw new Error(t("compressFailed", { error: err && err.message ? err.message : String(err) }));
    }
    await spark.files.writeBase64(state.root.id, rel(state.current, name), await M.bytesToBase64(bytes));
    state.selected = [name];
    say(t("compressed", { name: name, size: sizeText(bytes.length) }));
  }

  async function saveCopy() {
    var files = selectedFiles();
    if (files.length !== 1) return;
    if (files[0].size > LIMIT) throw new Error(t("tooBig", { name: files[0].name }));
    var data = await spark.files.readBase64(state.root.id, rel(state.current, files[0].name));
    var r = await spark.files.save(files[0].name, data, { as: "base64" });
    if (r && r.saved) say(t("saved"));
  }

  // ---- connectors ------------------------------------------------------------------------

  // A connector's tool, its JSON envelope read: the data, or an Error with its code.
  async function tool(connector, args) {
    var r = await spark.connector.run(connector, args.concat(["--json"]));
    var env = null;
    try { env = JSON.parse(r.out); } catch (e) { env = null; }
    if (!env || typeof env !== "object") {
      throw new Error(String(r.err || r.out || "no answer").trim().split("\n")[0] || "no answer");
    }
    if (!env.ok) {
      var e = env.error || {};
      var err = new Error(String(e.message || e.code || "failed") + (e.hint ? " " + e.hint : ""));
      err.code = e.code;
      err.status = e.status;
      throw err;
    }
    return env.data;
  }

  function versionsOf(data) {
    var list = Array.isArray(data) ? data : (data && (data.values || data.versions)) || [];
    return list.filter(function (v) { return v && !v.archived; })
      .map(function (v) { return { id: String(v.id), name: String(v.name || v.id), released: Boolean(v.released) }; })
      .sort(function (a, b) { return a.released - b.released || L.naturalCompare(b.name, a.name); });
  }

  function cyclesOf(data) {
    if (Array.isArray(data)) data = data.reduce(function (all, item) { return Object.assign(all, item); }, {});
    return Object.keys(data || {}).filter(function (k) {
      return data[k] && typeof data[k] === "object" && !Array.isArray(data[k]) && data[k].name;
    }).map(function (k) {
      return { id: k, name: String(data[k].name), projectId: data[k].projectId !== undefined ? String(data[k].projectId) : "" };
    }).sort(function (a, b) { return L.naturalCompare(a.name, b.name); });
  }

  function executionsOf(data) {
    var list = data && data.executions;
    if (list && !Array.isArray(list)) list = Object.keys(list).map(function (k) { return list[k]; });
    return (list || []).filter(function (e) { return e && e.issueKey; }).map(function (e) {
      return { id: String(e.id), key: String(e.issueKey), summary: String(e.summary || e.issueSummary || "") };
    }).sort(function (a, b) { return L.compareIds(b.key, a.key); });
  }

  function stepsOf(data) {
    if (Array.isArray(data)) return data;
    return (data && (data.stepBeanCollection || data.steps || data.testSteps)) || [];
  }

  async function loadVersions() {
    var z = state.settings.zephyr;
    z.project = ($("project").value || "").trim().toUpperCase();
    if (!z.project) return;
    await save();
    state.zephyr.versions = versionsOf(await tool("jira", ["project", "versions", z.project]));
    if (!z.versionId || !state.zephyr.versions.some(function (v) { return v.id === z.versionId; })) {
      z.versionId = state.zephyr.versions.length ? state.zephyr.versions[0].id : "-1";
    }
    await loadCycles();
  }

  async function loadCycles() {
    var z = state.settings.zephyr;
    // The cases loaded were the old version's: an upload must not reach them.
    state.zephyr.executions = [];
    state.zephyr.cycles = cyclesOf(await tool("jira", ["zephyr", "cycle", "list", "--project", z.project, "--version-id", z.versionId || "-1"]));
    if (!state.zephyr.cycles.some(function (c) { return c.id === z.cycleId; })) {
      // A planned cycle before the Ad hoc one (-1), which every version has.
      var planned = state.zephyr.cycles.filter(function (c) { return c.id !== "-1"; });
      z.cycleId = (planned[0] || state.zephyr.cycles[0] || { id: "" }).id;
    }
    await save();
  }

  async function loadExecutions() {
    var z = state.settings.zephyr;
    var cycle = state.zephyr.cycles.filter(function (c) { return c.id === z.cycleId; })[0];
    if (!cycle) return;
    var projectId = cycle.projectId;
    if (!projectId) {
      var resolved = await tool("jira", ["zephyr", "cycle", "resolve", "--name", cycle.name, "--project", z.project, "--version-id", z.versionId || "-1"]);
      projectId = String(resolved.project_id);
    }
    state.zephyr.projectId = projectId;
    state.zephyr.executions = executionsOf(await tool("jira", ["zephyr", "execution", "list", "--cycle-id", cycle.id, "--project-id", projectId, "--version-id", z.versionId || "-1"]));
    say(t("executions", { n: state.zephyr.executions.length }));
  }

  // The cases of the target: the cycle's executions, or the IDs in the page table's ID column.
  function targetCases() {
    if (state.settings.target === "zephyr") return state.zephyr.executions;
    var page = state.confluence, s = pageSettings();
    var table = page && s && page.tables[s.table];
    if (!table) return [];
    var seen = {};
    return table.rows.slice(1).map(function (row) {
      var cell = row.cells[s.idCol];
      return cell ? L.jiraIds(cell.text)[0] : null;
    }).filter(function (id) {
      if (!id || seen[id]) return false;
      seen[id] = true;
      return true;
    }).map(function (id) { return { key: id, summary: summaryOf(id) || "" }; });
  }

  async function makeCaseFolders() {
    var made = 0;
    var have = state.folders.map(function (f) { return L.jiraIds(f)[0]; });
    var cases = targetCases();
    for (var i = 0; i < cases.length; i++) {
      var e = cases[i];
      if (have.indexOf(e.key) >= 0) continue;
      await spark.files.mkdir(state.root.id, L.caseFolderName(e.key, e.summary));
      made++;
    }
    await refreshFolders();
    say(t("madeFolders", { n: made }));
  }

  // The page as its file holds it: {id, title, version, xml, tables}.
  async function readPage(ref) {
    await spark.files.mkdir("app", "confluence");
    var args = ["page", "body-storage", "--output", "confluence/page.xml"];
    args = /^\d+$/.test(ref) ? args.concat(["--id", ref]) : args.concat(["--url", ref]);
    var meta;
    try {
      meta = await tool("confluence", args);
    } catch (err) {
      if (/unknown flag: --output/.test(err.message)) throw new Error(t("toolTooOld"));
      throw err;
    }
    var xml = await spark.files.readText("app", "confluence/page.xml");
    return { id: String(meta.id), title: String(meta.title || ""), version: Number(meta.version) || 0, xml: xml, tables: L.tables(xml) };
  }

  function pageSettings() {
    var page = state.confluence;
    if (!page) return null;
    var all = state.settings.pages;
    if (!all[page.id]) all[page.id] = { table: 0, idCol: 0, statusCol: -1, evidenceCol: -1, words: { pass: "PASS", fail: "FAIL", blocked: "BLOCKED" } };
    return all[page.id];
  }

  async function loadPage(ref) {
    ref = String(ref || "").trim();
    if (!ref) return;
    state.settings.confluence.url = ref;
    state.confluence = await readPage(ref);
    var s = pageSettings();
    if (s.table >= state.confluence.tables.length) s.table = 0;
    // A column whose header says so is taken the first time.
    var table = state.confluence.tables[s.table];
    if (table && s.statusCol < 0 && s.evidenceCol < 0 && table.rows[0]) {
      table.rows[0].cells.forEach(function (c, i) {
        var text = c.text.toLowerCase();
        if (/\b(id|key|case|ticket)\b|编号|編號|用例/.test(text) && s.idCol === 0) s.idCol = i;
        if (/status|result|状态|狀態|结果|結果/.test(text) && s.statusCol < 0) s.statusCol = i;
        if (/evidence|attachment|screenshot|证据|證據|截图|截圖/.test(text) && s.evidenceCol < 0) s.evidenceCol = i;
      });
    }
    await save();
    say(t("pageRead", { title: state.confluence.title, n: state.confluence.tables.length }));
  }

  // ---- cases -----------------------------------------------------------------------------

  async function scanCases() {
    var found = {}, several = [];
    var dirs = [""].concat([INBOX], state.folders);
    for (var i = 0; i < dirs.length; i++) {
      var entries = await list(dirs[i]).catch(function () { return []; });
      // A file in a case folder belongs to the folder's case unless its own name says otherwise.
      var folderIds = dirs[i] && dirs[i] !== INBOX ? L.jiraIds(dirs[i]) : [];
      entries.forEach(function (e) {
        if (e.dir || L.kindOf(e.name) === "other") return;
        var ids = L.jiraIds(L.stem(e.name));
        if (!ids.length && folderIds.length === 1) ids = folderIds;
        if (ids.length > 1) several.push(rel(dirs[i], e.name));
        if (ids.length !== 1) return;
        var id = ids[0];
        if (!found[id]) found[id] = [];
        found[id].push({ dir: dirs[i], name: e.name, size: e.size, modified: e.modified, kind: L.kindOf(e.name), checked: true });
      });
    }
    var old = {};
    state.cases.forEach(function (c) { old[c.id] = c; });
    state.cases = Object.keys(found).sort(function (a, b) { return L.compareIds(b, a); }).map(function (id) {
      var before = old[id] || {};
      var files = found[id].sort(function (a, b) { return L.naturalCompare(a.name, b.name); });
      files.forEach(function (f) {
        var was = (before.files || []).filter(function (g) { return g.dir === f.dir && g.name === f.name; })[0];
        if (was) f.checked = was.checked;
      });
      return {
        id: id, files: files, include: before.include !== undefined ? before.include : true,
        status: before.status || "pass", defect: before.defect || "", checks: before.checks || "",
        review: before.review || null, done: before.done || "", problem: before.problem || "",
      };
    });
    state.several = several;
  }

  function summaryOf(id) {
    if (state.settings.target === "zephyr") {
      var e = state.zephyr.executions.filter(function (x) { return x.key === id; })[0];
      return e ? e.summary : null;
    }
    var page = state.confluence, s = pageSettings();
    if (!page || !s || !page.tables[s.table]) return null;
    var rows = L.rowsFor(page.tables[s.table], s.idCol, id);
    if (!rows.length) return null;
    var row = page.tables[s.table].rows[rows[0]];
    return row.cells.filter(function (c, i) { return i !== s.idCol && i !== s.statusCol && i !== s.evidenceCol; })
      .map(function (c) { return c.text; }).join(" · ").slice(0, 160);
  }

  // The check points of a case: its test steps (Zephyr), or the other cells of its row (Confluence).
  async function loadChecks(c) {
    if (state.settings.target === "zephyr") {
      c.checks = L.checkPoints(stepsOf(await tool("jira", ["zephyr", "teststep", "list", "--issue", c.id]))).join("\n");
      return;
    }
    var page = state.confluence, s = pageSettings();
    if (!page) throw new Error(t("needTarget"));
    var table = page.tables[s.table];
    var rows = L.rowsFor(table, s.idCol, c.id);
    if (!rows.length) return;
    var header = table.rows[0].cells;
    c.checks = table.rows[rows[0]].cells.map(function (cell, i) {
      if (i === s.idCol || i === s.statusCol || i === s.evidenceCol || !cell.text) return "";
      return (header[i] ? header[i].text + ": " : "") + cell.text;
    }).filter(Boolean).join("\n");
  }

  // The pictures the model looks at: the screenshots in the case's own
  // folder when it has some, else the checked pictures.
  async function reviewPictures(c) {
    var folder = state.folders.filter(function (f) { return L.jiraIds(f)[0] === c.id; })[0];
    if (folder) {
      var raw = (await list(folder)).filter(function (e) {
        return !e.dir && L.kindOf(e.name) === "picture" && L.jiraIds(L.stem(e.name)).length === 0;
      }).sort(function (a, b) { return a.modified < b.modified ? -1 : a.modified > b.modified ? 1 : 0; });
      if (raw.length) return raw.map(function (e) { return { dir: folder, name: e.name, size: e.size, modified: e.modified }; });
    }
    return c.files.filter(function (f) { return f.checked && f.kind === "picture"; });
  }

  async function review(c) {
    var checks = c.checks.split("\n").map(function (s) { return s.trim(); }).filter(Boolean);
    if (!checks.length) throw new Error(t("reviewNoChecks"));
    var pictures = await reviewPictures(c);
    if (!pictures.length) throw new Error(t("reviewNoPictures"));
    c.problem = "";
    c.done = t("reviewing");
    renderCases();
    var urls = [];
    for (var i = 0; i < pictures.length; i++) urls.push(await urlOf(pictures[i].dir, pictures[i]));
    var sheet = await M.reviewSheet(urls, MODEL_BYTES);
    await spark.files.writeBase64("app", "review/" + c.id + ".jpg", sheet.base64);
    var r = await spark.model.ask(L.reviewPrompt(c.id, checks, sheet.count), { folder: "app", path: "review/" + c.id + ".jpg" });
    c.review = L.readReview(r.answer);
    c.review.ok = L.reviewPassed(c.review, checks.length);
    c.review.key = L.reviewKey(checks, pictures);
    c.done = "";
    return c.review;
  }

  // Whether the case's review still stands: it passed, on the pictures and check points it has now.
  async function reviewStands(c) {
    if (!c.review || !c.review.ok) return false;
    var checks = c.checks.split("\n").map(function (s) { return s.trim(); }).filter(Boolean);
    return c.review.key === L.reviewKey(checks, await reviewPictures(c));
  }

  function executionFor(id) {
    return state.zephyr.executions.filter(function (e) { return e.key === id; })[0] || null;
  }

  function statusName(status) {
    return status === "fail" ? "FAIL" : status === "blocked" ? "BLOCKED" : "PASS";
  }

  async function uploadZephyr(c, files) {
    var exec = executionFor(c.id);
    if (!exec) {
      var cycleId = state.settings.zephyr.cycleId;
      if (!cycleId) throw new Error(t("needTarget"));
      var r = await tool("jira", ["zephyr", "execution", "resolve", "--cycle-id", cycleId, "--issue", c.id]);
      exec = { id: String(r.execution_id), key: c.id };
    }
    for (var i = 0; i < files.length; i++) {
      await tool("jira", ["zephyr", "attachment", "upload", "--entity-type", "execution", "--entity-id", exec.id, "--file", abs(files[i].dir, files[i].name)]);
    }
    var defects = L.jiraIds(c.defect || "");
    if (c.status !== "pass" && defects.length) {
      // The status and its defects in one change, as Zephyr's own page makes it.
      var dry = await spark.connector.run("jira", ["zephyr", "execution", "update-status", exec.id, "--status", statusName(c.status), "--dry-run", "--json"]);
      var mapped = JSON.parse(dry.out);
      if (!mapped.ok) throw new Error(mapped.error && mapped.error.message);
      var body = { status: String(mapped.data.status.id), defectList: defects, updateDefectList: "true" };
      await spark.files.writeText("app", "zephyr/execute-" + exec.id + ".json", JSON.stringify(body));
      await tool("jira", ["zephyr", "api", "put", "execution/" + exec.id + "/execute", "--body-file", "zephyr/execute-" + exec.id + ".json"]);
    } else {
      await tool("jira", ["zephyr", "execution", "update-status", exec.id, "--status", statusName(c.status)]);
    }
    if (state.settings.attachIssue) {
      for (var j = 0; j < files.length; j++) {
        var f = files[j];
        if (f.size > LIMIT) continue;
        // The issue's attachment takes the name as it is given: a copy in
        // the app's own folder is named by its name alone.
        await spark.files.writeBase64("app", f.name, await spark.files.readBase64(state.root.id, rel(f.dir, f.name)));
        try {
          await tool("jira", ["issue", "attachment", "upload", c.id, f.name]);
        } finally {
          await spark.files.writeText("app", f.name, "");
        }
      }
    }
  }

  async function uploadConfluenceFiles(files) {
    var page = state.confluence;
    for (var i = 0; i < files.length; i++) {
      var f = files[i];
      var there = await tool("confluence", ["api", "get", "content/" + page.id + "/child/attachment", "--query", "filename=" + f.name]);
      var match = ((there && there.results) || []).filter(function (a) { return a.title === f.name; })[0];
      if (match) {
        await tool("confluence", ["page", "attachment", "update", "--page-id", page.id, "--attachment-id", String(match.id), "--file", abs(f.dir, f.name)]);
      } else {
        await tool("confluence", ["page", "attachment", "upload", "--page-id", page.id, "--file", abs(f.dir, f.name)]);
      }
    }
  }

  // Writes each case's status and evidence links into its row, reading the
  // page again when someone changed it meanwhile.
  async function writeRows(edits) {
    var s = pageSettings();
    var header = state.confluence.tables[s.table].rows[0].cells.map(function (c) { return c.text; }).join("|");
    for (var attempt = 0; attempt < 3; attempt++) {
      var page = await readPage(state.confluence.id);
      var table = page.tables[s.table];
      if (!table || table.rows[0].cells.map(function (c) { return c.text; }).join("|") !== header) {
        throw new Error("the table changed on the page; read the page again");
      }
      var cells = [];
      edits.forEach(function (e) {
        L.rowsFor(table, s.idCol, e.id).forEach(function (row) {
          var r = table.rows[row];
          if (s.statusCol >= 0 && r.cells[s.statusCol]) {
            var inner = page.xml.slice(r.cells[s.statusCol].innerStart, r.cells[s.statusCol].innerEnd);
            cells.push({ row: row, cell: s.statusCol, inner: L.statusCell(inner, e.status, s.words[e.status] || statusName(e.status)) });
          }
          if (s.evidenceCol >= 0 && r.cells[s.evidenceCol]) {
            var evidence = page.xml.slice(r.cells[s.evidenceCol].innerStart, r.cells[s.evidenceCol].innerEnd);
            cells.push({ row: row, cell: s.evidenceCol, inner: L.evidenceCell(evidence, e.names) });
          }
        });
      });
      if (!cells.length) return;
      await spark.files.writeText("app", "confluence/page.xml", L.editCells(page.xml, table, cells));
      try {
        await tool("confluence", ["page", "update", "--id", page.id, "--version", String(page.version + 1), "--minor-edit", "--body-file", "confluence/page.xml"]);
        state.confluence = await readPage(page.id);
        return;
      } catch (err) {
        if (err.code !== "conflict" && err.status !== 409) throw err;
      }
    }
    throw new Error("the page kept changing; try again");
  }

  // What the member confirms before a case goes: its videos cover the check
  // points; its pictures were reviewed when they asked for a review.
  async function readyToUpload(c, files) {
    var videos = files.filter(function (f) { return f.kind === "video" || f.kind === "zip"; });
    var big = files.filter(function (f) { return f.kind === "video" && f.size > LIMIT; })[0];
    if (big) throw new Error(t("tooBig", { name: big.name }));
    // One page holds the files of every case, and a file goes up under its own name, replacing
    // one of that name: without the case's ID in it, it could replace another case's file.
    if (state.settings.target === "confluence") {
      var bare = files.filter(function (f) { return L.jiraIds(L.stem(f.name)).indexOf(c.id) < 0; });
      if (bare.length) throw new Error(t("needIdInName", { id: c.id, names: bare.map(function (f) { return f.name; }).join(", ") }));
    }
    if (videos.length && !(await ask(t("videoAsk", { id: c.id, names: videos.map(function (f) { return f.name; }).join("\n") }), { yes: t("yes") }))) return false;
    var pictures = files.filter(function (f) { return f.kind === "picture"; });
    if (state.settings.review && pictures.length) {
      if (!(await reviewStands(c))) {
        if (!c.checks) await loadChecks(c);
        await review(c);
        renderCases();
      }
      if (!c.review.ok) {
        c.problem = t("someMissing");
        return false;
      }
      if (!(await ask(t("reviewAsk", { id: c.id }), { yes: t("upload") }))) return false;
    }
    return true;
  }

  async function upload(cases) {
    var target = state.settings.target;
    if (target === "zephyr" && !state.settings.zephyr.cycleId) throw new Error(t("needTarget"));
    if (target === "confluence" && !state.confluence) throw new Error(t("needTarget"));
    var rows = [];
    for (var i = 0; i < cases.length; i++) {
      var c = cases[i];
      var files = c.files.filter(function (f) { return f.checked; });
      if (!files.length) continue;
      c.problem = "";
      c.done = "";
      try {
        if (!(await readyToUpload(c, files))) {
          renderCases();
          continue;
        }
        c.done = t("uploading");
        renderCases();
        if (target === "zephyr") {
          await uploadZephyr(c, files);
          c.done = t("uploaded", { status: t(c.status) });
        } else {
          await uploadConfluenceFiles(files);
          rows.push({ id: c.id, status: c.status, names: files.map(function (f) { return f.name; }), c: c });
        }
      } catch (err) {
        c.done = "";
        c.problem = t("failed", { error: err.message });
      }
      renderCases();
    }
    if (rows.length) {
      try {
        await writeRows(rows);
        rows.forEach(function (r) { r.c.done = t("uploaded", { status: t(r.c.status) }); });
      } catch (err) {
        rows.forEach(function (r) { r.c.done = ""; r.c.problem = t("failed", { error: err.message }); });
      }
      renderCases();
    }
    var tried = cases.filter(function (c) { return c.files.some(function (f) { return f.checked; }); });
    var sent = tried.filter(function (c) { return c.done && !c.problem; }).length;
    var stuck = tried.filter(function (c) { return c.problem; }).length;
    say(stuck ? t("uploadStuck", { n: sent, m: stuck }) : t("uploadDone", { n: sent }), stuck > 0);
  }

  async function renameByRule() {
    var rule = ($("rule").value || "").trim() || "{folder}_{nn}";
    state.settings.rule = rule;
    await save();
    var plan = [];
    for (var i = 0; i < state.folders.length; i++) {
      var folder = state.folders[i];
      var id = L.jiraIds(folder)[0];
      if (!id) continue;
      var entries = (await list(folder)).filter(function (e) { return !e.dir && L.kindOf(e.name) !== "other" && L.jiraIds(L.stem(e.name)).length === 0; })
        .sort(function (a, b) { return a.modified < b.modified ? -1 : a.modified > b.modified ? 1 : 0; });
      var summary = folder.slice(folder.indexOf(id) + id.length).trim();
      var wanted = entries.map(function (e, n) {
        return L.nameByRule(rule, { id: id, folder: folder, summary: summary, n: n + 1, name: e.name, modified: e.modified });
      });
      var keep = (await list(folder)).map(function (e) { return e.name; }).filter(function (n) {
        return !entries.some(function (e) { return e.name === n; });
      });
      var names = L.uniqueNames(wanted, keep);
      entries.forEach(function (e, n) { if (names[n] !== e.name) plan.push({ folder: folder, from: e.name, to: names[n] }); });
    }
    if (!plan.length || !(await ask(t("rulePreview", { n: plan.length }) + "\n" + plan.slice(0, 8).map(function (p) { return p.from + " → " + p.to; }).join("\n") + (plan.length > 8 ? "\n…" : ""), { yes: t("rename") }))) return;
    // Through names of their own first, so that no rename lands on a name another still has.
    for (var j = 0; j < plan.length; j++) {
      plan[j].temp = ".renaming-" + j + "-" + plan[j].from;
      await spark.files.move(state.root.id, rel(plan[j].folder, plan[j].from), rel(plan[j].folder, plan[j].temp));
    }
    for (var k = 0; k < plan.length; k++) await spark.files.move(state.root.id, rel(plan[k].folder, plan[k].temp), rel(plan[k].folder, plan[k].to));
    say(t("renamed", { n: plan.length }));
  }

  // ---- rendering ---------------------------------------------------------------------------

  function renderAll() {
    document.documentElement.lang = state.lang;
    document.querySelectorAll("[data-text]").forEach(function (el) { el.textContent = t(el.getAttribute("data-text")); });
    $("rootName").textContent = state.root ? state.root.path : t("rootNone");
    $("tabs").querySelectorAll("button").forEach(function (b) { b.classList.toggle("active", b.getAttribute("data-tab") === state.tab); });
    $("evidence").hidden = state.tab !== "evidence" || !state.root;
    $("cases").hidden = state.tab !== "cases" || !state.root;
    $("tabs").hidden = !state.root;
    if (!state.root) return;
    if (state.tab === "evidence") {
      renderPhone();
      renderFolders();
      renderGrid();
      renderActions();
    } else {
      renderTarget();
      renderCases();
    }
  }

  function renderPhone() {
    var select = h("select", { id: "phoneSelect", onchange: function (e) { state.serial = e.target.value; renderPhone(); } },
      state.phones.length ? state.phones.map(function (x) { return option(x.serial, t("phoneState", { model: x.model, state: x.state }), x.serial === state.serial); })
        : [option("", t("noPhone"), true)]);
    var ready = Boolean(usable());
    fill($("phoneBar"), [
      h("label", { text: t("phone") }), select,
      h("button", { text: t("refresh"), onclick: function () { step(async function () { await refreshPhones(); renderPhone(); }); } }),
      h("button", { text: t("pull"), disabled: !ready, onclick: function () { step(async function () { await pullNew(false); await refreshFiles(true); renderAll(); }); } }),
      h("button", { text: t("shoot"), disabled: !ready, onclick: function () { step(async function () { await screenshot(); await refreshFiles(true); renderAll(); }); } }),
      h("button", { text: t("clearPhone"), disabled: !ready, onclick: function () { step(clearPhone); } }),
      h("label", { class: "check" }, [
        h("input", { type: "checkbox", checked: state.autoPull, disabled: !ready, onchange: function (e) { state.autoPull = e.target.checked; } }),
        t("autoPull"),
      ]),
    ]);
    $("phoneHint").textContent = t("otherPhones");
  }

  function renderFolders() {
    var select = h("select", { id: "folderSelect", onchange: function (e) {
      step(async function () {
        state.current = e.target.value;
        state.selected = [];
        await refreshFiles(true);
        renderAll();
      });
    } }, [option(INBOX, t("inbox"), state.current === INBOX)].concat(state.folders.map(function (f) { return option(f, f, f === state.current); })));
    fill($("folderBar"), [
      h("label", { text: t("folder") }), select,
      h("button", { text: t("newCase"), onclick: function () {
        step(async function () {
          var name = await newCaseFolder();
          if (name) {
            state.current = name;
            await refreshFiles(true);
            renderAll();
          }
        });
      } }),
      h("span", { class: "muted", text: t("files", { n: state.files.length }) }),
    ]);
  }

  function toggle(name, range) {
    var at = state.selected.indexOf(name);
    if (range && state.selected.length) {
      var names = state.files.map(function (f) { return f.name; });
      var from = names.indexOf(state.selected[state.selected.length - 1]), to = names.indexOf(name);
      names.slice(Math.min(from, to), Math.max(from, to) + 1).forEach(function (n) {
        if (state.selected.indexOf(n) < 0) state.selected.push(n);
      });
    } else if (at >= 0) {
      state.selected.splice(at, 1);
    } else {
      state.selected.push(name);
    }
    renderGrid();
    renderActions();
  }

  function renderGrid() {
    var grid = $("grid");
    if (!state.files.length) {
      fill(grid, [h("p", { class: "muted", text: t("empty") })]);
      return;
    }
    var dir = state.current;
    fill(grid, state.files.map(function (f) {
      var order = state.selected.indexOf(f.name);
      var media = f.kind === "video" ? h("video", { muted: true, preload: "metadata" }) : f.kind === "picture" ? h("img", { alt: f.name, loading: "lazy" }) : h("div", { class: "zip", text: "ZIP" });
      if (f.kind !== "zip") urlOf(dir, f).then(function (u) { if (state.current === dir) media.src = u; }).catch(function () {});
      return h("figure", {
        class: order >= 0 ? "tile on" : "tile", title: f.name,
        onclick: function (e) { toggle(f.name, e.shiftKey); },
      }, [
        media,
        order >= 0 ? h("span", { class: "badge", text: String(order + 1) }) : null,
        h("figcaption", {}, [h("span", { class: "name", text: f.name }), h("span", { class: "muted", text: sizeText(f.size) })]),
      ]);
    }));
  }

  function renderActions() {
    var n = state.selected.length;
    var targets = [INBOX].concat(state.folders).filter(function (f) { return f !== state.current; });
    var moveSelect = h("select", { id: "moveSelect" }, targets.map(function (f) { return option(f, f === INBOX ? t("inbox") : f, false); }));
    var run = function (fn) {
      return function () { step(async function () { await fn(); await refreshFolders(); await refreshFiles(true); renderAll(); }); };
    };
    fill($("actions"), [
      h("span", { class: "muted", text: t("selected", { n: n }) }),
      h("button", { text: t("selectAll"), onclick: function () { state.selected = state.files.map(function (f) { return f.name; }); renderGrid(); renderActions(); } }),
      h("button", { text: t("clear"), disabled: !n, onclick: function () { state.selected = []; renderGrid(); renderActions(); } }),
      h("span", { class: "sep" }),
      h("label", { text: t("moveTo") }), moveSelect,
      h("button", { text: t("move"), disabled: !n || !targets.length, onclick: run(function () { return moveSelected(moveSelect.value); }) }),
      h("button", { text: t("rename"), disabled: n !== 1, onclick: run(renameOne) }),
      h("span", { class: "sep" }),
      h("label", { text: t("perRow") }),
      h("input", { type: "number", min: "1", max: "50", value: String(state.settings.perRow), class: "narrow", onchange: function (e) {
        state.settings.perRow = Math.max(1, Math.min(50, Number(e.target.value) || 15));
        save();
      } }),
      h("select", { onchange: function (e) { state.settings.format = e.target.value; save(); } }, [
        option("png", "PNG", state.settings.format !== "jpeg"), option("jpeg", "JPEG", state.settings.format === "jpeg"),
      ]),
      h("button", { class: "primary", text: t("stitch"), disabled: !n, onclick: run(stitchSelected) }),
      h("button", { text: t("zipIt"), disabled: !n, onclick: run(zipSelected) }),
      h("button", { text: t("compress"), disabled: n !== 1, onclick: run(compressSelected) }),
      h("button", { text: t("saveCopy"), disabled: n !== 1, onclick: function () { step(saveCopy); } }),
    ]);
  }

  function columnSelect(id, value, cells, allowNone, onchange) {
    var options = (allowNone ? [option("-1", t("none"), value < 0)] : []).concat(cells.map(function (c, i) {
      return option(String(i), (i + 1) + ". " + (c.text || "—").slice(0, 30), i === value);
    }));
    return h("select", { id: id, onchange: onchange }, options);
  }

  function makeFoldersButton() {
    return h("button", { text: t("makeFolders"), disabled: !targetCases().length, onclick: function () { step(async function () { await makeCaseFolders(); await scanCases(); renderCases(); }); } });
  }

  function renderTarget() {
    var s = state.settings;
    var choose = function (target) {
      return function () { s.target = target; save(); renderTarget(); renderCases(); };
    };
    var panel = [];
    if (s.target === "zephyr") {
      var z = s.zephyr;
      panel = [
        h("div", { class: "row" }, [
          h("label", { text: t("project") }),
          h("input", { id: "project", type: "text", value: z.project, class: "narrow" }),
          h("button", { text: t("loadVersions"), onclick: function () { step(async function () { await loadVersions(); renderTarget(); }); } }),
          h("label", { text: t("version") }),
          h("select", { onchange: function (e) { z.versionId = e.target.value; step(async function () { await loadCycles(); renderTarget(); }); } },
            [option("-1", t("unscheduled"), z.versionId === "-1")].concat(state.zephyr.versions.map(function (v) { return option(v.id, v.name, v.id === z.versionId); }))),
          h("label", { text: t("cycle") }),
          h("select", { onchange: function (e) {
            // The cases loaded were the old cycle's: an upload must not reach them.
            z.cycleId = e.target.value;
            state.zephyr.executions = [];
            save();
            renderTarget();
            renderCases();
          } },
            state.zephyr.cycles.map(function (c) { return option(c.id, c.name, c.id === z.cycleId); })),
          h("button", { class: "primary", text: t("loadCycle"), disabled: !z.cycleId, onclick: function () { step(async function () { await loadExecutions(); renderCases(); renderTarget(); }); } }),
          makeFoldersButton(),
        ]),
      ];
    } else {
      var page = state.confluence, ps = pageSettings();
      var table = page && page.tables[ps.table];
      var header = table && table.rows[0] ? table.rows[0].cells : [];
      var setCol = function (key) { return function (e) { ps[key] = Number(e.target.value); save(); renderCases(); }; };
      panel = [
        h("div", { class: "row" }, [
          h("label", { text: t("pageUrl") }),
          h("input", { id: "pageUrl", type: "text", value: s.confluence.url, class: "wide" }),
          h("button", { class: "primary", text: t("readPage"), onclick: function () { step(async function () { await loadPage($("pageUrl").value); renderTarget(); renderCases(); }); } }),
        ]),
        page ? h("div", { class: "row" }, [
          h("label", { text: t("table") }),
          h("select", { onchange: function (e) { ps.table = Number(e.target.value); ps.statusCol = ps.evidenceCol = -1; ps.idCol = 0; save(); renderTarget(); renderCases(); } },
            page.tables.map(function (tb, i) {
              var head = tb.rows[0] ? tb.rows[0].cells.map(function (c) { return c.text; }).join(" | ") : "";
              return option(String(i), (i + 1) + ". " + head.slice(0, 60) + " (" + (tb.rows.length - 1) + ")", i === ps.table);
            })),
        ]) : null,
        table ? h("div", { class: "row" }, [
          h("label", { text: t("idColumn") }), columnSelect("idCol", ps.idCol, header, false, setCol("idCol")),
          h("label", { text: t("statusColumn") }), columnSelect("statusCol", ps.statusCol, header, true, setCol("statusCol")),
          h("label", { text: t("evidenceColumn") }), columnSelect("evidenceCol", ps.evidenceCol, header, true, setCol("evidenceCol")),
        ]) : null,
        table ? h("div", { class: "row" }, [h("label", { text: t("words") })].concat(["pass", "fail", "blocked"].map(function (k) {
          return h("input", { type: "text", class: "narrow", value: ps.words[k], title: t(k), onchange: function (e) { ps.words[k] = e.target.value.trim() || ps.words[k]; save(); } });
        })).concat([makeFoldersButton()])) : null,
      ];
    }
    fill($("target"), [
      h("div", { class: "row" }, [
        h("label", { text: t("target") }),
        h("button", { class: s.target === "zephyr" ? "seg active" : "seg", text: t("zephyr"), onclick: choose("zephyr") }),
        h("button", { class: s.target === "confluence" ? "seg active" : "seg", text: t("confluence"), onclick: choose("confluence") }),
      ]),
    ].concat(panel, [
      h("div", { class: "row" }, [
        h("label", { text: t("rule") }),
        h("input", { id: "rule", type: "text", value: s.rule, class: "narrow wide-ish" }),
        h("span", { class: "muted", text: t("ruleHelp") }),
        h("button", { text: t("ruleApply"), onclick: function () { step(async function () { await renameByRule(); await scanCases(); renderCases(); }); } }),
      ]),
      h("div", { class: "row" }, [
        h("label", { class: "check" }, [h("input", { type: "checkbox", checked: s.review, onchange: function (e) { s.review = e.target.checked; save(); } }), t("review")]),
        s.target === "zephyr" ? h("label", { class: "check" }, [h("input", { type: "checkbox", checked: s.attachIssue, onchange: function (e) { s.attachIssue = e.target.checked; save(); } }), t("attachIssue")]) : null,
        h("button", { text: t("refresh"), onclick: function () { step(async function () { await refreshFolders(); await scanCases(); renderCases(); }); } }),
        h("button", { class: "primary", text: t("uploadChecked"), onclick: function () {
          step(async function () { await upload(state.cases.filter(function (c) { return c.include; })); });
        } }),
      ]),
    ]));
  }

  function renderCase(c) {
    var summary = summaryOf(c.id);
    var known = state.settings.target === "zephyr" ? state.zephyr.executions.length > 0 : Boolean(state.confluence);
    var files = h("ul", { class: "files" }, c.files.map(function (f) {
      return h("li", {}, [
        h("label", { class: "check" }, [
          h("input", { type: "checkbox", checked: f.checked, onchange: function (e) { f.checked = e.target.checked; } }),
          (f.dir ? f.dir + "/" : "") + f.name,
        ]),
        h("span", { class: f.kind === "video" && f.size > LIMIT ? "bad" : "muted", text: sizeText(f.size) }),
      ]);
    }));
    var status = h("select", { onchange: function (e) { c.status = e.target.value; renderCases(); } }, ["pass", "fail", "blocked"].map(function (s) {
      return option(s, t(s), c.status === s);
    }));
    var checks = h("textarea", { rows: "3", placeholder: t("checks"), onchange: function (e) { c.checks = e.target.value; } });
    checks.value = c.checks;
    var result = null;
    if (c.review) {
      result = h("div", { class: "review" }, [
        h("p", { class: c.review.ok ? "ok" : "bad", text: c.review.ok ? t("allCovered") : c.review.summary || t("someMissing") }),
        c.review.covered.length ? h("p", { class: "muted", text: t("covered") + ": " + c.review.covered.join("; ") }) : null,
        c.review.missing.length ? h("p", { class: "bad", text: t("missing") + ": " + c.review.missing.join("; ") }) : null,
      ]);
    }
    return h("div", { class: "case card stack" }, [
      h("div", { class: "row" }, [
        h("label", { class: "check" }, [h("input", { type: "checkbox", checked: c.include, onchange: function (e) { c.include = e.target.checked; } }), h("strong", { text: c.id })]),
        summary ? h("span", { class: "muted", text: summary }) : known ? h("span", { class: "bad", text: t("notInTarget") }) : null,
      ]),
      files,
      h("div", { class: "row" }, [
        h("label", { text: t("status") }), status,
        c.status !== "pass" ? h("label", { text: t("defect") }) : null,
        c.status !== "pass" ? h("input", { type: "text", class: "narrow", value: c.defect, placeholder: "BUG-123", onchange: function (e) { c.defect = e.target.value; } }) : null,
        h("button", { text: t("upload"), onclick: function () { step(async function () { await upload([c]); }); } }),
        h("span", { class: c.problem ? "bad" : "ok", text: c.problem || c.done }),
      ]),
      state.settings.review ? h("details", { open: Boolean(c.review) || undefined }, [
        h("summary", { text: t("review") }),
        h("div", { class: "stack" }, [
          checks,
          h("div", { class: "row" }, [
            h("button", { text: t("checksLoad"), onclick: function () { step(async function () { await loadChecks(c); renderCases(); }); } }),
            h("button", { text: t("reviewNow"), onclick: function () { step(async function () { c.checks = checks.value; await review(c); renderCases(); }); } }),
          ]),
          result,
        ]),
      ]) : null,
    ]);
  }

  function renderCases() {
    var box = $("caseList");
    var children = [h("h2", { text: t("cases") })];
    if (state.several.length) children.push(h("p", { class: "bad", text: t("several", { names: state.several.join(", ") }) }));
    if (!state.cases.length) children.push(h("p", { class: "muted", text: t("noCases") }));
    state.cases.forEach(function (c) { children.push(renderCase(c)); });
    fill(box, children);
  }

  // ---- start -------------------------------------------------------------------------------

  // Every few seconds, while nothing else runs: new pictures in the folder
  // shown (an import, a copy), and the phone's new ones when asked to.
  var ticking = false;
  function tick() {
    if (ticking || state.busy || !state.root || document.hidden || state.tab !== "evidence") return;
    ticking = true;
    (async function () {
      if (state.autoPull && usable()) await pullNew(true).catch(function () { state.autoPull = false; renderPhone(); });
      if (!state.busy && (await refreshFiles(false))) {
        renderGrid();
        renderActions();
        renderFolders();
      }
    })().catch(function () {}).then(function () { ticking = false; });
  }

  async function start() {
    var info = await spark.ready;
    state.lang = spark.context.language || "en";
    spark.onContext(function (ctx) { state.lang = ctx.language; renderAll(); });
    var pulled = await spark.storage.get("pulled");
    if (pulled && typeof pulled === "object") state.pulled = pulled;
    var saved = await spark.storage.get("settings");
    if (saved && typeof saved === "object") {
      Object.keys(saved).forEach(function (k) { state.settings[k] = saved[k]; });
    }
    $("pickRoot").addEventListener("click", function () { step(pickRoot); });
    // Off until now: a click before the saved settings were read would be lost.
    $("pickRoot").disabled = false;
    $("tabs").querySelectorAll("button").forEach(function (b) {
      b.addEventListener("click", function () {
        step(async function () {
          state.tab = b.getAttribute("data-tab");
          if (state.tab === "cases") {
            await refreshFolders();
            await scanCases();
          } else {
            await refreshFiles(true);
          }
          renderAll();
        });
      });
    });
    try {
      state.root = (info.permissions || []).indexOf("files") >= 0 ? await findRoot() : null;
    } catch (err) {
      state.root = null;
    }
    if (state.root) {
      await refreshFolders().catch(function () { state.root = null; });
    }
    if (state.root) await refreshFiles(true);
    await refreshPhones().catch(function () {});
    if (state.settings.target === "confluence" && state.settings.confluence.url) {
      loadPage(state.settings.confluence.url).then(renderAll).catch(function () {});
    }
    renderAll();
    setInterval(tick, 4000);
  }

  start().catch(function (err) { say(t("failed", { error: err.message }), true); });
})();
