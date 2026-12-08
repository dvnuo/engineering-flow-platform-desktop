/* app.js: Upload evidence. Finds each case's evidence in the evidence folder
   by the Jira ID in a file's or its folder's name, has the model check the
   pictures against the case's check points when the member wants, and
   uploads it to the case's execution in a Zephyr test cycle with its status
   and defects, or to a Confluence page with the status and links in the
   case's table row. Phone screenshots and Stitch and compress fill the folder. */
(function () {
  "use strict";
  var E = window.Evidence, UI = window.UI, T = window.AppText, U = window.UploadLogic, R = window.ReviewSheet;
  var h = UI.h, INBOX = E.INBOX, LIMIT = E.LIMIT;
  var MODEL_BYTES = 2800 * 1024;
  var TARGET = "target"; // the list's first item: where to upload
  var RETEST = "retest"; // the second, with Zephyr: the cases a fixed defect lets pass
  // The statuses of a defect that say it was retested and fixed, unless the member says others.
  var DONE_STATUSES = "Closed, Verified";

  var state = {
    lang: "en",
    settings: {
      rootId: "", target: "zephyr", review: true, attachIssue: false,
      zephyr: { project: "", versionId: "", cycleId: "" }, confluence: { url: "" }, pages: {},
      retestStatuses: DONE_STATUSES,
    },
    root: null,
    folders: [],
    zephyr: { versions: [], cycles: [], executions: [], projectId: "", loaded: false },
    // The defects of the cycle's failed and blocked cases, as last read: key -> {defects, evidence, done, problem, synced}.
    retest: { checked: false, items: {} },
    confluence: null,
    cases: [],
    several: [],
    signature: "",
    open: TARGET, // TARGET, RETEST, a case's ID, or "missing:" and the ID of a case with no evidence
  };

  function t(key, vars) { return T.t(state.lang, key, vars); }
  UI.words(t);
  var $ = function (id) { return document.getElementById(id); };

  async function save() { await spark.storage.set("settings", state.settings); }

  // ---- the evidence folder -------------------------------------------------------------

  async function pickRoot() {
    var folder = await E.pick(t("pickRoot"));
    if (!folder) return;
    state.root = folder;
    state.settings.rootId = folder.id;
    await save();
    await scanCases();
    render();
  }

  // The cases the folder holds, keeping what the member chose for each.
  async function scanCases() {
    state.folders = await E.caseFolders(state.root);
    var dirs = ["", INBOX].concat(state.folders);
    var listings = [];
    for (var i = 0; i < dirs.length; i++) {
      listings.push({ dir: dirs[i], entries: await E.list(state.root, dirs[i]).catch(function () { return []; }) });
    }
    var got = U.casesFrom(listings);
    var old = {};
    state.cases.forEach(function (c) { old[c.id] = c; });
    // A case seen before stays the same object, its files changed in it: what the page
    // drew holds it, and a step running on it must see what the member chose.
    state.cases = Object.keys(got.found).sort(function (a, b) { return E.compareIds(b, a); }).map(function (id) {
      var c = old[id] || {
        // A case holding only what a retest sync copied went up then: left out until the member checks it.
        id: id, files: [], include: !got.found[id].every(function (f) { return U.isRetestFile(f.name); }),
        status: "pass", defect: "", checks: "", review: null, done: "", problem: "", uploaded: false,
      };
      c.files = got.found[id].map(function (f) {
        var was = c.files.filter(function (g) { return g.dir === f.dir && g.name === f.name; })[0];
        if (!was) {
          f.checked = true;
          return f;
        }
        was.size = f.size;
        was.modified = f.modified;
        return was;
      });
      return c;
    });
    state.several = got.several;
    var signature = JSON.stringify([state.folders, listings.map(function (l) {
      return l.entries.map(function (e) { return e.name + ":" + e.size + ":" + e.modified; });
    })]);
    var changed = signature !== state.signature;
    state.signature = signature;
    return changed;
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

  async function loadVersions() {
    var z = state.settings.zephyr;
    if (!z.project) return;
    await save();
    state.zephyr.versions = U.versionsOf(await tool("jira", ["project", "versions", z.project]));
    if (!z.versionId || (z.versionId !== "-1" && !state.zephyr.versions.some(function (v) { return v.id === z.versionId; }))) {
      z.versionId = state.zephyr.versions.length ? state.zephyr.versions[0].id : "-1";
    }
    await loadCycles();
  }

  async function loadCycles() {
    var z = state.settings.zephyr;
    // The cases loaded were the old version's: an upload must not reach them.
    state.zephyr.executions = [];
    state.zephyr.loaded = false;
    state.zephyr.cycles = U.cyclesOf(await tool("jira", ["zephyr", "cycle", "list", "--project", z.project, "--version-id", z.versionId || "-1"]));
    if (!state.zephyr.cycles.some(function (c) { return c.id === z.cycleId; })) {
      // A planned cycle before the Ad hoc one (-1), which every version has.
      var planned = state.zephyr.cycles.filter(function (c) { return c.id !== "-1"; });
      z.cycleId = (planned[0] || state.zephyr.cycles[0] || { id: "" }).id;
    }
    await save();
  }

  function cycle() {
    var id = state.settings.zephyr.cycleId;
    return state.zephyr.cycles.filter(function (c) { return c.id === id; })[0] || null;
  }

  async function loadExecutions() {
    var z = state.settings.zephyr, c = cycle();
    if (!c) return;
    var projectId = c.projectId;
    if (!projectId) {
      var resolved = await tool("jira", ["zephyr", "cycle", "resolve", "--name", c.name, "--project", z.project, "--version-id", z.versionId || "-1"]);
      projectId = String(resolved.project_id);
    }
    state.zephyr.projectId = projectId;
    state.zephyr.executions = U.executionsOf(await tool("jira", ["zephyr", "execution", "list", "--cycle-id", c.id, "--project-id", projectId, "--version-id", z.versionId || "-1"]));
    state.zephyr.loaded = true;
    state.retest = { checked: false, items: {} };
  }

  // Whether the cases of the target are known: a cycle's loaded, or a page read.
  function known() {
    return state.settings.target === "zephyr" ? state.zephyr.loaded : Boolean(state.confluence);
  }

  // The cases of the target: the cycle's executions, or the IDs in the page table's ID column.
  function targetCases() {
    if (state.settings.target === "zephyr") return state.zephyr.loaded ? state.zephyr.executions : [];
    var page = state.confluence, s = pageSettings();
    var table = page && s && page.tables[s.table];
    if (!table) return [];
    var seen = {};
    return table.rows.slice(1).map(function (row) {
      var cell = row.cells[s.idCol];
      return cell ? E.jiraIds(cell.text)[0] : null;
    }).filter(function (id) {
      if (!id || seen[id]) return false;
      seen[id] = true;
      return true;
    }).map(function (id) { return { key: id, summary: summaryOf(id) || "" }; });
  }

  // The target's cases that no file is the evidence of yet.
  function missingCases() {
    var have = {};
    state.cases.forEach(function (c) { have[c.id] = true; });
    return targetCases().filter(function (e) { return !have[e.key]; });
  }

  // A folder for each of these cases that has none, named by its ID and summary.
  async function makeCaseFolders(cases) {
    var made = 0;
    for (var i = 0; i < cases.length; i++) {
      if (E.folderOf(state.folders, cases[i].key)) continue;
      await spark.files.mkdir(state.root.id, E.caseFolderName(cases[i].key, cases[i].summary));
      made++;
    }
    await scanCases();
    UI.say(t("madeFolders", { n: made }));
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
    return { id: String(meta.id), title: String(meta.title || ""), version: Number(meta.version) || 0, xml: xml, tables: U.tables(xml) };
  }

  function pageSettings() {
    var page = state.confluence;
    if (!page) return null;
    var all = state.settings.pages;
    if (!all[page.id]) all[page.id] = { table: 0, idCol: 0, statusCol: -1, evidenceCol: -1, words: { pass: "PASS", fail: "FAIL", blocked: "BLOCKED" } };
    return all[page.id];
  }

  // Reads the page; a table's columns its header names are taken the first time.
  function guess(s) {
    var table = state.confluence.tables[s.table];
    if (!table || s.statusCol >= 0 || s.evidenceCol >= 0) return;
    var cols = U.guessColumns(table);
    s.idCol = cols.idCol;
    s.statusCol = cols.statusCol;
    s.evidenceCol = cols.evidenceCol;
  }

  async function loadPage(ref) {
    ref = String(ref || "").trim();
    if (!ref) return;
    state.settings.confluence.url = ref;
    state.confluence = await readPage(ref);
    var s = pageSettings();
    if (s.table >= state.confluence.tables.length) s.table = 0;
    guess(s);
    await save();
  }

  // ---- cases -----------------------------------------------------------------------------

  function caseOf(id) { return state.cases.filter(function (c) { return c.id === id; })[0] || null; }

  function summaryOf(id) {
    if (state.settings.target === "zephyr") {
      var e = state.zephyr.executions.filter(function (x) { return x.key === id; })[0];
      return e ? e.summary : null;
    }
    var page = state.confluence, s = pageSettings();
    if (!page || !s || !page.tables[s.table]) return null;
    var rows = U.rowsFor(page.tables[s.table], s.idCol, id);
    if (!rows.length) return null;
    var row = page.tables[s.table].rows[rows[0]];
    return row.cells.filter(function (c, i) { return i !== s.idCol && i !== s.statusCol && i !== s.evidenceCol; })
      .map(function (c) { return c.text; }).filter(Boolean).join(" · ").slice(0, 160);
  }

  // A case's words when the target does not have them: its folder's.
  function wordsOf(id) {
    var s = summaryOf(id);
    if (s) return s;
    var folder = E.folderOf(state.folders, id);
    return folder ? folder.split(id).join(" ").replace(/^[\s_\-–:]+|[\s_\-–:]+$/g, "").replace(/\s+/g, " ") : "";
  }

  // The check points of a case: its test steps (Zephyr), or the other cells of its row (Confluence).
  async function loadChecks(c) {
    if (state.settings.target === "zephyr") {
      c.checks = U.checkPoints(U.stepsOf(await tool("jira", ["zephyr", "teststep", "list", "--issue", c.id]))).join("\n");
      return;
    }
    var page = state.confluence, s = pageSettings();
    if (!page) throw new Error(t("needTarget"));
    var table = page.tables[s.table];
    var rows = U.rowsFor(table, s.idCol, c.id);
    if (!rows.length) return;
    var header = table.rows[0].cells;
    c.checks = table.rows[rows[0]].cells.map(function (cell, i) {
      if (i === s.idCol || i === s.statusCol || i === s.evidenceCol || !cell.text) return "";
      return (header[i] ? header[i].text + ": " : "") + cell.text;
    }).filter(Boolean).join("\n");
  }

  function checksOf(c) {
    return c.checks.split("\n").map(function (s) { return s.trim(); }).filter(Boolean);
  }

  // The pictures the model looks at: the screenshots in the case's own
  // folder when it has some, else the checked pictures.
  async function reviewPictures(c) {
    var folder = E.folderOf(state.folders, c.id);
    if (folder) {
      var raw = (await E.media(state.root, folder)).filter(function (f) {
        return f.kind === "picture" && E.jiraIds(E.stem(f.name)).length === 0;
      });
      if (raw.length) return raw;
    }
    return c.files.filter(function (f) { return f.checked && f.kind === "picture"; });
  }

  async function review(c) {
    var checks = checksOf(c);
    if (!checks.length) throw new Error(t("reviewNoChecks"));
    var pictures = await reviewPictures(c);
    if (!pictures.length) throw new Error(t("reviewNoPictures"));
    c.problem = "";
    c.done = t("reviewing");
    redraw();
    try {
      var urls = [];
      for (var i = 0; i < pictures.length; i++) urls.push(await E.url(state.root, pictures[i].dir, pictures[i]));
      var sheet = await R.reviewSheet(urls, MODEL_BYTES);
      await spark.files.writeBase64("app", "review/" + c.id + ".jpg", sheet.base64);
      var r = await spark.model.ask(U.reviewPrompt(c.id, checks, sheet.count), { folder: "app", path: "review/" + c.id + ".jpg" });
      c.review = U.readReview(r.answer);
      c.review.ok = U.reviewPassed(c.review, checks.length);
      c.review.key = U.reviewKey(checks, pictures);
      c.review.count = pictures.length;
    } finally {
      c.done = "";
    }
    return c.review;
  }

  // Whether the case's review still stands: it passed, on the pictures and check points it has now.
  async function reviewStands(c) {
    if (!c.review || !c.review.ok) return false;
    return c.review.key === U.reviewKey(checksOf(c), await reviewPictures(c));
  }

  function statusName(status) {
    return status === "fail" ? "FAIL" : status === "blocked" ? "BLOCKED" : "PASS";
  }

  async function uploadZephyr(c, files) {
    var exec = state.zephyr.executions.filter(function (e) { return e.key === c.id; })[0];
    if (!exec) {
      var cycleId = state.settings.zephyr.cycleId;
      if (!cycleId) throw new Error(t("needTarget"));
      var r = await tool("jira", ["zephyr", "execution", "resolve", "--cycle-id", cycleId, "--issue", c.id]);
      exec = { id: String(r.execution_id), key: c.id };
    }
    for (var i = 0; i < files.length; i++) {
      await tool("jira", ["zephyr", "attachment", "upload", "--entity-type", "execution", "--entity-id", exec.id, "--file", E.abs(state.root, files[i].dir, files[i].name)]);
    }
    var defects = E.jiraIds(c.defect || "");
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
        await spark.files.writeBase64("app", f.name, await spark.files.readBase64(state.root.id, E.rel(f.dir, f.name)));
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
        await tool("confluence", ["page", "attachment", "update", "--page-id", page.id, "--attachment-id", String(match.id), "--file", E.abs(state.root, f.dir, f.name)]);
      } else {
        await tool("confluence", ["page", "attachment", "upload", "--page-id", page.id, "--file", E.abs(state.root, f.dir, f.name)]);
      }
    }
  }

  // Writes each case's status and evidence links into its row, reading the
  // page again when someone changed it meanwhile. Returns the IDs of the cases
  // done: all of them when no column is to be written, else those with a row.
  async function writeRows(edits) {
    var s = pageSettings();
    if (s.statusCol < 0 && s.evidenceCol < 0) return edits.map(function (e) { return e.id; });
    var header = state.confluence.tables[s.table].rows[0].cells.map(function (c) { return c.text; }).join("|");
    for (var attempt = 0; attempt < 3; attempt++) {
      var page = await readPage(state.confluence.id);
      var table = page.tables[s.table];
      if (!table || table.rows[0].cells.map(function (c) { return c.text; }).join("|") !== header) {
        throw new Error(t("tableChanged"));
      }
      var cells = [], written = [];
      edits.forEach(function (e) {
        var rows = U.rowsFor(table, s.idCol, e.id);
        if (rows.length) written.push(e.id);
        rows.forEach(function (row) {
          var r = table.rows[row];
          if (s.statusCol >= 0 && r.cells[s.statusCol]) {
            var inner = page.xml.slice(r.cells[s.statusCol].innerStart, r.cells[s.statusCol].innerEnd);
            cells.push({ row: row, cell: s.statusCol, inner: U.statusCell(inner, e.status, s.words[e.status] || statusName(e.status)) });
          }
          if (s.evidenceCol >= 0 && r.cells[s.evidenceCol]) {
            var evidence = page.xml.slice(r.cells[s.evidenceCol].innerStart, r.cells[s.evidenceCol].innerEnd);
            cells.push({ row: row, cell: s.evidenceCol, inner: U.evidenceCell(evidence, e.names) });
          }
        });
      });
      if (!cells.length) return written;
      await spark.files.writeText("app", "confluence/page.xml", U.editCells(page.xml, table, cells));
      try {
        await tool("confluence", ["page", "update", "--id", page.id, "--version", String(page.version + 1), "--minor-edit", "--body-file", "confluence/page.xml"]);
        state.confluence = await readPage(page.id);
        return written;
      } catch (err) {
        if (err.code !== "conflict" && err.status !== 409) throw err;
      }
    }
    throw new Error(t("pageKeptChanging"));
  }

  // What the member confirms before a case goes: its videos cover the check
  // points; its pictures were reviewed when they asked for a review.
  async function readyToUpload(c, files) {
    var big = files.filter(function (f) { return f.size > LIMIT; })[0];
    if (big) throw new Error(t("tooBig", { name: big.name }));
    // One page holds the files of every case, and a file goes up under its own name, replacing
    // one of that name: without the case's ID in it, it could replace another case's file.
    if (state.settings.target === "confluence") {
      var bare = files.filter(function (f) { return E.jiraIds(E.stem(f.name)).indexOf(c.id) < 0; });
      if (bare.length) throw new Error(t("needIdInName", { id: c.id, names: bare.map(function (f) { return f.name; }).join(", ") }));
    }
    var videos = files.filter(function (f) { return f.kind === "video" || f.kind === "zip"; });
    if (videos.length && !(await UI.ask(t("videoAsk", { names: videos.map(function (f) { return f.name; }).join("\n") }), { title: c.id, yes: t("yesCovered") }))) return false;
    var pictures = files.filter(function (f) { return f.kind === "picture"; });
    if (state.settings.review && pictures.length) {
      if (!(await reviewStands(c))) {
        if (!c.checks) await loadChecks(c);
        await review(c);
        redraw();
      }
      if (!c.review.ok) {
        c.problem = t("someMissing");
        return false;
      }
      if (!(await UI.ask(t("reviewAsk"), { title: c.id, yes: t("upload") }))) return false;
    }
    return true;
  }

  async function upload(cases) {
    var target = state.settings.target;
    if (target === "zephyr" && !state.settings.zephyr.cycleId) throw new Error(t("needTarget"));
    if (target === "confluence" && !state.confluence) throw new Error(t("needTarget"));
    var tried = cases.filter(function (c) { return c.files.some(function (f) { return f.checked; }); });
    if (!tried.length) throw new Error(t("nothingChecked"));
    // More than one goes: each with the result it will have, said once before any goes.
    if (tried.length > 1) {
      var list = tried.map(function (c) { return c.id + " · " + t(c.status); }).join("\n");
      if (!(await UI.ask(t("uploadManyAsk", { n: tried.length, list: list }), { title: t("uploadChecked", { n: tried.length }), yes: t("upload") }))) return;
    }
    var rows = [];
    for (var i = 0; i < tried.length; i++) {
      var c = tried[i];
      var files = c.files.filter(function (f) { return f.checked; });
      c.problem = "";
      c.done = "";
      c.uploaded = false;
      try {
        if (!(await readyToUpload(c, files))) {
          redraw();
          continue;
        }
        c.done = t("uploading");
        redraw();
        if (target === "zephyr") {
          await uploadZephyr(c, files);
          c.done = "";
          c.uploaded = true;
        } else {
          await uploadConfluenceFiles(files);
          rows.push({ id: c.id, status: c.status, names: files.map(function (f) { return f.name; }), c: c });
        }
      } catch (err) {
        c.done = "";
        c.problem = t("failed", { error: UI.message(err) });
      }
      redraw();
    }
    if (rows.length) {
      try {
        var written = await writeRows(rows);
        rows.forEach(function (r) {
          r.c.done = "";
          // Its files went up, but no row of the table is its: nothing says so on the page.
          if (written.indexOf(r.id) >= 0) r.c.uploaded = true;
          else r.c.problem = t("noRow", { id: r.id });
        });
      } catch (err) {
        rows.forEach(function (r) { r.c.done = ""; r.c.problem = t("failed", { error: UI.message(err) }); });
      }
      redraw();
    }
    var sent = tried.filter(function (c) { return c.uploaded; }).length;
    var stuck = tried.filter(function (c) { return c.problem; }).length;
    UI.say(stuck ? t("uploadStuck", { n: sent, m: stuck }) : t("uploadDone", { n: sent }), stuck ? "bad" : "");
  }

  // ---- defect retests ----------------------------------------------------------------------

  // A case failed or was blocked by a defect; when the defect is fixed and
  // retested, its tester puts the pictures or recordings of the retest on the
  // defect. Here they are copied into the case's folder and onto its
  // execution, and the case's status follows: a failed case passes, a blocked
  // one is to be run again.

  // The cycle's cases a retest could change.
  function retestCandidates() {
    return state.settings.target === "zephyr" && state.zephyr.loaded ? U.retestCases(state.zephyr.executions) : [];
  }

  function retestItem(key) {
    if (!state.retest.items[key]) state.retest.items[key] = { defects: null, evidence: [], done: "", problem: "", synced: "" };
    return state.retest.items[key];
  }

  // What can go to Zephyr: the files not over its limit.
  function usable(evidence) {
    return evidence.filter(function (a) { return a.size <= LIMIT; });
  }

  // A case's defects read again: their statuses, and the pictures and
  // recordings put on them after their fix. issues keeps the defects read in
  // one go, as one may be linked to several cases.
  async function checkRetest(e, issues) {
    var item = retestItem(e.key);
    var read = [];
    for (var i = 0; i < e.defects.length; i++) {
      var key = e.defects[i].key;
      if (!issues[key]) issues[key] = U.issueOf(await tool("jira", ["issue", "get", key, "--fields", "attachment,status", "--expand", "changelog"]));
      read.push(issues[key]);
    }
    item.defects = e.defects.map(function (d, i) { return { key: d.key, status: read[i].status || d.status, summary: d.summary }; });
    item.evidence = U.retestEvidence(read, e.executedOn, state.settings.retestStatuses);
    return item;
  }

  async function checkRetests() {
    var issues = {};
    var list = retestCandidates();
    for (var i = 0; i < list.length; i++) {
      var item = retestItem(list[i].key);
      item.problem = "";
      try {
        await checkRetest(list[i], issues);
      } catch (err) {
        item.problem = t("failed", { error: UI.message(err) });
      }
    }
    state.retest.checked = true;
  }

  // Whether a case's retest can be written: every defect in a retested
  // status, and for a failed case, evidence of the retest.
  function retestReady(e) {
    var item = state.retest.items[e.key];
    if (!item || !item.defects || item.synced || item.problem) return false;
    if (!U.defectsDone(item.defects, state.settings.retestStatuses)) return false;
    return U.retestKind(e) === "blocked" || usable(item.evidence).length > 0;
  }

  // One case's retest written to Zephyr: its defects read again, their new
  // pictures and recordings kept in the case's folder and put on the
  // execution, then its new status, with a comment naming the defects.
  async function syncRetest(e) {
    var item = await checkRetest(e, {});
    var kind = U.retestKind(e);
    if (!U.defectsDone(item.defects, state.settings.retestStatuses)) throw new Error(t("retestWaiting"));
    var files = usable(item.evidence);
    if (kind === "fail" && !files.length) throw new Error(t("retestNoEvidence"));
    if (files.length) {
      if (!state.root) throw new Error(t("retestNeedRoot"));
      var folder = E.folderOf(state.folders, e.key);
      if (!folder) {
        folder = E.caseFolderName(e.key, e.summary);
        await spark.files.mkdir(state.root.id, folder);
        state.folders = await E.caseFolders(state.root);
      }
      var have = {};
      (await E.list(state.root, folder)).forEach(function (x) { have[x.name.toLowerCase()] = true; });
      // An earlier sync that stopped half way kept some in the folder and put
      // some on the execution: the same attachment has the same name, so
      // neither is done twice.
      var on = U.attachedNames(await tool("jira", ["zephyr", "attachment", "list", "--entity-type", "execution", "--entity-id", e.id]));
      var paths = [];
      for (var i = 0; i < files.length; i++) {
        var name = U.retestFileName(e.key, files[i]);
        var path = E.abs(state.root, folder, name);
        if (!have[name.toLowerCase()]) await tool("jira", ["attachment", "download", files[i].id, "--output", path]);
        if (!on[name.toLowerCase()]) paths.push(path);
      }
      for (var j = 0; j < paths.length; j++) {
        await tool("jira", ["zephyr", "attachment", "upload", "--entity-type", "execution", "--entity-id", e.id, "--file", paths[j]]);
      }
    }
    var status = U.retestStatus(kind);
    var comment = U.argText(t("retestComment", {
      defects: item.defects.map(function (d) { return d.key + " " + d.status; }).join(", "), n: files.length,
    }));
    await tool("jira", ["zephyr", "execution", "update-status", e.id, "--status", status, "--comment", comment]);
    e.status = status;
    item.synced = status;
    return status;
  }

  // The cases' retests written one after another: {done: ["KEY → STATUS"], stuck: ["KEY: problem"]}.
  async function syncRetests(list, shown) {
    var done = [], stuck = [];
    for (var i = 0; i < list.length; i++) {
      var e = list[i], item = retestItem(e.key);
      item.problem = "";
      item.done = t("syncing");
      if (shown) redraw();
      try {
        done.push(e.key + " → " + (await syncRetest(e)));
      } catch (err) {
        item.problem = t("failed", { error: UI.message(err) });
        stuck.push(e.key + ": " + UI.message(err));
      }
      item.done = "";
      if (shown) redraw();
    }
    return { done: done, stuck: stuck };
  }

  // The member's sync: more than one is said once before any goes.
  async function syncChosen(list) {
    if (list.length > 1) {
      var lines = list.map(function (e) { return e.key + " · " + e.status + " → " + U.retestStatus(U.retestKind(e)); }).join("\n");
      if (!(await UI.ask(t("retestAsk", { n: list.length, list: lines }), { title: t("retestSyncAll", { n: list.length }), yes: t("retestSync") }))) return;
    }
    var r = await syncRetests(list, true);
    if (state.root) await scanCases();
    // A case whose retest passed went up from here: not to be uploaded again with the others.
    list.forEach(function (e) {
      var c = state.retest.items[e.key].synced ? caseOf(e.key) : null;
      if (!c) return;
      c.include = false;
      if (e.status === "PASS") {
        c.status = "pass";
        c.uploaded = true;
      }
    });
    redraw();
    UI.say(r.stuck.length ? t("retestSyncStuck", { n: r.done.length, m: r.stuck.length }) : t("retestSyncDone", { n: r.done.length }), r.stuck.length ? "bad" : "");
  }

  // A scheduled run: no one sees the page. The retests ready in the cycle the
  // member chose last are written, and the run says what it did.
  async function runTask(task) {
    try {
      if (task.task !== "retest") throw new Error(t("noSuchTask", { task: task.task }));
      var s = state.settings, z = s.zephyr;
      if (s.target !== "zephyr" || !z.project || !z.cycleId) throw new Error(t("retestNeedCycle"));
      state.root = await E.find(s.rootId).catch(function () { return null; });
      if (state.root) state.folders = await E.caseFolders(state.root);
      state.zephyr.cycles = U.cyclesOf(await tool("jira", ["zephyr", "cycle", "list", "--project", z.project, "--version-id", z.versionId || "-1"]));
      if (!cycle()) throw new Error(t("retestCycleGone"));
      await loadExecutions();
      var list = retestCandidates();
      await checkRetests();
      var ready = list.filter(retestReady);
      var r = await syncRetests(ready, false);
      var line = t("retestRan", { n: r.done.length, list: r.done.join(", ") || "-", m: list.length - ready.length });
      if (r.stuck.length) throw new Error(line + " " + t("retestStuck", { list: r.stuck.join("; ") }));
      await spark.schedule.done(line.slice(0, 500));
    } catch (err) {
      await spark.schedule.fail(UI.message(err).slice(0, 500));
    }
  }

  // ---- drawing ---------------------------------------------------------------------------

  function redraw() {
    renderBar();
    renderSide();
    renderMain();
  }

  function render() {
    renderBar();
    var ready = Boolean(state.root);
    $("split").hidden = !ready;
    $("welcome").hidden = ready;
    if (!ready) {
      UI.fill($("welcome"), [UI.empty("upload", t("welcomeTitle"), t("welcomeText"), [
        h("button", { class: "primary", text: t("pickRoot"), onclick: function () { UI.step(pickRoot); } }),
      ])]);
      return;
    }
    renderSide();
    renderMain();
  }

  // Where the evidence goes, in a few words.
  function targetText() {
    if (state.settings.target === "zephyr") {
      var c = cycle();
      if (!c) return state.settings.zephyr.project ? "Zephyr · " + state.settings.zephyr.project : t("noTarget");
      return "Zephyr · " + c.name + (state.zephyr.loaded ? " · " + t("casesCount", { n: state.zephyr.executions.length }) : "");
    }
    return state.confluence ? "Confluence · " + state.confluence.title : t("noTarget");
  }

  function checkedCases() {
    return state.cases.filter(function (c) { return c.include && c.files.some(function (f) { return f.checked; }); });
  }

  function renderBar() {
    var children = [h("span", { class: "title", text: t("title") })];
    if (state.root) {
      children.push(
        h("button", { class: "chip", title: state.root.path + "\n" + t("changeRoot"), onclick: function () { UI.step(pickRoot); } },
          [UI.icon("folder"), h("span", { text: state.root.path })]),
        h("button", { class: "chip", title: t("targetHint"), onclick: function () { show(TARGET); } }, [UI.icon("target"), h("span", { text: targetText() })]));
    }
    children.push(h("span", { class: "grow" }));
    if (state.root) {
      var n = checkedCases().length;
      children.push(
        h("button", { class: "ghost icon-only", title: t("refresh"), "aria-label": t("refresh"), onclick: function () { UI.step(async function () { await scanCases(); redraw(); }); } }, [UI.icon("refresh")]),
        h("button", { class: "primary", disabled: !n, onclick: function () { UI.step(function () { return upload(checkedCases()); }); } }, [UI.icon("upload"), t("uploadChecked", { n: n })]));
    }
    UI.fill($("bar"), children);
  }

  function show(what) {
    state.open = what;
    renderSide();
    renderMain();
    $("main").querySelector(".content").scrollTop = 0;
    // The defects are read the first time the retests are looked at.
    if (what === RETEST && !state.retest.checked && retestCandidates().length) {
      UI.step(async function () { await checkRetests(); redraw(); });
    }
  }

  function statusPill(c) {
    if (c.problem) return h("span", { class: "pill bad", text: t("problem") });
    if (c.done) return h("span", { class: "pill", text: c.done });
    if (c.uploaded) return h("span", { class: "pill ok", text: t("uploaded") });
    return h("span", { class: "pill" + (c.status === "fail" ? " bad" : c.status === "blocked" ? " warn" : ""), text: t(c.status) });
  }

  function renderSide() {
    var list = [];
    list.push(h("button", { class: "item" + (state.open === TARGET ? " on" : ""), onclick: function () { show(TARGET); } }, [
      UI.icon("target"),
      h("span", { class: "text" }, [h("span", { class: "name", text: t("target") }), h("span", { class: "sub", text: targetText() })]),
    ]));
    if (state.settings.target === "zephyr") {
      list.push(h("button", { class: "item" + (state.open === RETEST ? " on" : ""), onclick: function () { show(RETEST); } }, [
        UI.icon("retest"),
        h("span", { class: "text" }, [h("span", { class: "name", text: t("retests") }), h("span", { class: "sub", text: retestSub() })]),
      ]));
    }
    var all = state.cases.length && state.cases.every(function (c) { return c.include; });
    list.push(h("div", { class: "group" }, [
      h("span", { class: "grow", text: t("withEvidence", { n: state.cases.length }) }),
      state.cases.length ? h("label", { class: "check", title: t("checkAll") }, [
        h("input", { type: "checkbox", checked: all, "aria-label": t("checkAll"), onchange: function (e) {
          state.cases.forEach(function (c) { c.include = e.target.checked; });
          redraw();
        } }),
      ]) : null,
    ]));
    if (state.several.length) list.push(h("p", { class: "notice bad", text: t("several", { names: state.several.join(", ") }) }));
    if (!state.cases.length) list.push(h("p", { class: "muted", style: "padding: 4px 8px; font-size: 13px", text: t("noCases") }));
    var knownTarget = known();
    state.cases.forEach(function (c) {
      var words = wordsOf(c.id);
      var inTarget = !knownTarget || summaryOf(c.id) !== null;
      list.push(h("div", {
        class: "item" + (state.open === c.id ? " on" : ""), role: "button", tabindex: "0",
        onclick: function (e) { if (e.target.tagName !== "INPUT") show(c.id); },
        onkeydown: function (e) { if (e.key === "Enter") show(c.id); },
      }, [
        h("input", { type: "checkbox", checked: c.include, title: t("include"), "aria-label": t("include"), onchange: function (e) { c.include = e.target.checked; renderBar(); renderSide(); } }),
        h("span", { class: "text" }, [
          h("span", { class: "name", text: c.id }),
          h("span", { class: inTarget ? "sub" : "sub bad", text: inTarget ? words || t("files", { n: c.files.length }) : t("notInTarget") }),
        ]),
        statusPill(c),
      ]));
    });
    var missing = missingCases();
    if (missing.length) {
      list.push(h("div", { class: "group", text: t("noEvidence", { n: missing.length }) }));
      missing.forEach(function (e) {
        var key = "missing:" + e.key;
        list.push(h("button", { class: "item faint" + (state.open === key ? " on" : ""), onclick: function () { show(key); } }, [
          h("span", { class: "text" }, [h("span", { class: "name", text: e.key }), e.summary ? h("span", { class: "sub", text: e.summary }) : null]),
        ]));
      });
    }
    UI.fill($("side"), [h("div", { class: "list" }, list)]);
  }

  function renderMain() {
    var keep = $("main").querySelector(".content");
    var scroll = keep ? keep.scrollTop : 0;
    var c = caseOf(state.open);
    var parts = state.open === TARGET ? targetPane() : state.open === RETEST ? retestPane() : c ? casePane(c) : missingPane(state.open.replace(/^missing:/, ""));
    UI.fill($("main"), parts);
    var content = $("main").querySelector(".content");
    if (content) content.scrollTop = scroll;
  }

  function head(title, sub, buttons) {
    return h("div", { class: "head" }, [h("div", { class: "heading" }, [h("h2", { text: title }), sub ? h("span", { class: "sub", text: sub }) : null])].concat(buttons || []));
  }

  function columnSelect(value, cells, allowNone, onchange) {
    var options = (allowNone ? [UI.option("-1", t("none"), value < 0)] : []).concat(cells.map(function (c, i) {
      return UI.option(String(i), (i + 1) + ". " + (c.text || "—").slice(0, 30), i === value);
    }));
    return h("select", { onchange: onchange }, options);
  }

  function targetPane() {
    var s = state.settings;
    var choose = function (target) {
      return function () { s.target = target; save(); redraw(); };
    };
    var where;
    if (s.target === "zephyr") {
      var z = s.zephyr;
      where = h("div", { class: "fields" }, [
        h("label", { for: "project", text: t("project") }),
        h("div", { class: "row" }, [
          h("input", { id: "project", type: "text", value: z.project, placeholder: "DEMO", style: "max-width: 160px", onchange: function (e) { z.project = e.target.value.trim().toUpperCase(); save(); } }),
          h("button", { onclick: function () {
            z.project = ($("project").value || "").trim().toUpperCase();
            UI.step(async function () { await loadVersions(); redraw(); });
          } }, [t("findCycles")]),
        ]),
        h("label", { text: t("version") }),
        h("select", { disabled: !state.zephyr.versions.length, onchange: function (e) {
          z.versionId = e.target.value;
          UI.step(async function () { await loadCycles(); redraw(); });
        } }, [UI.option("-1", t("unscheduled"), z.versionId === "-1")].concat(state.zephyr.versions.map(function (v) { return UI.option(v.id, v.name, v.id === z.versionId); }))),
        h("label", { text: t("cycle") }),
        h("select", { disabled: !state.zephyr.cycles.length, onchange: function (e) {
          // The cases loaded were the old cycle's: an upload must not reach them.
          z.cycleId = e.target.value;
          state.zephyr.executions = [];
          state.zephyr.loaded = false;
          save();
          redraw();
        } }, state.zephyr.cycles.map(function (c) { return UI.option(c.id, c.name, c.id === z.cycleId); })),
        h("span", {}),
        h("div", { class: "row" }, [
          h("button", { class: "primary", disabled: !z.cycleId || !state.zephyr.cycles.length, onclick: function () {
            UI.step(async function () {
              await loadExecutions();
              UI.say(t("executions", { n: state.zephyr.executions.length }));
              redraw();
            });
          } }, [t("loadCycle")]),
          state.zephyr.loaded ? h("span", { class: "muted", text: t("executions", { n: state.zephyr.executions.length }) }) : null,
        ]),
      ]);
    } else {
      var page = state.confluence, ps = pageSettings();
      var table = page && page.tables[ps.table];
      var header = table && table.rows[0] ? table.rows[0].cells : [];
      var setCol = function (key) { return function (e) { ps[key] = Number(e.target.value); save(); redraw(); }; };
      var fields = [
        h("label", { for: "pageUrl", text: t("pageUrl") }),
        h("div", { class: "row" }, [
          h("input", { id: "pageUrl", type: "text", value: s.confluence.url, placeholder: "https://…/pages/viewpage.action?pageId=…" }),
          h("button", { class: "primary", onclick: function () {
            var ref = $("pageUrl").value;
            UI.step(async function () {
              await loadPage(ref);
              UI.say(t("pageRead", { title: state.confluence.title, n: state.confluence.tables.length }));
              redraw();
            });
          } }, [t("readPage")]),
        ]),
      ];
      if (page) {
        fields.push(h("label", { text: t("table") }), h("select", { onchange: function (e) {
          ps.table = Number(e.target.value);
          ps.statusCol = ps.evidenceCol = -1;
          ps.idCol = 0;
          guess(ps);
          save();
          redraw();
        } }, page.tables.map(function (tb, i) {
          var cells = tb.rows[0] ? tb.rows[0].cells.map(function (c) { return c.text; }).join(" | ") : "";
          return UI.option(String(i), (i + 1) + ". " + cells.slice(0, 60) + " (" + t("rows", { n: tb.rows.length - 1 }) + ")", i === ps.table);
        })));
      }
      if (table) {
        fields.push(
          h("label", { text: t("idColumn") }), columnSelect(ps.idCol, header, false, setCol("idCol")),
          h("label", { text: t("statusColumn") }), columnSelect(ps.statusCol, header, true, setCol("statusCol")),
          h("label", { text: t("evidenceColumn") }), columnSelect(ps.evidenceCol, header, true, setCol("evidenceCol")),
          h("label", { text: t("words") }),
          h("div", { class: "row" }, ["pass", "fail", "blocked"].map(function (k) {
            return h("input", { type: "text", value: ps.words[k], title: t(k), "aria-label": t(k), style: "width: 110px", onchange: function (e) { ps.words[k] = e.target.value.trim() || ps.words[k]; save(); } });
          })));
      }
      where = h("div", { class: "fields" }, fields);
    }
    var missing = missingCases();
    return [
      head(t("target"), t("targetSub")),
      h("div", { class: "content" }, [
        h("div", { class: "section" }, [
          h("div", { class: "seg", style: "margin-bottom: 14px" }, [
            h("button", { class: s.target === "zephyr" ? "on" : "", onclick: choose("zephyr") }, [t("zephyr")]),
            h("button", { class: s.target === "confluence" ? "on" : "", onclick: choose("confluence") }, [t("confluence")]),
          ]),
          where,
        ]),
        h("div", { class: "section stack" }, [
          h("h3", { text: t("beforeUpload") }),
          h("label", { class: "check" }, [h("input", { type: "checkbox", checked: s.review, onchange: function (e) { s.review = e.target.checked; save(); redraw(); } }), t("review")]),
          s.target === "zephyr" ? h("label", { class: "check" }, [h("input", { type: "checkbox", checked: s.attachIssue, onchange: function (e) { s.attachIssue = e.target.checked; save(); } }), t("attachIssue")]) : null,
        ]),
        h("div", { class: "section" }, [
          h("h3", { text: t("caseFolders") }),
          h("p", { text: known() ? t("caseFoldersText", { n: missing.filter(function (e) { return !E.folderOf(state.folders, e.key); }).length }) : t("caseFoldersLater") }),
          h("button", { disabled: !missing.some(function (e) { return !E.folderOf(state.folders, e.key); }), onclick: function () {
            UI.step(async function () { await makeCaseFolders(missingCases()); redraw(); });
          } }, [UI.icon("plus"), t("makeFolders")]),
        ]),
      ]),
    ];
  }

  // The retests in a few words, under the list's item.
  function retestSub() {
    if (!state.zephyr.loaded) return t("retestsLater");
    var list = retestCandidates();
    if (!state.retest.checked) return t("casesCount", { n: list.length });
    return t("retestsCount", { n: list.length, m: list.filter(retestReady).length });
  }

  // When a case was run, in Hong Kong time: 2026-12-08 10:15.
  function hkWhen(ms) {
    var d = new Date(ms), day = E.hkDay(d);
    return day.slice(0, 4) + "-" + day.slice(4, 6) + "-" + day.slice(6) + " " + E.hkTime(d).slice(0, 5);
  }

  function retestPane() {
    var s = state.settings;
    var list = retestCandidates(), ready = list.filter(retestReady);
    var buttons = [];
    var body;
    if (s.target !== "zephyr" || !state.zephyr.loaded) {
      body = [UI.empty("retest", t("retestNeedCycleTitle"), t("retestNeedCycle"), [
        h("button", { onclick: function () { show(TARGET); } }, [UI.icon("target"), t("target")]),
      ])];
    } else {
      if (list.length) {
        buttons.push(
          h("button", { class: "ghost icon-only", title: t("retestCheck"), "aria-label": t("retestCheck"), onclick: function () {
            UI.step(async function () { await checkRetests(); redraw(); });
          } }, [UI.icon("refresh")]),
          h("button", { class: "primary", disabled: !ready.length, onclick: function () { UI.step(function () { return syncChosen(ready); }); } },
            [UI.icon("retest"), t("retestSyncAll", { n: ready.length })]));
      }
      body = [
        h("div", { class: "section stack" }, [
          h("p", { class: "muted", style: "margin: 0", text: t("retestText") }),
          h("div", { class: "fields" }, [
            h("label", { for: "retestStatuses", text: t("retestStatuses") }),
            h("input", { id: "retestStatuses", type: "text", value: s.retestStatuses, placeholder: DONE_STATUSES, onchange: function (e) {
              s.retestStatuses = e.target.value.trim() || DONE_STATUSES;
              save();
              // Which change was the fix depends on the statuses: the evidence is found again.
              UI.step(async function () { await checkRetests(); redraw(); });
            } }),
          ]),
        ]),
        list.length ? null : h("p", { class: "muted", text: t("retestNone") }),
      ].concat(list.map(retestCard));
    }
    return [head(t("retests"), t("retestsSub"), buttons), h("div", { class: "content" }, body)];
  }

  function retestCard(e) {
    var item = state.retest.items[e.key] || {};
    var kind = U.retestKind(e);
    var evidence = item.evidence || [];
    var big = evidence.length - usable(evidence).length;
    var pill;
    if (item.problem) pill = h("span", { class: "pill bad", text: t("problem") });
    else if (item.done) pill = h("span", { class: "pill", text: item.done });
    else if (item.synced) pill = h("span", { class: "pill ok", text: t("retestSynced", { status: item.synced }) });
    else if (!item.defects) pill = h("span", { class: "pill", text: t("retestUnchecked") });
    else if (retestReady(e)) pill = h("span", { class: "pill ok", text: t("retestReady") });
    else pill = h("span", { class: "pill warn", text: t("retestWaitingShort") });
    var note = null;
    if (item.problem) {
      note = h("p", { class: "notice bad", text: item.problem });
    } else if (item.defects && !item.synced && kind === "fail" && U.defectsDone(item.defects, state.settings.retestStatuses) && !usable(evidence).length) {
      note = h("p", { class: "notice warn", text: t("retestNoEvidence") });
    }
    var when = e.executedOn ? " · " + t("retestRunAt", { time: hkWhen(e.executedOn) }) : "";
    return h("div", { class: "section stack" }, [
      h("div", { class: "row" }, [
        h("strong", { text: e.key }),
        h("span", { class: "grow muted", text: e.summary }),
        pill,
      ]),
      h("span", { class: "muted", text: t("retestFromTo", { from: e.status, to: U.retestStatus(kind) }) + when }),
      h("ul", { style: "margin: 0; padding-left: 20px" }, (item.defects || e.defects).map(function (d) {
        var done = U.defectDone(d, state.settings.retestStatuses);
        return h("li", {}, [
          h("strong", { text: d.key }), " · ",
          h("span", { class: done ? "ok" : "warn", text: d.status || "?" }),
          d.summary ? h("span", { class: "muted", text: " · " + d.summary }) : null,
        ]);
      })),
      item.defects ? h("span", { text: evidence.length ? t("retestEvidence", { n: evidence.length, list: evidence.map(function (a) { return a.name; }).join(", ") }) : t("retestNoNew") }) : null,
      big ? h("span", { class: "bad", text: t("retestTooBig", { n: big }) }) : null,
      note,
      h("div", { class: "row" }, [
        h("button", { disabled: !retestReady(e), onclick: function () { UI.step(function () { return syncChosen([e]); }); } }, [UI.icon("upload"), t("retestSync")]),
      ]),
    ]);
  }

  function casePane(c) {
    var words = wordsOf(c.id);
    var big = function (f) { return f.size > LIMIT; };
    var fileRows = c.files.map(function (f) {
      var mini = E.thumb(state.root, f.dir, f);
      mini.classList.add("mini");
      mini.addEventListener("click", function () { if (f.kind !== "zip") E.url(state.root, f.dir, f).then(function (u) { UI.view(u, f.kind, f.name); }); });
      return h("div", { class: "file-row" }, [
        h("input", { type: "checkbox", checked: f.checked, "aria-label": f.name, onchange: function (e) { f.checked = e.target.checked; renderBar(); } }),
        mini,
        h("span", { class: "text" }, [h("span", { class: "name", text: f.name, title: f.name }), h("span", { class: "sub", text: f.dir === INBOX ? t("inbox") : f.dir || t("topFolder") })]),
        h("span", { class: big(f) ? "bad nowrap" : "muted nowrap", text: UI.sizeText(f.size) + (big(f) ? " · " + t("over20") : "") }),
      ]);
    });
    var checks = h("textarea", { class: "checks", rows: "4", placeholder: t("checks"), onchange: function (e) { c.checks = e.target.value; } });
    checks.value = c.checks;
    var result = null;
    if (c.review) {
      result = h("div", { class: "review" }, [
        h("strong", { class: c.review.ok ? "ok" : "bad", text: c.review.ok ? t("allCovered") : c.review.summary || t("someMissing") }),
        c.review.covered.length ? h("ul", {}, c.review.covered.map(function (x) { return h("li", { text: x }); })) : null,
        c.review.missing.length || c.review.unclear.length ? h("ul", {}, c.review.missing.concat(c.review.unclear).map(function (x) { return h("li", { class: "bad", text: x }); })) : null,
      ]);
    }
    var outside = known() && summaryOf(c.id) === null;
    return [
      head(c.id, outside ? t("notInTarget") + (words ? " · " + words : "") : words, [
        h("button", { class: "primary", onclick: function () { UI.step(function () { return upload([c]); }); } }, [UI.icon("upload"), t("upload")]),
      ]),
      h("div", { class: "content" }, [
        c.problem ? h("p", { class: "notice bad", text: c.problem }) : c.uploaded ? h("p", { class: "notice", text: t("uploadedAs", { status: t(c.status) }) }) : c.done ? h("p", { class: "notice", text: c.done }) : null,
        h("div", { class: "section" }, [h("h3", { text: t("evidence") }), h("p", { text: t("evidenceText") })].concat(fileRows)),
        h("div", { class: "section" }, [
          h("h3", { text: t("result") }),
          h("div", { class: "row" }, [
            h("div", { class: "seg" }, ["pass", "fail", "blocked"].map(function (s) {
              return h("button", { class: c.status === s ? "on" : "", onclick: function () { c.status = s; redraw(); } }, [t(s)]);
            })),
            c.status !== "pass" ? h("label", { class: "check" }, [
              t("defect"),
              h("input", { type: "text", value: c.defect, placeholder: "BUG-123", style: "width: 160px", onchange: function (e) { c.defect = e.target.value; } }),
            ]) : null,
          ]),
        ]),
        state.settings.review ? h("div", { class: "section stack" }, [
          h("h3", { text: t("review") }),
          h("p", { class: "muted", style: "margin: 0", text: t("reviewText") }),
          checks,
          h("div", { class: "row" }, [
            h("button", { onclick: function () { UI.step(async function () { await loadChecks(c); renderMain(); }); } }, [t("checksLoad")]),
            h("button", { onclick: function () { UI.step(async function () { c.checks = checks.value; await review(c); redraw(); }); } }, [t("reviewNow")]),
          ]),
          result,
        ]) : null,
      ]),
    ];
  }

  function missingPane(id) {
    var e = targetCases().filter(function (x) { return x.key === id; })[0] || { key: id, summary: "" };
    var folder = E.folderOf(state.folders, id);
    return [
      head(id, e.summary),
      h("div", { class: "content" }, [
        UI.empty("folder", t("noEvidenceTitle"), folder ? t("noEvidenceInFolder", { folder: folder }) : t("noEvidenceText"), folder ? [] : [
          h("button", { onclick: function () { UI.step(async function () { await makeCaseFolders([e]); redraw(); }); } }, [UI.icon("plus"), t("makeFolder")]),
        ]),
      ]),
    ];
  }

  // ---- start -------------------------------------------------------------------------------

  // Every few seconds, while nothing else runs and nothing is being typed:
  // the evidence the other two apps made meanwhile.
  function typing() {
    var el = document.activeElement;
    return Boolean(el && /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName) && el.type !== "checkbox");
  }

  function tick() {
    if (typing() || !state.root) return;
    UI.between(async function () {
      // What was found is drawn now, or at the next tick that finds the member not typing.
      if (!(await scanCases())) return;
      if (typing()) state.signature = "";
      else redraw();
    });
  }

  async function start() {
    var info = await spark.ready;
    state.lang = spark.context.language || "en";
    var saved = await spark.storage.get("settings");
    if (saved && typeof saved === "object") Object.keys(saved).forEach(function (k) { state.settings[k] = saved[k]; });
    if (info.scheduled) return runTask(info.scheduled);
    spark.onContext(function (ctx) { state.lang = ctx.language; render(); });
    try {
      state.root = (info.permissions || []).indexOf("files") >= 0 ? await E.find(state.settings.rootId) : null;
      if (state.root) await scanCases();
    } catch (err) {
      state.root = null;
    }
    render();
    setInterval(tick, 5000);
    // Where the member uploaded last time, read again for the cases it has, as a step:
    // a click meanwhile is told to wait.
    var s = state.settings;
    if (!(s.target === "confluence" && s.confluence.url) && !(s.target === "zephyr" && s.zephyr.project)) return;
    UI.step(async function () {
      UI.say(t("reading", { target: s.target === "zephyr" ? "Zephyr" : "Confluence" }), "progress");
      try {
        if (s.target === "confluence") {
          await loadPage(s.confluence.url);
        } else {
          var cycleId = s.zephyr.cycleId;
          await loadVersions();
          if (cycleId && s.zephyr.cycleId === cycleId) await loadExecutions();
        }
      } catch (err) {
        // Read again when the member asks; the pane says what is not loaded.
      }
      UI.say("");
      if (state.root && known() && state.cases.length && state.open === TARGET) state.open = state.cases[0].id;
      render();
    });
  }

  start().catch(function (err) { UI.say(t("failed", { error: UI.message(err) }), "bad"); });
})();
