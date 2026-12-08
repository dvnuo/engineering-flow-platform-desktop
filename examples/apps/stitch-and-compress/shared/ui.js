/* ui.js: the page helpers the three evidence apps share (Phone screenshots,
   Stitch and compress, Upload evidence): elements, icons, the note at the
   bottom, dialogs, a menu, the large view of a picture, and one step at a
   time. Each app has its own copy, the same in each:
   examples/apps/evidence_test.js checks it. */
(function (root) {
  "use strict";

  // The app's words: ok, cancel, close, failed and busy are asked for here.
  var t = function (key) { return key; };
  function words(fn) { t = fn; }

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
    (children || []).forEach(function (c) {
      if (c === null || c === undefined || c === false) return;
      el.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
    });
  }

  function option(value, text, selected) {
    var o = h("option", { value: value, text: text });
    if (selected) o.selected = true;
    return o;
  }

  function sizeText(n) {
    if (n >= 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + " MB";
    return Math.max(1, Math.round(n / 1024)) + " KB";
  }

  function message(err) { return err && err.message ? err.message : String(err); }

  // ---- icons, drawn as lines on a 24 by 24 grid ----

  var ICONS = {
    folder: "M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2h8.5A1.5 1.5 0 0 1 21 9.5v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z",
    inbox: "M3 13h5l1.5 3h5L16 13h5M5.5 5h13L21 13v5.5a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18.5V13z",
    phone: "M8 2.5h8A1.5 1.5 0 0 1 17.5 4v16a1.5 1.5 0 0 1-1.5 1.5H8A1.5 1.5 0 0 1 6.5 20V4A1.5 1.5 0 0 1 8 2.5zM11 18.5h2",
    camera: "M4 8h3l2-3h6l2 3h3v11H4zM12 16.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7z",
    download: "M12 4v11M7 10l5 5 5-5M4 20h16",
    upload: "M12 16V4M7 9l5-5 5 5M4 20h16",
    refresh: "M20 12a8 8 0 1 1-2.34-5.66M20 4v5h-5",
    more: "M5 12h.01M12 12h.01M19 12h.01",
    plus: "M12 5v14M5 12h14",
    target: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z",
    stitch: "M3 6h5v12H3zM9.5 6h5v12h-5zM16 6h5v12h-5z",
    check: "M5 12.5l4.5 4.5L19 7.5",
    split: "M4 5h6v14H4zM14 5h6v14h-6zM12 3v18",
    retest: "M20 12a8 8 0 1 1-2.34-5.66M20 4v5h-5M9 12.5l2 2 4-4.5",
  };

  function icon(name) {
    var svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("class", "icon");
    svg.setAttribute("aria-hidden", "true");
    var path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", ICONS[name] || "");
    if (name === "more") path.setAttribute("stroke-width", "3");
    svg.appendChild(path);
    return svg;
  }

  // ---- the note at the bottom ----

  var note = null, noteTimer = 0;

  // A step's outcome. say(text) goes after a few seconds; say(text, "bad"), an
  // error, stays until closed or the next step; say(text, "progress") stays
  // until the next note; say("") takes the note away.
  function say(text, kind) {
    clearTimeout(noteTimer);
    if (!note) {
      note = h("div", { class: "toast", role: "status", "aria-live": "polite", hidden: true });
      document.body.appendChild(note);
    }
    if (!text) {
      note.hidden = true;
      return;
    }
    fill(note, [
      h("span", { class: "grow", text: text }),
      kind === "progress" ? null : h("button", { "aria-label": t("close"), text: "×", onclick: function () { note.hidden = true; } }),
    ]);
    note.className = kind === "bad" ? "toast bad" : "toast";
    note.hidden = false;
    if (!kind) noteTimer = setTimeout(function () { note.hidden = true; }, 6000);
  }

  function saidBad() { return Boolean(note && !note.hidden && note.classList.contains("bad")); }

  // ---- dialogs: a sandboxed frame may not open the browser's own ----

  var openDialogs = 0;

  function modal(dialog, onClose) {
    var box = h("div", { class: "modal" }, [dialog]);
    box.addEventListener("mousedown", function (e) { if (e.target === box) onClose(); });
    box.addEventListener("keydown", function (e) { if (e.key === "Escape") { e.stopPropagation(); onClose(); } });
    document.body.appendChild(box);
    openDialogs++;
    return function () {
      if (!box.parentNode) return;
      box.parentNode.removeChild(box);
      openDialogs--;
    };
  }

  // A question. options: input (the text a box starts with), yes and no (the
  // buttons' words), danger (the yes button in red), title, and choices
  // ([{value, text}], the last one the main one) for more than one answer.
  // Resolves to the box's text or true, {choice, text} with choices, or null.
  function ask(text, options) {
    options = options || {};
    return new Promise(function (resolve) {
      var input = options.input !== undefined ? h("input", { type: "text", value: options.input, spellcheck: "false" }) : null;
      var choices = options.choices || [{ value: true, text: options.yes || t("ok") }];
      var close = null;
      function done(choice) {
        close();
        if (choice === null) return resolve(null);
        if (options.choices) return resolve({ choice: choice, text: input ? input.value : "" });
        resolve(input ? input.value : true);
      }
      var buttons = choices.map(function (c, i) {
        var main = i === choices.length - 1;
        return h("button", { class: main ? (options.danger ? "primary danger" : "primary") : "", text: c.text, onclick: function () { done(c.value); } });
      });
      var dialog = h("div", { class: "dialog", role: "dialog", "aria-modal": "true" }, [
        options.title ? h("h2", { text: options.title }) : null,
        text ? h("p", { class: "text", text: text }) : null,
        input,
        h("div", { class: "buttons" }, [h("button", { text: options.no || t("cancel"), onclick: function () { done(null); } })].concat(buttons)),
      ]);
      close = modal(dialog, function () { done(null); });
      if (input) {
        input.addEventListener("keydown", function (e) { if (e.key === "Enter") done(choices[choices.length - 1].value); });
        input.focus();
        // The name without its extension, as a file's name is changed.
        var dot = input.value.lastIndexOf(".");
        input.setSelectionRange(0, dot > 0 && options.keepExtension ? dot : input.value.length);
      } else {
        buttons[buttons.length - 1].focus();
      }
    });
  }

  // The large view of a picture or a recording.
  function view(url, kind, name) {
    var media = kind === "video" ? h("video", { src: url, controls: true, autoplay: true }) : h("img", { src: url, alt: name });
    var close = null;
    var dialog = h("div", { class: "dialog viewer", role: "dialog", "aria-modal": "true" }, [
      media,
      h("div", { class: "row", style: "width: 100%" }, [
        h("span", { class: "grow clip muted", text: name }),
        h("button", { text: t("close"), onclick: function () { close(); } }),
      ]),
    ]);
    close = modal(dialog, function () { close(); });
    dialog.querySelector("button").focus();
  }

  // A menu under a button: items [{text, onclick, danger, disabled}].
  function menu(anchor, items) {
    var box = h("div", { class: "menu", role: "menu" }, items.map(function (item) {
      return h("button", {
        role: "menuitem", class: item.danger ? "danger" : "", text: item.text, disabled: item.disabled,
        onclick: function () { away(); item.onclick(); },
      });
    }));
    var r = anchor.getBoundingClientRect();
    document.body.appendChild(box);
    box.style.top = Math.round(r.bottom + 4) + "px";
    box.style.left = Math.round(Math.max(8, Math.min(r.right - box.offsetWidth, window.innerWidth - box.offsetWidth - 8))) + "px";
    function outside(e) { if (!box.contains(e.target)) away(); }
    function key(e) { if (e.key === "Escape") away(); }
    function away() {
      if (box.parentNode) box.parentNode.removeChild(box);
      document.removeEventListener("mousedown", outside, true);
      document.removeEventListener("keydown", key, true);
    }
    setTimeout(function () {
      document.addEventListener("mousedown", outside, true);
      document.addEventListener("keydown", key, true);
    });
    var first = box.querySelector("button:not([disabled])");
    if (first) first.focus();
  }

  // What shows when there is nothing yet: an icon, a heading, words, buttons.
  function empty(iconName, title, text, buttons) {
    return h("div", { class: "empty" }, [icon(iconName), h("h2", { text: title }), text ? h("p", { text: text }) : null].concat(buttons || []));
  }

  // ---- one step at a time ----

  var busy = false;
  var background = null; // the work done between steps, while it runs

  // Runs a step; a click while one runs is told to wait, and an error is the note.
  async function step(fn) {
    if (busy) {
      say(t("busy"));
      return;
    }
    busy = true;
    document.body.classList.add("busy");
    // An error is about the step before; this one starts afresh.
    if (saidBad()) say("");
    try {
      // What was started between steps ends first: the two never run together.
      if (background) await background;
      await fn();
    } catch (err) {
      say(t("failed", { error: message(err) }), "bad");
    } finally {
      busy = false;
      document.body.classList.remove("busy");
    }
  }

  function isBusy() { return busy || openDialogs > 0; }

  // Runs work of the app's own between steps (what a timer looks for), only
  // when no step, dialog or other such work runs; a step started meanwhile
  // waits for it. Errors are the work's own to tell.
  function between(fn) {
    if (background || isBusy() || document.hidden) return;
    background = Promise.resolve().then(fn).catch(function () {}).then(function () { background = null; });
  }

  root.UI = {
    words: words, h: h, fill: fill, option: option, sizeText: sizeText, message: message, icon: icon,
    say: say, ask: ask, view: view, menu: menu, empty: empty, step: step, isBusy: isBusy, between: between,
  };
})(this);
