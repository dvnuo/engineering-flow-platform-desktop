/* app.js: Phone screenshots. Copies a test run's screenshots and recordings
   from an Android phone into the evidence folder's Inbox (pictures from
   another phone are imported there by hand), and sorts them into a folder
   per case. Stitch and compress and Upload evidence take it from there. */
(function () {
  "use strict";
  var E = window.Evidence, UI = window.UI, T = window.AppText;
  var h = UI.h, INBOX = E.INBOX;

  var state = {
    lang: "en",
    settings: { rootId: "" },
    root: null,
    inboxCount: 0,
    folders: [], // [{name, count}]
    current: INBOX,
    files: [],
    signature: "",
    selected: [],
    phones: [],
    serial: "",
    noADB: false,
    autoPull: false,
    pulled: {},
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

  async function refreshPhones() {
    try {
      state.phones = await spark.device.phones();
      state.noADB = false;
    } catch (err) {
      state.phones = [];
      if (err.code === -32002) {
        state.noADB = true;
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
    if (!p) return;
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
    if (!p) return;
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
      var ready = Boolean(usable());
      var phones = state.phones.length
        ? state.phones.map(function (p) { return UI.option(p.serial, p.state === "device" ? p.model : t("phoneState", { model: p.model, state: p.state }), p.serial === state.serial); })
        : [UI.option("", state.noADB ? t("noADBShort") : t("noPhone"), true)];
      var more = h("button", { class: "ghost icon-only", title: t("more"), "aria-label": t("more") }, [UI.icon("more")]);
      more.addEventListener("click", function () {
        UI.menu(more, [
          { text: t("refreshPhones"), onclick: function () { UI.step(async function () { await refreshPhones(); renderBar(); if (state.noADB) UI.say(t("noADB"), "bad"); }); } },
          { text: t("clearPhone"), danger: true, disabled: !ready, onclick: function () { UI.step(clearPhone); } },
        ]);
      });
      children.push(
        h("select", { title: t("phone"), "aria-label": t("phone"), disabled: !state.phones.length, onchange: function (e) { state.serial = e.target.value; renderBar(); } }, phones),
        h("button", { title: t("shootTitle"), disabled: !ready, onclick: function () { UI.step(async function () { await screenshot(); await reload(); }); } }, [UI.icon("camera"), t("shoot")]),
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
    var n = state.selected.length, all = state.files.length;
    var inbox = state.current === INBOX;
    var head = h("div", { class: "head" }, [
      h("div", { class: "heading" }, [
        h("h2", { text: label(state.current) }),
        h("span", { class: "sub", text: inbox ? t("inboxSub") : t("folderSub") }),
      ]),
      h("span", { class: "muted nowrap", text: t("files", { n: all }) }),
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

  function actions() {
    var n = state.selected.length;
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
        var phones = JSON.stringify([state.phones, state.noADB]);
        await refreshPhones();
        if (JSON.stringify([state.phones, state.noADB]) !== phones) renderBar();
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
    await refreshPhones().catch(function () {});
    render();
    if (state.noADB) UI.say(t("noADB"), "bad");
    document.addEventListener("keydown", onKey);
    setInterval(tick, 4000);
  }

  start().catch(function (err) { UI.say(t("failed", { error: UI.message(err) }), "bad"); });
})();
