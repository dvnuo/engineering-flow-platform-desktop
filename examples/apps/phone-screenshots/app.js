/* app.js: Phone screenshots. Copies a test run's screenshots and recordings
   from a phone (Android, HarmonyOS or iPhone) into the evidence folder's
   Inbox, and sorts them into a folder per case: by hand, or cut at the
   screenshots of the phone's home screen taken between one case and the next
   (split.js). Stitch and compress and Upload evidence take it from there. */
(function () {
  "use strict";
  var E = window.Evidence, UI = window.UI, T = window.AppText, S = window.Split;
  var h = UI.h, INBOX = E.INBOX;

  var state = {
    lang: "en",
    // homes: the home screens the member marked, [{hash, name}], the newest first.
    settings: { rootId: "", homes: [] },
    root: null,
    inboxCount: 0,
    folders: [], // [{name, count}]
    current: INBOX,
    files: [],
    signature: "",
    selected: [],
    phones: [],
    serial: "",
    noTools: false,
    autoPull: false,
    pulled: {},
    split: null, // the Inbox cut at its home screens, while the member checks it: {groups: [{files, to}], homes, unanswered}
  };
  var dragNames = null; // the files being dragged onto a folder

  function t(key, vars) { return T.t(state.lang, key, vars); }
  UI.words(t);
  var $ = function (id) { return document.getElementById(id); };

  async function save() { await spark.storage.set("settings", state.settings); }

  // What was copied from each phone, kept between openings: a picture moved
  // out of the Inbox is not copied again.
  async function savePulled() { await spark.storage.set("pulled", state.pulled); }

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

  // The files of the folder shown; true when they changed.
  async function refreshFiles(force) {
    if (!state.root) return false;
    var dir = state.current;
    var files = await E.media(state.root, dir);
    // Another folder was opened meanwhile: this listing is not of it.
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

  // ---- the phone -----------------------------------------------------------------------

  function phone() {
    return state.phones.filter(function (p) { return p.serial === state.serial; })[0] || null;
  }

  function usable() {
    var p = phone();
    return p && p.state === "device" ? p : null;
  }

  // A phone's name and kind, as the list of phones shows it.
  function phoneLabel(p) {
    var kind = t(p.platform === "harmony" ? "kindHarmony" : p.platform === "ios" ? "kindIPhone" : "kindAndroid");
    return p.state === "device" ? t("phoneKind", { model: p.model, kind: kind }) : t("phoneState", { model: p.model, state: p.state });
  }

  async function refreshPhones() {
    try {
      state.phones = await spark.device.phones();
      state.noTools = false;
    } catch (err) {
      state.phones = [];
      if (err.code === -32002) {
        state.noTools = true;
        return;
      }
      throw err;
    }
    if (!phone()) state.serial = state.phones.length ? state.phones[0].serial : "";
  }

  async function pullNew(quiet) {
    var p = usable();
    if (!p || !state.root) return 0;
    var media = await spark.device.media(p.serial);
    var fresh = media.filter(function (m) { return !state.pulled[p.serial + "|" + m.path + "|" + m.size]; });
    if (!fresh.length) {
      if (!quiet) UI.say(t("pulledNone"));
      return 0;
    }
    await spark.files.mkdir(state.root.id, INBOX);
    var got = await spark.device.pull(p.serial, fresh.map(function (m) { return m.path; }), state.root.id, INBOX);
    fresh.forEach(function (m) { state.pulled[p.serial + "|" + m.path + "|" + m.size] = true; });
    await savePulled();
    var copied = got.filter(function (g) { return !g.skipped; }).length;
    if (copied || !quiet) UI.say(t("pulled", { n: copied }));
    return copied;
  }

  async function clearPhone() {
    var p = usable();
    if (!p || p.canRemove === false) return;
    var media = await spark.device.media(p.serial);
    if (!media.length) {
      UI.say(t("clearPhoneNone"));
      return;
    }
    // Those never copied here are named: removing them loses them.
    var waiting = media.filter(function (m) { return !state.pulled[p.serial + "|" + m.path + "|" + m.size]; }).length;
    var text = t("clearPhoneAsk", { n: media.length, model: p.model }) + (waiting ? "\n\n" + t("clearPhoneWaiting", { n: waiting }) : "");
    if (!(await UI.ask(text, { title: t("clearPhoneTitle"), yes: t("clearPhoneYes"), danger: true }))) return;
    var removed = await spark.device.remove(p.serial, media.map(function (m) { return m.path; }));
    Object.keys(state.pulled).forEach(function (k) { if (k.indexOf(p.serial + "|") === 0) delete state.pulled[k]; });
    await savePulled();
    UI.say(t("cleared", { n: removed }));
  }

  async function screenshot() {
    var p = usable();
    if (!p || p.canScreenshot === false) return;
    var now = new Date();
    var name = "Screenshot_" + E.hkDay(now) + "-" + E.hkTime(now).split(":").join("") + "-" + String(now.getTime()).slice(-3) + ".png";
    await spark.files.mkdir(state.root.id, INBOX);
    var r = await spark.device.screenshot(p.serial, state.root.id, INBOX + "/" + name);
    UI.say(t("shot", { name: r.name }));
  }

  // ---- sorting ---------------------------------------------------------------------------

  async function moveTo(to, names) {
    var files = names.map(function (n) { return state.files.filter(function (f) { return f.name === n; })[0]; }).filter(Boolean);
    if (!files.length || to === state.current) return;
    var there = (await E.list(state.root, to).catch(function () { return []; })).map(function (e) { return e.name; });
    var out = E.uniqueNames(files.map(function (f) { return f.name; }), there);
    for (var i = 0; i < files.length; i++) {
      await spark.files.move(state.root.id, E.rel(state.current, files[i].name), E.rel(to, out[i]));
    }
    state.selected = [];
    UI.say(t("moved", { n: files.length, folder: label(to) }));
  }

  async function newCaseFolder() {
    var name = await UI.ask(t("newCaseAsk"), { title: t("newCase"), input: "", yes: t("create") });
    name = E.safeName(name || "");
    if (!name) return null;
    await spark.files.mkdir(state.root.id, name);
    return name;
  }

  async function renameOne() {
    var f = state.files.filter(function (x) { return x.name === state.selected[0]; })[0];
    if (!f || state.selected.length !== 1) return;
    var name = await UI.ask("", { title: t("rename"), input: f.name, yes: t("rename"), keepExtension: true });
    name = E.safeName(name || "");
    if (!name || name === f.name) return;
    if (E.extension(f.name) && E.extension(name) !== E.extension(f.name)) name += "." + E.extension(f.name);
    await spark.files.move(state.root.id, E.rel(state.current, f.name), E.rel(state.current, name));
    state.selected = [name];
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
    renderMain();
  }

  function selectAll(on) {
    state.selected = on ? state.files.map(function (f) { return f.name; }) : [];
    renderMain();
  }

  // ---- home screens ----------------------------------------------------------------------

  // A picture from an address of Spark's: asked for with CORS, so that a
  // canvas it is drawn on can still be read.
  function loadImage(url) {
    return new Promise(function (resolve, reject) {
      var img = new Image();
      img.crossOrigin = "anonymous";
      img.onload = function () { resolve(img); };
      img.onerror = function () { reject(new Error(t("unreadable"))); };
      img.src = url;
    });
  }

  var hashes = {}; // a picture's hash, by its folder, name, size and time

  // The hash of a picture's look, its top (the clock) left out.
  async function hashFile(dir, f) {
    var key = dir + "|" + f.name + "|" + f.size + "|" + f.modified;
    if (hashes[key]) return hashes[key];
    var img = await loadImage(await E.url(state.root, dir, f));
    var w = S.GRID_W * 4, ht = S.GRID_H * 4;
    var canvas = document.createElement("canvas");
    canvas.width = w;
    canvas.height = ht;
    var g = canvas.getContext("2d", { willReadFrequently: true });
    var top = Math.round(img.naturalHeight * S.TOP);
    g.drawImage(img, 0, top, img.naturalWidth, img.naturalHeight - top, 0, 0, w, ht);
    hashes[key] = S.hashOf(S.greyOf(g.getImageData(0, 0, w, ht).data, w, ht));
    return hashes[key];
  }

  async function markHome() {
    var f = state.files.filter(function (x) { return x.name === state.selected[0]; })[0];
    if (!f || state.selected.length !== 1 || f.kind !== "picture") return;
    state.settings.homes = S.mark(state.settings.homes, await hashFile(state.current, f), f.name);
    await save();
    UI.say(t("marked", { n: state.settings.homes.length }));
  }

  async function forgetHomes() {
    state.settings.homes = [];
    await save();
    UI.say(t("forgotHomes"));
  }

  // Cuts the Inbox at its home screens and shows the groups for the member
  // to check: a picture near a marked home screen is one, a far one is not,
  // and the image model says for one in between.
  async function planSplit() {
    if (!state.settings.homes.length) {
      UI.say(t("markFirst"), "bad");
      return;
    }
    var files = await E.media(state.root, INBOX);
    if (!files.length) {
      UI.say(t("inboxEmpty"));
      return;
    }
    var verdict = {}, unsure = [];
    for (var i = 0; i < files.length; i++) {
      var f = files[i];
      UI.say(t("splitLooking", { i: i + 1, n: files.length }), "progress");
      if (f.kind !== "picture" || /\.heic$/i.test(f.name)) continue;
      var hash = await hashFile(INBOX, f).catch(function () { return ""; });
      var said = hash ? S.judge(S.nearest(hash, state.settings.homes)) : "other";
      if (said === "home") verdict[f.name] = true;
      if (said === "unsure") unsure.push(f);
    }
    var unanswered = 0;
    for (var j = 0; j < unsure.length; j++) {
      UI.say(t("splitAsking", { i: j + 1, n: unsure.length }), "progress");
      try {
        var r = await spark.model.ask(S.QUESTION, { folder: state.root.id, path: E.rel(INBOX, unsure[j].name) });
        var yes = S.readYes(r.answer);
        if (yes === null) unanswered++;
        if (yes) verdict[unsure[j].name] = true;
      } catch (err) {
        // The model cannot be asked (not allowed, no Image analysis connector): the rest are not asked either.
        unanswered += unsure.length - j;
        break;
      }
    }
    var cut = S.groupsOf(files, function (x) { return Boolean(verdict[x.name]); });
    if (!cut.homes.length) {
      UI.say(t("splitNone"), "bad");
      return;
    }
    await refreshFolders();
    var to = S.assign(cut.groups.length, state.folders);
    state.split = {
      groups: cut.groups.map(function (g, k) { return { files: g, to: to[k] }; }),
      homes: cut.homes, unanswered: unanswered,
    };
    state.current = INBOX;
    state.selected = [];
    UI.say(unanswered ? t("splitUnanswered", { n: unanswered }) : "", unanswered ? "bad" : "");
  }

  // Moves each group into the case folder the member left it with.
  async function applySplit() {
    var plan = state.split;
    if (!plan) return;
    var moved = 0, folders = {};
    for (var i = 0; i < plan.groups.length; i++) {
      var g = plan.groups[i];
      if (!g.to) continue;
      var there = (await E.list(state.root, g.to).catch(function () { return []; })).map(function (e) { return e.name; });
      var names = E.uniqueNames(g.files.map(function (f) { return f.name; }), there);
      for (var k = 0; k < g.files.length; k++) {
        await spark.files.move(state.root.id, E.rel(INBOX, g.files[k].name), E.rel(g.to, names[k]));
        moved++;
      }
      folders[g.to] = true;
    }
    state.split = null;
    UI.say(t("splitDone", { n: moved, m: Object.keys(folders).length }));
  }

  // ---- drawing ---------------------------------------------------------------------------

  function render() {
    renderBar();
    var ready = Boolean(state.root);
    $("split").hidden = !ready;
    $("welcome").hidden = ready;
    if (!ready) {
      UI.fill($("welcome"), [UI.empty("phone", t("welcomeTitle"), t("welcomeText"), [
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
      var p = usable();
      var ready = Boolean(p);
      var phones = state.phones.length
        ? state.phones.map(function (x) { return UI.option(x.serial, phoneLabel(x), x.serial === state.serial); })
        : [UI.option("", state.noTools ? t("noToolsShort") : t("noPhone"), true)];
      var more = h("button", { class: "ghost icon-only", title: t("more"), "aria-label": t("more") }, [UI.icon("more")]);
      more.addEventListener("click", function () {
        UI.menu(more, [
          { text: t("refreshPhones"), onclick: function () { UI.step(async function () { await refreshPhones(); renderBar(); if (state.noTools) UI.say(t("noTools"), "bad"); }); } },
          { text: t("forgetHomes", { n: state.settings.homes.length }), disabled: !state.settings.homes.length, onclick: function () { UI.step(forgetHomes); } },
          { text: p && p.canRemove === false ? t("clearPhoneNot") : t("clearPhone"), danger: true, disabled: !ready || p.canRemove === false, onclick: function () { UI.step(clearPhone); } },
        ]);
      });
      var canShoot = ready && p.canScreenshot !== false;
      children.push(
        h("select", { title: t("phone"), "aria-label": t("phone"), disabled: !state.phones.length, onchange: function (e) { state.serial = e.target.value; renderBar(); } }, phones),
        h("button", { title: ready && !canShoot ? t("cannotShoot") : t("shootTitle"), disabled: !canShoot, onclick: function () { UI.step(async function () { await screenshot(); await reload(); }); } }, [UI.icon("camera"), t("shoot")]),
        h("button", { class: "primary", title: t("pullTitle"), disabled: !ready, onclick: function () { UI.step(async function () { await pullNew(false); await reload(); }); } }, [UI.icon("download"), t("pull")]),
        h("label", { class: "check", title: t("autoPullTitle") }, [
          h("input", { type: "checkbox", checked: state.autoPull, disabled: !ready, onchange: function (e) { state.autoPull = e.target.checked; } }),
          t("autoPull"),
        ]),
        more);
    }
    UI.fill($("bar"), children);
  }

  // A folder in the list on the left: open it, or drop files on it.
  function folderItem(dir, count) {
    var ids = dir === INBOX ? [] : E.jiraIds(dir);
    var name = dir === INBOX ? t("inbox") : ids.length ? ids[0] : dir;
    var sub = ids.length ? dir.split(ids[0]).map(function (s) { return s.replace(/^[\s_\-–:]+|[\s_\-–:]+$/g, ""); }).filter(Boolean).join(" ") : "";
    var item = h("button", {
      class: "item" + (state.current === dir ? " on" : ""), title: label(dir),
      onclick: function () { UI.step(function () { return open(dir); }); },
      ondragover: function (e) {
        if (!dragNames || dir === state.current) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
        item.classList.add("drop");
      },
      ondragleave: function () { item.classList.remove("drop"); },
      ondrop: function (e) {
        e.preventDefault();
        item.classList.remove("drop");
        var names = dragNames;
        dragNames = null;
        if (names) UI.step(async function () { await moveTo(dir, names); await reload(); });
      },
    }, [
      UI.icon(dir === INBOX ? "inbox" : "folder"),
      h("span", { class: "text" }, [h("span", { class: "name", text: name }), sub ? h("span", { class: "sub", text: sub }) : null]),
      h("span", { class: "count", text: String(count) }),
    ]);
    return item;
  }

  function renderSide() {
    var list = [folderItem(INBOX, state.inboxCount), h("div", { class: "group", text: t("caseFolders") })];
    if (state.folders.length) state.folders.forEach(function (f) { list.push(folderItem(f.name, f.count)); });
    else list.push(h("p", { class: "muted", style: "padding: 4px 8px; font-size: 13px", text: t("noFolders") }));
    UI.fill($("side"), [
      h("div", { class: "list" }, list),
      h("div", { class: "foot" }, [
        h("button", { class: "ghost", onclick: function () {
          UI.step(async function () {
            var name = await newCaseFolder();
            if (!name) return;
            await refreshFolders();
            await open(name);
          });
        } }, [UI.icon("plus"), t("newCase")]),
      ]),
    ]);
  }

  function tile(f) {
    var dir = state.current;
    var on = state.selected.indexOf(f.name) >= 0;
    return h("figure", {
      class: on ? "tile on" : "tile", title: f.name + "\n" + t("tileHint"), draggable: "true", tabindex: "0",
      onclick: function (e) { toggle(f.name, e.shiftKey); },
      ondblclick: function () { E.url(state.root, dir, f).then(function (u) { UI.view(u, f.kind, f.name); }); },
      onkeydown: function (e) {
        if (e.key === " ") { e.preventDefault(); toggle(f.name, e.shiftKey); }
        if (e.key === "Enter") E.url(state.root, dir, f).then(function (u) { UI.view(u, f.kind, f.name); });
      },
      ondragstart: function (e) {
        dragNames = on ? state.selected.slice() : [f.name];
        e.dataTransfer.setData("text/plain", dragNames.join("\n"));
        e.dataTransfer.effectAllowed = "move";
      },
      ondragend: function () { dragNames = null; },
    }, [
      E.thumb(state.root, dir, f),
      on ? h("span", { class: "badge", text: "✓" }) : null,
      f.kind !== "picture" ? h("span", { class: "kind", text: f.kind === "video" ? t("video") : "ZIP" }) : null,
      h("figcaption", {}, [
        h("span", { class: "label", text: f.name }),
        h("span", { class: "meta", text: (f.modified ? E.hkTime(new Date(f.modified)) + " · " : "") + UI.sizeText(f.size) }),
      ]),
    ]);
  }

  function renderMain() {
    if (state.split && state.current === INBOX) return renderSplit();
    state.split = null;
    var n = state.selected.length, all = state.files.length;
    var inbox = state.current === INBOX;
    var head = h("div", { class: "head" }, [
      h("div", { class: "heading" }, [
        h("h2", { text: label(state.current) }),
        h("span", { class: "sub", text: inbox ? t("inboxSub") : t("folderSub") }),
      ]),
      h("span", { class: "muted nowrap", text: t("files", { n: all }) }),
      inbox && all ? h("button", {
        class: "small", title: state.settings.homes.length ? t("splitHomeTitle") : t("markFirst"),
        onclick: function () { UI.step(async function () { await planSplit(); render(); }); },
      }, [UI.icon("split"), t("splitHome")]) : null,
      all ? h("button", { class: "ghost small", text: n === all ? t("clearSelection") : t("selectAll"), onclick: function () { selectAll(n !== all); } }) : null,
    ]);
    var content = h("div", { class: "content" }, [
      all ? h("div", { class: "grid" }, state.files.map(tile))
        : inbox ? UI.empty("inbox", t("inboxEmpty"), t("inboxEmptyText"))
          : UI.empty("folder", t("folderEmpty"), t("folderEmptyText")),
    ]);
    var keep = $("main").querySelector(".content");
    var scroll = keep ? keep.scrollTop : 0;
    UI.fill($("main"), [head, content, n ? actions() : null]);
    content.scrollTop = scroll;
  }

  // The Inbox cut at its home screens: a group a case, each with the case
  // folder it goes to, for the member to check before anything moves.
  function renderSplit() {
    var plan = state.split;
    var targets = state.folders.map(function (f) { return f.name; });
    var span = function (files) {
      var first = files[0].modified, last = files[files.length - 1].modified;
      return (first ? E.hkTime(new Date(first)) : "") + (last && last !== first ? "–" + E.hkTime(new Date(last)) : "");
    };
    var strip = function (dir, files) {
      var shown = files.slice(0, 8).map(function (f) {
        return h("figure", { class: "tile small", title: f.name, ondblclick: function () { E.url(state.root, dir, f).then(function (u) { UI.view(u, f.kind, f.name); }); } }, [
          E.thumb(state.root, dir, f),
          f.kind !== "picture" ? h("span", { class: "kind", text: t("video") }) : null,
        ]);
      });
      if (files.length > 8) shown.push(h("span", { class: "muted more-count", text: "+" + (files.length - 8) }));
      return h("div", { class: "strip" }, shown);
    };
    var rows = plan.groups.map(function (g, i) {
      var pick = h("select", { "aria-label": t("splitTo"), onchange: function (e) { g.to = e.target.value; renderMain(); } },
        [UI.option("", t("leaveInInbox"), !g.to)].concat(targets.map(function (name) { return UI.option(name, name, name === g.to); })));
      return h("section", { class: "split-group" + (g.to ? "" : " idle") }, [
        h("div", { class: "row" }, [
          h("strong", { text: t("splitGroup", { i: i + 1, n: g.files.length }) }),
          h("span", { class: "muted", text: span(g.files) }),
          h("span", { class: "grow" }),
          h("span", { class: "muted", text: t("splitTo") }),
          pick,
        ]),
        strip(INBOX, g.files),
      ]);
    });
    var going = plan.groups.filter(function (g) { return g.to; }).length;
    var head = h("div", { class: "head" }, [
      h("div", { class: "heading" }, [
        h("h2", { text: t("splitTitle") }),
        h("span", { class: "sub", text: t("splitSub", { g: plan.groups.length, h: plan.homes.length }) }),
      ]),
    ]);
    var content = h("div", { class: "content" }, [
      h("section", { class: "split-group homes" }, [
        h("div", { class: "row" }, [h("strong", { text: t("splitHomes", { n: plan.homes.length }) })]),
        strip(INBOX, plan.homes),
      ]),
    ].concat(rows));
    var bar = h("div", { class: "actions-bar" }, [
      h("strong", { text: t("splitGoing", { n: going, g: plan.groups.length }) }),
      h("span", { class: "grow" }),
      h("button", { text: t("cancel"), onclick: function () { state.split = null; renderMain(); } }),
      h("button", { class: "primary", text: t("splitApply"), disabled: !going, onclick: function () {
        UI.step(async function () { await applySplit(); await reload(); });
      } }),
    ]);
    UI.fill($("main"), [head, content, bar]);
  }

  function actions() {
    var n = state.selected.length;
    var one = n === 1 ? state.files.filter(function (f) { return f.name === state.selected[0]; })[0] : null;
    var targets = [INBOX].concat(state.folders.map(function (f) { return f.name; })).filter(function (f) { return f !== state.current; });
    var move = h("select", { "aria-label": t("moveTo"), onchange: function (e) {
      var to = e.target.value;
      if (to) UI.step(async function () { await moveTo(to, state.selected.slice()); await reload(); });
    } }, [UI.option("", t("moveTo"), true)].concat(targets.map(function (f) { return UI.option(f, label(f), false); })));
    return h("div", { class: "actions-bar" }, [
      h("strong", { text: t("selected", { n: n }) }),
      h("span", { class: "muted", text: t("dragHint") }),
      h("span", { class: "grow" }),
      move,
      h("button", { text: t("intoNewCase"), onclick: function () {
        UI.step(async function () {
          var name = await newCaseFolder();
          if (!name) return;
          await moveTo(name, state.selected.slice());
          await reload();
        });
      } }),
      h("button", { text: t("rename"), disabled: n !== 1, onclick: function () { UI.step(async function () { await renameOne(); await reload(); }); } }),
      h("button", { text: t("markHome"), title: t("markHomeTitle"), disabled: !one || one.kind !== "picture", onclick: function () {
        UI.step(async function () { await markHome(); renderBar(); });
      } }),
    ]);
  }

  // ---- start -------------------------------------------------------------------------------

  // Every few seconds, while nothing else runs: the phone's new pictures when
  // asked to, new files in the folder shown (an import, a copy), new folders,
  // and now and then the phones plugged in.
  var ticks = 0;
  function tick() {
    if (!state.root) return;
    UI.between(async function () {
      ticks++;
      if (state.autoPull && usable()) {
        await pullNew(true).catch(function (err) {
          state.autoPull = false;
          renderBar();
          UI.say(t("failed", { error: UI.message(err) }), "bad");
        });
      }
      // Every folder's count: the other apps change them too.
      var before = JSON.stringify([state.inboxCount, state.folders]);
      await refreshFolders();
      var changed = JSON.stringify([state.inboxCount, state.folders]) !== before;
      if ((await refreshFiles(false)) || changed) {
        renderSide();
        renderMain();
      }
      if (ticks % 5 === 0) {
        var phones = JSON.stringify([state.phones, state.noTools]);
        await refreshPhones();
        if (JSON.stringify([state.phones, state.noTools]) !== phones) renderBar();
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
    var pulled = await spark.storage.get("pulled");
    if (pulled && typeof pulled === "object") state.pulled = pulled;
    try {
      state.root = (info.permissions || []).indexOf("files") >= 0 ? await E.find(state.settings.rootId) : null;
      if (state.root) {
        await refreshFolders();
        await refreshFiles(true);
      }
    } catch (err) {
      state.root = null;
    }
    if (!Array.isArray(state.settings.homes)) state.settings.homes = [];
    await refreshPhones().catch(function () {});
    render();
    if (state.noTools) UI.say(t("noTools"), "bad");
    document.addEventListener("keydown", onKey);
    setInterval(tick, 4000);
  }

  start().catch(function (err) { UI.say(t("failed", { error: UI.message(err) }), "bad"); });
})();
