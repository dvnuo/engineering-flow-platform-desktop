/* app.js: Stitch and compress. Works on the evidence folder that Phone
   screenshots fills: stitches a case's pictures side by side at full size,
   zips files, compresses a recording under 20 MB, renames files by a rule,
   and saves a copy anywhere. What it makes is named after the case folder,
   so that Upload evidence finds it by the case's Jira ID. */
(function () {
  "use strict";
  var E = window.Evidence, UI = window.UI, T = window.AppText, S = window.StitchLogic, M = window.StitchMedia;
  var h = UI.h, INBOX = E.INBOX, LIMIT = E.LIMIT;

  var state = {
    lang: "en",
    settings: { rootId: "", perRow: 15, format: "png", rule: "{folder}_{nn}" },
    root: null,
    inboxCount: 0,
    folders: [], // [{name, count}]
    current: INBOX,
    files: [],
    signature: "",
    selected: [],
  };

  function t(key, vars) { return T.t(state.lang, key, vars); }
  UI.words(t);
  var $ = function (id) { return document.getElementById(id); };

  async function save() { await spark.storage.set("settings", state.settings); }

  function label(dir) { return dir === INBOX ? t("inbox") : dir; }

  // ---- the evidence folder -------------------------------------------------------------

  async function pickRoot() {
    var folder = await E.pick(t("pickRoot"));
    if (!folder) return;
    state.root = folder;
    state.settings.rootId = folder.id;
    await save();
    state.current = INBOX;
    state.selected = [];
    await reload();
  }

  async function refreshFolders() {
    state.inboxCount = (await E.media(state.root, INBOX)).length;
    state.folders = await E.caseFolders(state.root, true);
    if (state.current !== INBOX && !state.folders.some(function (f) { return f.name === state.current; })) {
      state.current = INBOX;
      state.selected = [];
    }
  }

  async function refreshFiles(force) {
    if (!state.root) return false;
    var dir = state.current;
    var files = await E.media(state.root, dir);
    if (state.current !== dir) return false;
    var signature = dir + "|" + files.map(function (f) { return f.name + ":" + f.size + ":" + f.modified; }).join("|");
    if (!force && signature === state.signature) return false;
    state.signature = signature;
    state.files = files;
    if (dir === INBOX) state.inboxCount = files.length;
    state.folders.forEach(function (f) { if (f.name === dir) f.count = files.length; });
    var names = files.map(function (f) { return f.name; });
    state.selected = state.selected.filter(function (n) { return names.indexOf(n) >= 0; });
    return true;
  }

  async function reload() {
    await refreshFolders();
    await refreshFiles(true);
    render();
  }

  async function open(dir) {
    state.current = dir;
    state.selected = [];
    await refreshFiles(true);
    render();
    $("main").querySelector(".content").scrollTop = 0;
  }

  // ---- what is made from the selected files ---------------------------------------------

  // The selected files, in the order they were selected: a stitch's order.
  function selectedFiles() {
    return state.selected.map(function (n) {
      return state.files.filter(function (f) { return f.name === n; })[0];
    }).filter(Boolean);
  }

  async function freeName(name) {
    var there = (await E.list(state.root, state.current)).map(function (e) { return e.name; });
    return E.uniqueNames([name], there)[0];
  }

  // Asks for the name of what is made, with ext as its extension.
  async function askName(title, ext) {
    var first = selectedFiles()[0];
    var name = await UI.ask(t("nameAsk"), { title: title, input: S.outputName(state.current, first && first.name, ext), yes: t("make"), keepExtension: true });
    name = E.safeName(name || "");
    if (!name) return "";
    if (E.extension(name) !== ext) name = E.stem(name) + "." + ext;
    return freeName(name);
  }

  async function stitchSelected() {
    var pictures = selectedFiles().filter(function (f) { return f.kind === "picture"; });
    if (!pictures.length) throw new Error(t("needPictures"));
    var ext = state.settings.format === "jpeg" ? "jpg" : "png";
    var name = await askName(t("stitchTitle", { n: pictures.length }), ext);
    if (!name) return;
    UI.say(t("working"), "progress");
    var urls = [];
    for (var i = 0; i < pictures.length; i++) urls.push(await E.url(state.root, state.current, pictures[i]));
    var out = await M.stitch(urls, state.settings.perRow, state.settings.format);
    if (out.blob.size > LIMIT) throw new Error(t("tooBig", { name: name }));
    await spark.files.writeBase64(state.root.id, E.rel(state.current, name), await M.blobToBase64(out.blob));
    state.selected = [name];
    UI.say(out.scale < 1 ? t("stitchedSmaller", { name: name, w: out.width, h: out.height, p: Math.round(out.scale * 100) })
      : t("stitched", { name: name, w: out.width, h: out.height }));
  }

  async function zipSelected() {
    var files = selectedFiles();
    if (!files.length) return;
    var total = files.reduce(function (a, f) { return a + f.size; }, 0);
    if (total > LIMIT) throw new Error(t("zipTooBig"));
    var name = await askName(t("zipTitle", { n: files.length }), "zip");
    if (!name) return;
    UI.say(t("working"), "progress");
    var entries = [];
    for (var i = 0; i < files.length; i++) {
      var data = await spark.files.readBase64(state.root.id, E.rel(state.current, files[i].name));
      entries.push({ name: files[i].name, data: Uint8Array.from(atob(data), function (c) { return c.charCodeAt(0); }), modified: files[i].modified });
    }
    var bytes = S.zip(entries);
    await spark.files.writeBase64(state.root.id, E.rel(state.current, name), await M.bytesToBase64(bytes));
    state.selected = [name];
    UI.say(t("zipped", { name: name, size: UI.sizeText(bytes.length) }));
  }

  async function compressSelected() {
    var files = selectedFiles();
    if (files.length !== 1 || files[0].kind !== "video") throw new Error(t("needVideo"));
    var f = files[0];
    if (f.size <= LIMIT) {
      UI.say(t("compressSmall", { name: f.name }));
      return;
    }
    var name = await freeName(E.stem(f.name) + " (compressed).mp4");
    var url = await E.url(state.root, state.current, f);
    var bytes;
    try {
      bytes = await M.compressVideo(url, LIMIT - 512 * 1024, function (p) {
        UI.say(t("compressing", { name: f.name, p: Math.round(p * 100) }), "progress");
      });
    } catch (err) {
      throw new Error(t("compressFailed", { error: UI.message(err) }));
    }
    await spark.files.writeBase64(state.root.id, E.rel(state.current, name), await M.bytesToBase64(bytes));
    state.selected = [name];
    UI.say(t("compressed", { name: name, size: UI.sizeText(bytes.length) }));
  }

  async function renameOne() {
    var f = selectedFiles()[0];
    if (!f || state.selected.length !== 1) return;
    var name = await UI.ask("", { title: t("rename"), input: f.name, yes: t("rename"), keepExtension: true });
    name = E.safeName(name || "");
    if (!name || name === f.name) return;
    if (E.extension(f.name) && E.extension(name) !== E.extension(f.name)) name += "." + E.extension(f.name);
    await spark.files.move(state.root.id, E.rel(state.current, f.name), E.rel(state.current, name));
    state.selected = [name];
  }

  async function saveCopy() {
    var f = selectedFiles()[0];
    if (!f || state.selected.length !== 1) return;
    if (f.size > LIMIT) throw new Error(t("tooBigToSave", { name: f.name }));
    var data = await spark.files.readBase64(state.root.id, E.rel(state.current, f.name));
    var r = await spark.files.save(f.name, data, { as: "base64" });
    if (r && r.saved) UI.say(t("saved", { name: r.name || f.name }));
  }

  // Renames the files of this case folder, or of every one, by a rule.
  async function renameByRule() {
    var here = state.current !== INBOX && E.jiraIds(state.current).length > 0;
    var answer = await UI.ask(t("ruleAsk"), {
      title: t("ruleTitle"), input: state.settings.rule,
      // The last is the main one, which Enter picks: the folder open, when one is.
      choices: [{ value: "all", text: t("ruleAll") }].concat(here ? [{ value: "here", text: t("ruleHere") }] : []),
    });
    if (!answer) return;
    var rule = answer.text.trim() || "{folder}_{nn}";
    state.settings.rule = rule;
    await save();
    var folders = answer.choice === "here" ? [state.current] : state.folders.map(function (f) { return f.name; });
    var plan = [];
    for (var i = 0; i < folders.length; i++) {
      S.renamePlan(rule, folders[i], await E.list(state.root, folders[i])).forEach(function (p) {
        plan.push({ folder: folders[i], from: p.from, to: p.to });
      });
    }
    if (!plan.length) {
      UI.say(t("ruleNothing"));
      return;
    }
    var preview = plan.slice(0, 8).map(function (p) { return p.from + "  →  " + p.to; }).join("\n") + (plan.length > 8 ? "\n…" : "");
    if (!(await UI.ask(preview, { title: t("rulePreview", { n: plan.length }), yes: t("rename") }))) return;
    // Through names of their own first, so that no rename lands on a name another still has.
    // When a move fails, the files still under those names get their old ones back.
    var held = [];
    try {
      for (var j = 0; j < plan.length; j++) {
        plan[j].temp = ".renaming-" + j + "-" + plan[j].from;
        await spark.files.move(state.root.id, E.rel(plan[j].folder, plan[j].from), E.rel(plan[j].folder, plan[j].temp));
        held.push(plan[j]);
      }
      while (held.length) {
        await spark.files.move(state.root.id, E.rel(held[0].folder, held[0].temp), E.rel(held[0].folder, held[0].to));
        held.shift();
      }
    } catch (err) {
      for (var k = 0; k < held.length; k++) {
        await spark.files.move(state.root.id, E.rel(held[k].folder, held[k].temp), E.rel(held[k].folder, held[k].from)).catch(function () {});
      }
      throw err;
    }
    state.selected = [];
    UI.say(t("renamed", { n: plan.length }));
  }

  function toggle(name, range) {
    var at = state.selected.indexOf(name);
    if (range && state.selected.length) {
      var names = state.files.map(function (f) { return f.name; });
      var from = names.indexOf(state.selected[state.selected.length - 1]), to = names.indexOf(name);
      // In the order the range runs: the order they are stitched in.
      var way = from <= to ? 1 : -1;
      for (var i = from; i !== to + way; i += way) if (state.selected.indexOf(names[i]) < 0) state.selected.push(names[i]);
    } else if (at >= 0) {
      state.selected.splice(at, 1);
    } else {
      state.selected.push(name);
    }
    renderMain();
  }

  function selectAll(on) {
    state.selected = on ? state.files.map(function (f) { return f.name; }) : [];
    renderMain();
  }

  // ---- drawing ---------------------------------------------------------------------------

  function render() {
    renderBar();
    var ready = Boolean(state.root);
    $("split").hidden = !ready;
    $("welcome").hidden = ready;
    if (!ready) {
      UI.fill($("welcome"), [UI.empty("stitch", t("welcomeTitle"), t("welcomeText"), [
        h("button", { class: "primary", text: t("pickRoot"), onclick: function () { UI.step(pickRoot); } }),
      ])]);
      return;
    }
    renderSide();
    renderMain();
  }

  function renderBar() {
    var children = [h("span", { class: "title", text: t("title") })];
    if (state.root) {
      children.push(h("button", { class: "chip", title: state.root.path + "\n" + t("changeRoot"), onclick: function () { UI.step(pickRoot); } },
        [UI.icon("folder"), h("span", { text: state.root.path })]));
    }
    children.push(h("span", { class: "grow" }));
    if (state.root) {
      children.push(h("button", { class: "ghost", title: t("ruleHint"), onclick: function () { UI.step(async function () { await renameByRule(); await reload(); }); } }, [t("ruleTitle") + "…"]));
      children.push(h("button", { class: "ghost icon-only", title: t("refresh"), "aria-label": t("refresh"), onclick: function () { UI.step(reload); } }, [UI.icon("refresh")]));
    }
    UI.fill($("bar"), children);
  }

  function folderItem(dir, count) {
    var ids = dir === INBOX ? [] : E.jiraIds(dir);
    var name = dir === INBOX ? t("inbox") : ids.length ? ids[0] : dir;
    var sub = ids.length ? dir.split(ids[0]).map(function (s) { return s.replace(/^[\s_\-–:]+|[\s_\-–:]+$/g, ""); }).filter(Boolean).join(" ") : "";
    return h("button", { class: "item" + (state.current === dir ? " on" : ""), title: label(dir), onclick: function () { UI.step(function () { return open(dir); }); } }, [
      UI.icon(dir === INBOX ? "inbox" : "folder"),
      h("span", { class: "text" }, [h("span", { class: "name", text: name }), sub ? h("span", { class: "sub", text: sub }) : null]),
      h("span", { class: "count", text: String(count) }),
    ]);
  }

  function renderSide() {
    var list = [h("div", { class: "group", text: t("caseFolders") })];
    if (state.folders.length) state.folders.forEach(function (f) { list.push(folderItem(f.name, f.count)); });
    else list.push(h("p", { class: "muted", style: "padding: 4px 8px; font-size: 13px", text: t("noFolders") }));
    list.push(h("div", { class: "group", text: t("other") }), folderItem(INBOX, state.inboxCount));
    UI.fill($("side"), [h("div", { class: "list" }, list)]);
  }

  function tile(f) {
    var dir = state.current;
    var order = state.selected.indexOf(f.name);
    return h("figure", {
      class: order >= 0 ? "tile on" : "tile", title: f.name + "\n" + t("tileHint"), tabindex: "0",
      onclick: function (e) { toggle(f.name, e.shiftKey); },
      ondblclick: function () { E.url(state.root, dir, f).then(function (u) { UI.view(u, f.kind, f.name); }); },
      onkeydown: function (e) {
        if (e.key === " ") { e.preventDefault(); toggle(f.name, e.shiftKey); }
        if (e.key === "Enter") E.url(state.root, dir, f).then(function (u) { UI.view(u, f.kind, f.name); });
      },
    }, [
      E.thumb(state.root, dir, f),
      order >= 0 ? h("span", { class: "badge", text: String(order + 1) }) : null,
      f.kind !== "picture" ? h("span", { class: "kind", text: f.kind === "video" ? t("video") : "ZIP" }) : null,
      h("figcaption", {}, [
        h("span", { class: "label", text: f.name }),
        h("span", { class: f.size > LIMIT ? "meta bad" : "meta", text: UI.sizeText(f.size) }),
      ]),
    ]);
  }

  function renderMain() {
    var n = state.selected.length, all = state.files.length;
    var head = h("div", { class: "head" }, [
      h("div", { class: "heading" }, [h("h2", { text: label(state.current) }), h("span", { class: "sub", text: t("folderSub") })]),
      h("span", { class: "muted nowrap", text: t("files", { n: all }) }),
      all ? h("button", { class: "ghost small", text: n === all ? t("clearSelection") : t("selectAll"), onclick: function () { selectAll(n !== all); } }) : null,
    ]);
    var content = h("div", { class: "content" }, [
      all ? h("div", { class: "grid" }, state.files.map(tile)) : UI.empty("folder", t("folderEmpty"), t("folderEmptyText")),
    ]);
    var keep = $("main").querySelector(".content");
    var scroll = keep ? keep.scrollTop : 0;
    UI.fill($("main"), [head, content, all ? actions() : null]);
    content.scrollTop = scroll;
  }

  function actions() {
    var files = selectedFiles(), n = files.length;
    var pictures = files.filter(function (f) { return f.kind === "picture"; }).length;
    var oneVideo = n === 1 && files[0].kind === "video";
    var run = function (fn) {
      return function () { UI.step(async function () { await fn(); await reload(); }); };
    };
    return h("div", { class: "actions-bar" }, [
      h("strong", { class: "nowrap", text: n ? t("selected", { n: n }) : t("selectHint") }),
      h("span", { class: "grow" }),
      h("label", { class: "check muted", title: t("perRowHint") }, [
        t("perRow"),
        h("input", { type: "number", min: "1", max: "50", value: String(state.settings.perRow), onchange: function (e) {
          state.settings.perRow = Math.max(1, Math.min(50, Math.floor(Number(e.target.value)) || 15));
          e.target.value = String(state.settings.perRow);
          save();
        } }),
      ]),
      h("select", { "aria-label": t("format"), onchange: function (e) { state.settings.format = e.target.value; save(); } }, [
        UI.option("png", "PNG", state.settings.format !== "jpeg"), UI.option("jpeg", "JPEG", state.settings.format === "jpeg"),
      ]),
      h("button", { class: "primary", disabled: !pictures, title: t("stitchHint"), onclick: run(stitchSelected) }, [UI.icon("stitch"), t("stitch")]),
      h("span", { class: "divider" }),
      h("button", { disabled: !n, title: t("zipHint"), onclick: run(zipSelected) }, [t("zip")]),
      h("button", { disabled: !oneVideo, title: t("compressHint"), onclick: run(compressSelected) }, [t("compress")]),
      h("button", { disabled: n !== 1, onclick: run(renameOne) }, [t("rename")]),
      h("button", { disabled: n !== 1, title: t("saveHint"), onclick: function () { UI.step(saveCopy); } }, [UI.icon("download"), t("saveCopy")]),
    ]);
  }

  // ---- start -------------------------------------------------------------------------------

  // Every few seconds, while nothing else runs: new files in the folder
  // shown (Phone screenshots copies into it), and new folders.
  function tick() {
    if (!state.root) return;
    UI.between(async function () {
      // Every folder's count: the other apps change them too.
      var before = JSON.stringify([state.inboxCount, state.folders]);
      await refreshFolders();
      var changed = JSON.stringify([state.inboxCount, state.folders]) !== before;
      if ((await refreshFiles(false)) || changed) {
        renderSide();
        renderMain();
      }
    });
  }

  function onKey(e) {
    if (!state.root || UI.isBusy() || /^(INPUT|SELECT|TEXTAREA)$/.test(e.target.tagName)) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a") {
      e.preventDefault();
      selectAll(true);
    } else if (e.key === "Escape" && state.selected.length) {
      selectAll(false);
    }
  }

  async function start() {
    var info = await spark.ready;
    state.lang = spark.context.language || "en";
    spark.onContext(function (ctx) { state.lang = ctx.language; render(); });
    var saved = await spark.storage.get("settings");
    if (saved && typeof saved === "object") Object.keys(saved).forEach(function (k) { state.settings[k] = saved[k]; });
    try {
      state.root = (info.permissions || []).indexOf("files") >= 0 ? await E.find(state.settings.rootId) : null;
      if (state.root) {
        await refreshFolders();
        // The first case folder with files: the Inbox is where screenshots wait to be sorted.
        var first = state.folders.filter(function (f) { return f.count > 0; })[0];
        if (first) state.current = first.name;
        await refreshFiles(true);
      }
    } catch (err) {
      state.root = null;
    }
    render();
    document.addEventListener("keydown", onKey);
    setInterval(tick, 4000);
  }

  start().catch(function (err) { UI.say(t("failed", { error: UI.message(err) }), "bad"); });
})();
