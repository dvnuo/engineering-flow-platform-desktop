/* spark-app.js: what an app's pages call to reach past themselves, served by
   Spark at ./_spark/spark-app.js. Every call goes to Spark, which checks
   what the member allowed the app (docs/APPS.md).

     <script src="./_spark/spark-app.js"></script>
     const info = await spark.ready;          // the app, what it may use, theme and language
     await spark.storage.set("last", {n: 1});
     const out = await spark.connector.run("jira", ["issue", "view", "DEMO-1", "--json"]);
     if (info.scheduled) { ...; await spark.schedule.done("Pulled 3 pictures"); }

   A call that fails rejects with an Error whose .code says why
   (-32001 not allowed, -32002 not found, -32602 bad parameters, -32000 failed,
   -32601 no such call). */
(function () {
  "use strict";
  if (window.spark) return;

  var parentWindow = window.parent;
  var next = 1;
  var waiting = {};
  var contextListeners = [];
  var context = { theme: "light", language: "en" };

  function applyContext(next) {
    if (!next || typeof next !== "object") return;
    if (next.theme === "light" || next.theme === "dark") context.theme = next.theme;
    if (typeof next.language === "string" && next.language) context.language = next.language;
    var root = document.documentElement;
    root.setAttribute("data-theme", context.theme);
    root.setAttribute("lang", context.language);
    contextListeners.forEach(function (fn) {
      try { fn(context); } catch (err) { setTimeout(function () { throw err; }); }
    });
  }

  window.addEventListener("message", function (event) {
    if (event.source !== parentWindow) return; // only Spark speaks to an app
    var msg = event.data;
    if (!msg || typeof msg !== "object" || msg.jsonrpc !== "2.0") return;
    if (msg.method === "spark.context") {
      applyContext(msg.params);
      return;
    }
    if (typeof msg.id !== "number" || !waiting[msg.id]) return;
    var call = waiting[msg.id];
    delete waiting[msg.id];
    if (msg.error) {
      var err = new Error(String(msg.error.message || "Spark refused the call"));
      err.code = msg.error.code;
      call.reject(err);
    } else {
      call.resolve(msg.result);
    }
  });

  function call(method, params) {
    return new Promise(function (resolve, reject) {
      if (parentWindow === window) {
        reject(new Error("This page runs only inside Spark."));
        return;
      }
      var id = next++;
      waiting[id] = { resolve: resolve, reject: reject };
      // The frame has no origin of its own: Spark checks that the message comes from this frame.
      parentWindow.postMessage({ jsonrpc: "2.0", id: id, method: method, params: params || {} }, "*");
    });
  }

  function where(folder, path) {
    return { folder: folder, path: path || "" };
  }

  // A browser command's arguments, on one tab when one is named.
  function onTab(args, tab) {
    return tab ? args.concat(["--tab", String(tab)]) : args;
  }

  var spark = {
    call: call,
    get context() { return { theme: context.theme, language: context.language }; },
    onContext: function (fn) {
      if (typeof fn === "function") contextListeners.push(fn);
    },
    storage: {
      get: function (key) { return call("spark.storage.get", { key: key }).then(function (r) { return r.value === undefined ? null : r.value; }); },
      set: function (key, value) { return call("spark.storage.set", { key: key, value: value === undefined ? null : value }); },
      delete: function (key) { return call("spark.storage.delete", { key: key }); },
      keys: function () { return call("spark.storage.keys").then(function (r) { return r.keys; }); },
    },
    files: {
      // The app's own folder is "app"; folders the member picked have ids of their own.
      pickFolder: function (title) { return call("spark.files.pickFolder", { title: title || "" }).then(function (r) { return r.folder; }); },
      folders: function () { return call("spark.files.folders").then(function (r) { return r.folders; }); },
      list: function (folder, path) { return call("spark.files.list", where(folder, path)); },
      stat: function (folder, path) { return call("spark.files.stat", where(folder, path)).then(function (r) { return r.entry; }); },
      readText: function (folder, path) { return call("spark.files.read", where(folder, path)).then(function (r) { return r.data; }); },
      readBase64: function (folder, path) {
        var p = where(folder, path); p.as = "base64";
        return call("spark.files.read", p).then(function (r) { return r.data; });
      },
      writeText: function (folder, path, text) {
        var p = where(folder, path); p.data = String(text);
        return call("spark.files.write", p);
      },
      writeBase64: function (folder, path, data) {
        var p = where(folder, path); p.data = String(data); p.as = "base64";
        return call("spark.files.write", p);
      },
      mkdir: function (folder, path) { return call("spark.files.mkdir", where(folder, path)); },
      // Renames a file or folder inside one folder, making the folders it goes into; never replaces one.
      move: function (folder, from, to) { return call("spark.files.move", { folder: folder, from: from, to: to }); },
      url: function (folder, path) { return call("spark.files.url", where(folder, path)).then(function (r) { return r.url; }); },
      // Files the member picks: each {file, name, size}; read them with readPicked, show them with pickedUrl.
      pickFiles: function (options) {
        options = options || {};
        return call("spark.files.pickFiles", { title: options.title || "", multiple: Boolean(options.multiple) }).then(function (r) { return r.files; });
      },
      readPicked: function (file, as) { return call("spark.files.read", { file: file, as: as || "text" }).then(function (r) { return r.data; }); },
      pickedUrl: function (file) { return call("spark.files.url", { file: file }).then(function (r) { return r.url; }); },
      save: function (name, data, options) {
        options = options || {};
        return call("spark.files.save", { name: name, data: String(data), as: options.as || "text", title: options.title || "" });
      },
    },
    connector: {
      // {out, err, exit, truncated}; args name no file outside the app's folders.
      run: function (connector, args, options) {
        options = options || {};
        return call("spark.connector.run", { connector: connector, args: args || [], stdin: options.stdin || "" });
      },
    },
    device: {
      // Android phones plugged into this computer, through the member's adb: each {serial, model, state}.
      phones: function () { return call("spark.device.phones").then(function (r) { return r.phones; }); },
      // A phone's screenshots and recordings, the newest first: each {path, name, size, modified, kind}.
      media: function (serial) { return call("spark.device.media", { serial: serial }).then(function (r) { return r.files; }); },
      // Copies them into a folder the app was given: each {path, name, size, skipped}.
      pull: function (serial, paths, folder, dir) {
        return call("spark.device.pull", { serial: serial, paths: paths || [], folder: folder, dir: dir || "" }).then(function (r) { return r.files; });
      },
      // Removes them from the phone; only from the member's click.
      remove: function (serial, paths) {
        return call("spark.device.remove", { serial: serial, paths: paths || [] }).then(function (r) { return r.removed; });
      },
      // Saves what the phone shows now as a .png: {name, size}.
      screenshot: function (serial, folder, path) { return call("spark.device.screenshot", { serial: serial, folder: folder, path: path }); },
    },
    model: {
      // The member's image model looks at one picture of the app's: {answer, result, model}.
      ask: function (prompt, image) {
        image = image || {};
        return call("spark.model.ask", { prompt: String(prompt), image: where(image.folder, image.path) });
      },
    },
    // The app's own browser, as an assistant's (the browser permission). Each
    // tab is a number; what takes a tab acts on the tab in use without one.
    browser: {
      // Any of efp browser's commands, as an assistant runs it: what it says, as text.
      command: function (args) {
        return call("spark.browser.command", { args: (args || []).map(String) }).then(function (r) { return r.output; });
      },
      // Opens a page in a new tab (or in options.tab), and waits for it: {tab, profile, url, title, loading, window}.
      // options.aws opens that AWS account's console, signed in (with connector:aws); options.region its region.
      open: function (url, options) {
        options = options || {};
        return call("spark.browser.open", { url: url || "", profile: options.profile || "", aws: options.aws || "", region: options.region || "", tab: options.tab || 0 });
      },
      tabs: function () { return call("spark.browser.tabs").then(function (r) { return r.tabs; }); },
      // Waits for a text (or options.selector) to show, or with options.gone to go: true when it came to that.
      wait: function (text, options) {
        options = options || {};
        return call("spark.browser.wait", { tab: options.tab || 0, text: text || "", selector: options.selector || "", gone: Boolean(options.gone), timeout: options.timeout || 0 })
          .then(function (r) { return r.found; });
      },
      // Saves a picture of the page as a .png in one of the app's folders: {name, size}.
      shot: function (tab, folder, path, options) {
        options = options || {};
        var p = where(folder, path); p.tab = tab || 0; p.full = Boolean(options.full);
        return call("spark.browser.shot", p);
      },
      reload: function (tab) { return call("spark.browser.reload", { tab: tab || 0 }); },
      // Puts tabs (every one when none is named) in windows of their own on the member's screen; options.tile lays them side by side, options.back puts them out of sight again.
      window: function (tabs, options) {
        options = options || {};
        return call("spark.browser.window", { tabs: tabs || [], tile: Boolean(options.tile), back: Boolean(options.back) });
      },
      close: function (tab) { return call("spark.browser.close", { tab: tab || 0 }); },
      // The page as text, [n] marking what can be clicked or typed into; then click, type, press and scroll as an assistant does.
      page: function (tab) { return spark.browser.command(onTab(["page"], tab)); },
      click: function (target, tab) { return spark.browser.command(onTab(["click", target], tab)); },
      type: function (target, text, options) {
        options = options || {};
        return spark.browser.command(onTab(["type", target, text].concat(options.enter ? ["--enter"] : []), options.tab));
      },
      press: function (key, tab) { return spark.browser.command(onTab(["press", key], tab)); },
      scroll: function (where, tab) { return spark.browser.command(onTab(["scroll", where], tab)); },
    },
    // The member's assistants (the assistant permission).
    assistant: {
      // Each {id, name, connected}.
      list: function () { return call("spark.assistant.list").then(function (r) { return r.assistants; }); },
      // A new conversation of the assistant's with the app's words and files from its folders ([{folder, path}]): {assistant, conversation}.
      start: function (assistant, prompt, options) {
        options = options || {};
        return call("spark.assistant.start", { assistant: assistant, prompt: String(prompt), title: options.title || "", files: options.files || [] });
      },
      // How a conversation the app started stands: {busy, waiting, text, error}.
      reply: function (assistant, conversation) { return call("spark.assistant.reply", { assistant: assistant, conversation: conversation }); },
    },
    ui: {
      openLink: function (url) { return call("spark.ui.openLink", { url: String(url) }); },
      copy: function (text) { return call("spark.ui.copy", { text: String(text) }); },
    },
    // A scheduled run (spark.ready gives {scheduled: {task, name, due}}) ends
    // with one of these, and a line on what was done or what went wrong.
    schedule: {
      done: function (text) { return call("spark.schedule.done", { text: String(text || "") }); },
      fail: function (text) { return call("spark.schedule.fail", { text: String(text || "") }); },
    },
  };

  spark.ready = call("spark.initialize").then(function (info) {
    applyContext(info && info.context);
    return info;
  });

  // Links open in the member's browser, after Spark asks them.
  document.addEventListener("click", function (event) {
    var target = event.target;
    while (target && target.nodeName !== "A") target = target.parentNode;
    if (!target || !target.href || event.defaultPrevented) return;
    if (/^https?:/i.test(target.href) && target.href.indexOf(location.origin + "/") !== 0) {
      event.preventDefault();
      spark.ui.openLink(target.href).catch(function () {});
    }
  });

  window.spark = spark;
})();
