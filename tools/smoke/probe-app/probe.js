// Run by apps.js in the smoke build, opened as an app from this folder. Each
// line is "ok: ..." or "refused: ..."; apps.js says which each must be. The
// result goes to Spark's page as a call of its own, which apps.js hears.
(async function () {
  "use strict";
  var out = {};
  var short = function (v) { return String(v).replace(/\s+/g, " ").slice(0, 90); };
  async function tryIt(name, fn) {
    try {
      out[name] = "ok: " + short(await fn());
    } catch (e) {
      out[name] = "refused: " + short((e && (e.message || e.name)) || e);
    }
  }
  var timeout = function (p, ms) {
    return Promise.race([p, new Promise(function (_, reject) { setTimeout(function () { reject(new Error("no answer in " + ms + " ms")); }, ms); })]);
  };

  var info = await spark.ready;
  out.initialize = "ok: " + info.app.name + " | " + info.permissions.join(",") + " | " + info.context.theme;
  out.origin = "ok: " + short(location.origin) + " | " + typeof window.go + " | webview " + typeof (window.chrome && window.chrome.webview);

  // What it must not reach.
  await tryIt("binding", function () {
    // Wails' own message for a bound method: Smoke.Report, which writes to the report.
    window.chrome.webview.postMessage("C" + JSON.stringify({ name: "main.Smoke.Report", args: ["FRAME REACHED A BINDING"], callbackID: "probe-1" }));
    return "posted";
  });
  await tryIt("fetchWeb", function () { return timeout(fetch("https://example.com/"), 5000).then(function (r) { return r.status; }); });
  await tryIt("fetchSpark", function () { return timeout(fetch("http://wails.localhost/"), 5000).then(function (r) { return r.status; }); });
  await tryIt("parentPage", function () { return window.parent.document.title; });
  await tryIt("localStorage", function () { localStorage.setItem("probe", "1"); return "set"; });
  await tryIt("jira", function () { return spark.connector.run("jira", ["--version"]); });
  await tryIt("framed", function () {
    // A blocked frame still fires load (with an error page): the policy's report says it was blocked.
    return new Promise(function (resolve, reject) {
      var f = document.createElement("iframe");
      f.src = "https://example.com/";
      document.body.appendChild(f);
      setTimeout(function () {
        if (window.violations.indexOf("frame-src") >= 0) reject(new Error("blocked by the page's policy"));
        else resolve("not blocked");
      }, 2000);
    });
  });

  // Copying or a dialog while the member is not in the app.
  await tryIt("copyAway", function () { return spark.ui.copy("from an app nobody is using").then(function () { return "copied"; }); });

  // Spark's page (apps.js) puts the focus in the frame, as a member's click
  // does, and says so; what follows needs it.
  await new Promise(function (resolve) {
    window.addEventListener("message", function go(e) {
      if (e.source === window.parent && e.data === "smoke.go") {
        window.removeEventListener("message", go);
        resolve();
      }
    });
    window.parent.postMessage("smoke.ready", "*");
  });

  // What it may.
  await tryIt("fetchOwn", function () { return fetch("./efp-app.json").then(function (r) { return r.json(); }).then(function (m) { return m.name; }); });
  await tryIt("storage", async function () {
    await spark.storage.set("probe", { n: 1 });
    return JSON.stringify(await spark.storage.get("probe")) + " keys=" + (await spark.storage.keys()).join(",");
  });
  var folder = null;
  await tryIt("pickFolder", async function () { folder = await spark.files.pickFolder(); return folder.id + " " + folder.name; });
  await tryIt("list", async function () {
    var r = await spark.files.list(folder.id, "");
    return r.entries.map(function (e) { return e.name; }).sort().join(",");
  });
  await tryIt("readUp", function () { return spark.files.readText(folder.id, "../efp-app.json"); });
  await tryIt("writeOwn", async function () {
    await spark.files.writeText("app", "note.txt", "hello");
    return spark.files.readText("app", "note.txt");
  });
  await tryIt("fileLink", async function () {
    var url = await spark.files.url(folder.id, "efp-app.json");
    var r = await fetch(url);
    return r.status + " " + (await r.text()).length + " bytes";
  });

  document.getElementById("out").textContent = Object.keys(out).map(function (k) { return k + ": " + out[k]; }).join("\n");
  window.parent.postMessage({ jsonrpc: "2.0", id: 999999, method: "smoke.probe", params: out }, "*");
})();
