/* ASG refresh check: watches the instance refresh of Auto Scaling groups in
   the member's AWS accounts, on the command line and in the console, asks an
   assistant when one makes no progress, and leaves a report on Confluence.
   It runs by hand ("Run now") or as the scheduled task watch-refresh. */
(function () {
  "use strict";
  var R = window.Refresh;
  var WORDS = window.Words.all;

  var lang = "en";
  function t(key, vars) {
    var text = (WORDS[lang] || WORDS.en)[key] || WORDS.en[key] || key;
    Object.keys(vars || {}).forEach(function (k) { text = text.split("{" + k + "}").join(String(vars[k])); });
    return text;
  }

  var state = {
    allowed: [], settings: R.settingsOf(null), accounts: [], assistants: [], plan: {},
    lastRun: null, running: false, stopping: false, log: [], problem: "", saved: false,
  };
  var $ = function (id) { return document.getElementById(id); };
  var allowed = function (p) { return state.allowed.indexOf(p) >= 0; };
  // A wait of one timer, cut short by Stop. In a scheduled run the page is
  // hidden, where a browser lets a chain of short timers fire once a minute
  // at most: a poll waits once, not second by second.
  var wake = null;
  function sleep(ms) {
    return new Promise(function (done) {
      var timer = setTimeout(finish, ms);
      function finish() { clearTimeout(timer); wake = null; done(); }
      wake = finish;
    });
  }
  function label(g) { return g.account + " / " + g.asg; }
  function message(err) { return err && err.message ? err.message : String(err); }

  // ---- the tools ---------------------------------------------------------------------------

  // aws-auth and Confluence answer in an envelope: {ok, data} or {ok: false, error}.
  async function tool(connector, args) {
    var r = await spark.connector.run(connector, args.concat(["--json"]));
    var env = null;
    try { env = JSON.parse(r.out); } catch (e) { env = null; }
    if (!env || typeof env !== "object") throw new Error(String(r.err || r.out || "no answer").trim().split("\n")[0] || "no answer");
    if (!env.ok) {
      var e = env.error || {};
      throw new Error(String(e.message || e.code || "failed") + (e.hint ? " " + e.hint : ""));
    }
    return env.data;
  }

  function profileOf(account) {
    var a = state.accounts.filter(function (x) { return x.name === account; })[0];
    return (a && a.profile) || account;
  }

  // The AWS command line, as the group's account, in its region: its JSON.
  async function aws(g, args) {
    var r = await spark.connector.run("aws", args.concat(["--profile", profileOf(g.account), "--region", g.region, "--output", "json"]));
    if (r.exit !== 0) throw new Error(label(g) + ": " + (String(r.err || r.out).trim().split("\n").filter(Boolean).pop() || "aws ended with " + r.exit));
    return JSON.parse(r.out || "{}");
  }

  async function signIn(accounts) {
    for (var i = 0; i < accounts.length; i++) {
      var a = accounts[i];
      var status = await tool("aws-auth", ["status", "--account", a]);
      if (!R.signedIn(status, a)) {
        log(t("signingIn", { account: a }));
        await tool("aws-auth", ["login", "--account", a]);
      }
    }
  }

  // Which AMI the group's refresh rolls out: the refresh's own launch
  // template while one goes on, else the group's.
  async function readPlan(g, refresh) {
    var group = R.groupOf(await aws(g, ["autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", g.asg]));
    if (!group) throw new Error(label(g) + ": no such group in " + g.region);
    if (refresh === undefined) {
      var newest = R.refreshToWatch(await aws(g, ["autoscaling", "describe-instance-refreshes", "--auto-scaling-group-name", g.asg, "--max-records", "5"]), 0);
      refresh = newest && !R.isOver(newest.Status) ? newest : null;
    }
    var template = R.launchTemplateOf(refresh, group);
    if (!template) throw new Error(label(g) + ": the group has no launch template");
    var image = R.imageOfTemplate(await aws(g, ["ec2", "describe-launch-template-versions"].concat(R.templateArgs(template), ["--versions", template.version])));
    if (!image) throw new Error(label(g) + ": its launch template names no AMI");
    if (image.parameter) {
      var p = await aws(g, ["ssm", "get-parameter", "--name", image.parameter]);
      image.id = p.Parameter && p.Parameter.Value;
    }
    var ami = R.imageOf(await aws(g, ["ec2", "describe-images", "--image-ids", image.id])) || { id: image.id, name: "" };
    template.resolved = image.version;
    return { group: group, refresh: refresh, template: template, ami: ami };
  }

  // ---- a run ------------------------------------------------------------------------------

  function log(line) {
    state.log.push({ at: Date.now(), line: line });
    if (state.log.length > 400) state.log.shift();
    render();
  }

  function stamp(ms) { return R.hk(ms).replace(/[-: ]/g, "").replace(/^(\d{8})/, "$1-"); }

  // fn for each group. A group that fails is left out of the rest of the run;
  // with tolerate, only once it failed that many times in a row (AWS throttles).
  async function each(results, fn, tolerate) {
    for (var i = 0; i < results.length; i++) {
      var r = results[i];
      try {
        await fn(r);
        r.errors = 0;
      } catch (err) {
        log(message(err));
        r.errors = (r.errors || 0) + 1;
        if (r.errors >= (tolerate || 1)) r.problem = message(err);
      }
    }
  }

  async function openConsoles(results) {
    if (!state.settings.consoles || !allowed("browser")) return;
    log(t("openingConsoles"));
    // A page that does not open costs the run its pictures, not the watch.
    for (var n = 0; n < results.length; n++) {
      var r = results[n], g = r.group;
      r.tabs = [];
      try {
        var first = await spark.browser.open(R.refreshPage(g), { aws: g.account, region: g.region });
        r.tabs.push({ tab: first.tab, what: "refresh" });
        // The second page is in the profile the first signed in.
        var second = await spark.browser.open(R.instancesPage(g), { profile: first.profile });
        r.tabs.push({ tab: second.tab, what: "instances" });
      } catch (err) {
        log(t("consoleFailed", { group: label(g), error: message(err) }));
      }
      // The console's navigation takes room the pages need: folded away, as an assistant would.
      var nav = 'button[aria-label*="Close"][aria-label*="navigation"]';
      for (var i = 0; i < r.tabs.length; i++) {
        try {
          if (await spark.browser.wait("", { selector: nav, timeout: 20, tab: r.tabs[i].tab })) await spark.browser.click(nav, r.tabs[i].tab);
        } catch (e) { /* a page without one */ }
      }
    }
    if (results.some(function (x) { return x.tabs.length; })) {
      try { await spark.browser.window([], { tile: true }); } catch (e) { log(message(e)); }
    }
  }

  async function shoot(r, dir, prefix) {
    var names = [];
    for (var i = 0; i < (r.tabs || []).length; i++) {
      var tab = r.tabs[i];
      try {
        await spark.browser.reload(tab.tab);
        var name = R.shotName(r.group, prefix + tab.what);
        await spark.browser.shot(tab.tab, "app", dir + "/" + name);
        names.push(name);
      } catch (e) { log(message(e)); }
    }
    return names;
  }

  async function onStall(r, dir, run) {
    var g = r.group, s = state.settings;
    log(t("stalledLine", { group: label(g), minutes: s.stallMinutes }));
    var n = r.stalls.length;
    var shots = await shoot(r, dir, "stall" + n + "-");
    r.shots = r.shots.concat(shots);
    var files = shots.map(function (name) { return { folder: "app", path: dir + "/" + name }; });
    try {
      var activities = await aws(g, ["autoscaling", "describe-scaling-activities", "--auto-scaling-group-name", g.asg, "--max-items", "20"]);
      var name = R.shotName(g, "activities" + n).replace(/\.png$/, ".json");
      await spark.files.writeText("app", dir + "/" + name, JSON.stringify(activities, null, 2));
      files.push({ folder: "app", path: dir + "/" + name });
    } catch (e) { log(message(e)); }
    if (s.assistant && allowed("assistant") && !r.conversation) {
      try {
        var c = await spark.assistant.start(s.assistant, R.stallPrompt(r, s.stallMinutes),
          { title: g.account + " " + g.asg + " · " + R.hk(Date.now()), files: files });
        r.conversation = c.conversation;
        run.assistant = s.assistant;
        log(t("handedOff", { group: label(g), assistant: s.assistant }));
      } catch (e) { log(message(e)); }
    }
  }

  async function report(run, dir) {
    var s = state.settings;
    run.results.forEach(function (r) { r.summary = R.cliSummary(r); });
    await spark.files.writeText("app", dir + "/summary.json", JSON.stringify(run, null, 2));
    await spark.files.writeText("app", dir + "/page.xml", R.reportStorage(run));
    if (!s.confluence.space || !allowed("connector:confluence")) {
      log(t("noSpace"));
      return;
    }
    log(t("writingReport"));
    var groups = run.results.map(function (r) { return r.group.asg; }).filter(function (v, i, a) { return a.indexOf(v) === i; });
    var title = "ASG refresh " + R.hk(run.started) + " HKT · " + groups.join(", ");
    var args = ["page", "create", "--space", s.confluence.space, "--title", title, "--body-file", dir + "/page.xml"];
    if (s.confluence.parentId) args.push("--parent-id", s.confluence.parentId);
    var page = await tool("confluence", args);
    var files = ["summary.json"];
    run.results.forEach(function (r) { files = files.concat(r.shots || []); });
    for (var i = 0; i < files.length; i++) {
      await tool("confluence", ["page", "attachment", "upload", "--page-id", String(page.id), "--file", dir + "/" + files[i]]);
    }
    var links = page._links || {};
    run.page = (links.base || "") + (links.webui || "");
    log(t("reportDone", { url: run.page || page.id }));
  }

  async function watch(scheduled) {
    var s = state.settings;
    if (!s.groups.length) throw new Error(t("needGroups"));
    state.running = true;
    state.stopping = false;
    state.log = [];
    var started = Date.now();
    var dir = "runs/" + stamp(started);
    var run = { started: started, stallMinutes: s.stallMinutes, results: s.groups.map(function (g) {
      return { group: g, history: [], stalls: [], shots: [], expected: s.expected[R.groupKey(g)] || null };
    }) };
    state.lastRun = run;
    render();
    try {
      var accounts = s.groups.map(function (g) { return g.account; }).filter(function (v, i, a) { return a.indexOf(v) === i; });
      await signIn(accounts);
      // The AMI each group is to get, at the start of the run.
      await each(run.results, async function (r) {
        log(t("readingPlan", { group: label(r.group) }));
        var plan = await readPlan(r.group);
        Object.assign(r, { ami: plan.ami, template: plan.template, instances: R.instancesOf(plan.group) });
        log(t("plan", { group: label(r.group), id: plan.ami.id, name: plan.ami.name, template: plan.template.name || plan.template.id, version: plan.template.resolved }));
        if (r.expected && r.expected.id !== plan.ami.id) {
          r.mismatch = true;
          log(t("mismatch", { group: label(r.group), id: plan.ami.id, expected: r.expected.id }));
        }
      });
      await openConsoles(run.results);

      var polls = 0;
      while (!state.stopping) {
        var now = Date.now();
        await each(run.results.filter(function (r) { return !r.done && !r.problem; }), async function (r) {
          var g = r.group;
          var data = await aws(g, ["autoscaling", "describe-instance-refreshes", "--auto-scaling-group-name", g.asg, "--max-records", "5"]);
          if (!r.refresh) {
            var found = R.refreshToWatch(data, 0);
            // A refresh that was over before the run began is not this run's.
            if (found && (!R.isOver(found.Status) || Date.parse(found.StartTime) >= started - 10 * 60000)) {
              // The AMI of the refresh's own launch template.
              var plan = await readPlan(g, found);
              r.refresh = found;
              r.started = Date.parse(found.StartTime) || now;
              r.lastChange = now;
              log(t("watching", { group: label(g), id: found.InstanceRefreshId, status: found.Status }));
              if (plan.ami.id !== (r.ami && r.ami.id)) {
                Object.assign(r, { ami: plan.ami, template: plan.template });
                log(t("plan", { group: label(g), id: plan.ami.id, name: plan.ami.name, template: plan.template.name || plan.template.id, version: plan.template.resolved }));
              }
              r.mismatch = Boolean(r.expected && r.expected.id !== r.ami.id);
              if (r.mismatch) log(t("mismatch", { group: label(g), id: r.ami.id, expected: r.expected.id }));
            } else {
              if (polls === 0) log(t("waitingStart", { group: label(g) }));
              if (now - started > s.startWaitMinutes * 60000) {
                r.done = true;
                log(t("noRefresh", { group: label(g), minutes: s.startWaitMinutes }));
              }
              return;
            }
          }
          r.refresh = R.refreshesOf(data).filter(function (x) { return x.InstanceRefreshId === r.refresh.InstanceRefreshId; })[0] || r.refresh;
          var group = R.groupOf(await aws(g, ["autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", g.asg]));
          r.instances = R.instancesOf(group);
          var line = R.progressOf(r.refresh, group);
          if (line !== r.line) {
            r.line = line;
            r.lastChange = now;
            r.stalling = false;
            var said = r.refresh.Status + " " + (r.refresh.PercentageComplete || 0) + "%, " + r.instances.inService + "/" + r.instances.total + " in service";
            r.history.push({ at: now, line: said });
            log(t("progress", { group: label(g), line: said }));
          }
          if (R.isOver(r.refresh.Status)) {
            r.done = true;
            r.ended = Date.parse(r.refresh.EndTime) || now;
            log(t("finished", { group: label(g), status: r.refresh.Status + (r.refresh.StatusReason ? " – " + r.refresh.StatusReason : "") }));
          } else if (!r.stalling && R.stalled(r.lastChange, now, s.stallMinutes)) {
            r.stalling = true;
            r.stalls.push(now);
            await onStall(r, dir, run);
          }
        }, 5);
        if (run.results.every(function (r) { return r.done || r.problem; })) break;
        if (Date.now() - started > s.limitMinutes * 60000) {
          run.results.forEach(function (r) { if (!r.done) r.timedOut = true; });
          log(t("timedOut", { minutes: s.limitMinutes }));
          break;
        }
        polls++;
        // The console pages show what is now, now and then.
        if (polls % 5 === 0) {
          run.results.forEach(function (r) { (r.tabs || []).forEach(function (tab) { spark.browser.reload(tab.tab).catch(function () {}); }); });
        }
        render();
        if (!state.stopping) await sleep(s.pollSeconds * 1000);
      }
      if (state.stopping) log(t("stopped"));

      log(t("takingShots"));
      await each(run.results, async function (r) {
        r.shots = r.shots.concat(await shoot(r, dir, "end-"));
        if (r.conversation) {
          try {
            // An answer still being written is waited for, a few minutes at most.
            var reply = await spark.assistant.reply(run.assistant, r.conversation);
            for (var w = 0; reply.busy && w < 6; w++) {
              await sleep(30000);
              reply = await spark.assistant.reply(run.assistant, r.conversation);
            }
            if (reply.text && !reply.busy) r.analysis = reply.text;
          } catch (e) { log(message(e)); }
        }
      });
      run.ended = Date.now();
      run.ok = R.runOk(run.results) && !run.results.some(function (r) { return r.problem; });
      await report(run, dir);
      log(run.ok ? t("done") : t("notDone"));
    } finally {
      run.ended = run.ended || Date.now();
      state.running = false;
      await spark.storage.set("lastRun", run).catch(function () {});
      render();
    }
    return run;
  }

  // ---- what the member sees ------------------------------------------------------------------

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
      if (c !== null && c !== undefined && c !== false) el.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
    });
    return el;
  }

  function fill(el, children) {
    el.textContent = "";
    children.forEach(function (c) { if (c) el.appendChild(c); });
  }

  function guard(fn) {
    return function () {
      state.problem = "";
      Promise.resolve().then(fn).catch(function (err) { state.problem = message(err); render(); });
    };
  }

  async function save() {
    state.settings = R.settingsOf(state.settings);
    await spark.storage.set("settings", state.settings);
  }

  // A control under its label, with a line of help under it where it needs one.
  function field(key, control, hint) {
    return h("label", { class: "field" }, [t(key), control, hint ? h("small", { text: t(hint) }) : null]);
  }

  function number(key, min, max, hint) {
    return field(key, h("input", { type: "number", min: min, max: max, value: String(state.settings[key]),
      onchange: function (e) { state.settings[key] = Number(e.target.value); } }), hint);
  }

  // Rows of the same things are a table: its headings stand over its columns by themselves.
  // In a panel too narrow for it, it scrolls in a box of its own. A heading of null is over
  // a column as narrow as what it holds (a button), whose cells are "fit" too.
  function table(heads, rows, cls) {
    return h("div", { class: "scroll" }, [h("table", { class: cls }, [
      h("thead", {}, [h("tr", {}, heads.map(function (text) { return h("th", { class: text === null ? "fit" : "", text: text || "" }); }))]),
      h("tbody", {}, rows),
    ])]);
  }

  function groupsCard() {
    var s = state.settings;
    var rows = s.groups.map(function (g, i) {
      return h("tr", {}, [
        h("td", {}, [h("select", { "aria-label": t("account"), onchange: function (e) { g.account = e.target.value; } }, state.accounts.map(function (a) {
          var o = h("option", { value: a.name, text: a.name + (a.account_id ? " (" + a.account_id + ")" : "") });
          o.selected = a.name === g.account;
          return o;
        }))]),
        h("td", {}, [h("input", { "aria-label": t("region"), value: g.region, placeholder: "ap-east-1", onchange: function (e) { g.region = e.target.value.trim(); } })]),
        h("td", {}, [h("input", { "aria-label": t("asg"), value: g.asg, placeholder: "web-asg", onchange: function (e) { g.asg = e.target.value.trim(); } })]),
        h("td", { class: "fit" }, [h("button", { text: t("remove"), onclick: function () { s.groups.splice(i, 1); render(); } })]),
      ]);
    });
    return h("section", { class: "card stack" }, [
      h("h2", { text: t("groups") }),
      state.accounts.length ? null : h("p", { class: "notice", text: t("noAccounts") }),
      rows.length ? table([t("account"), t("region"), t("asg"), null], rows, "groups") : null,
      h("div", { class: "row" }, [h("button", { text: t("addGroup"), disabled: !state.accounts.length, onclick: function () {
        var a = state.accounts[0];
        s.groups.push({ account: a.name, region: (a.regions && a.regions[0]) || "ap-east-1", asg: "" });
        render();
      } })]),
      h("h2", { text: t("timing") }),
      h("div", { class: "form" }, [
        number("stallMinutes", 5, 60, "stallHint"), number("pollSeconds", 30, 300), number("startWaitMinutes", 0, 180, "startWaitHint"), number("limitMinutes", 15, 720),
        allowed("browser") ? h("label", { class: "check" }, [h("input", { type: "checkbox", checked: s.consoles, onchange: function (e) { s.consoles = e.target.checked; } }), t("consoles")]) : null,
      ]),
      h("h2", { text: t("report") }),
      h("div", { class: "form" }, [
        field("space", h("input", { value: s.confluence.space, placeholder: "OPS", onchange: function (e) { s.confluence.space = e.target.value.trim(); } })),
        field("parentId", h("input", { value: s.confluence.parentId, onchange: function (e) { s.confluence.parentId = e.target.value.trim(); } }), "optional"),
        allowed("assistant") ? field("assistant", h("select", { onchange: function (e) { s.assistant = e.target.value; } },
          [h("option", { value: "", text: t("noAssistant") })].concat(state.assistants.map(function (a) {
            var o = h("option", { value: a.id, text: a.name });
            o.selected = a.id === s.assistant;
            return o;
          }))), "assistantHint") : null,
      ]),
      h("div", { class: "row" }, [
        h("button", { class: "primary", text: t("save"), onclick: guard(async function () {
          var bad = state.settings.groups.filter(function (g) { return g.asg && !R.validGroup(g); })[0];
          if (bad) throw new Error(t("badGroup", { group: bad.region + " / " + bad.asg }));
          await save();
          state.saved = true;
          render();
          setTimeout(function () { state.saved = false; render(); }, 2000);
        }) }),
        state.saved ? h("span", { class: "muted", text: t("saved") }) : null,
      ]),
    ]);
  }

  function planCard() {
    var s = state.settings;
    var named = s.groups.filter(function (g) { return g.asg; });
    var rows = named.map(function (g) {
      var key = R.groupKey(g), p = state.plan[key], e = s.expected[key];
      var differs = p && p.ami && e && e.id !== p.ami.id;
      return h("tr", {}, [
        h("td", { text: label(g) + " (" + g.region + ")" }),
        h("td", { text: p ? (p.error || p.ami.id) : "" }),
        h("td", { text: p && p.ami ? p.ami.name : "" }),
        h("td", { text: p && p.template ? (p.template.name || p.template.id) + " v" + p.template.resolved : "" }),
        h("td", { class: differs ? "bad" : "muted", text: differs ? t("differs", { id: e.id }) : e ? t("confirmed", { when: R.hk(e.at) }) : t("notConfirmed") }),
      ]);
    });
    var known = named.filter(function (g) { var p = state.plan[R.groupKey(g)]; return p && p.ami; });
    return h("section", { class: "card stack" }, [
      h("h2", { text: t("planned") }),
      h("p", { class: "muted", text: t("plannedIntro") }),
      rows.length ? table([t("colGroup"), "AMI", t("colAmiName"), t("colTemplate"), t("colState")], rows) : null,
      h("div", { class: "row" }, [
        h("button", { text: t("check"), disabled: state.running || !named.length, onclick: guard(async function () {
          await save();
          var groups = state.settings.groups;
          await signIn(groups.map(function (g) { return g.account; }).filter(function (v, i, a) { return a.indexOf(v) === i; }));
          for (var i = 0; i < groups.length; i++) {
            var g = groups[i];
            try { state.plan[R.groupKey(g)] = await readPlan(g); } catch (err) { state.plan[R.groupKey(g)] = { error: message(err) }; }
            render();
          }
        }) }),
        h("button", { class: "primary", text: t("confirm"), disabled: state.running || !known.length, onclick: guard(async function () {
          known.forEach(function (g) {
            var p = state.plan[R.groupKey(g)];
            state.settings.expected[R.groupKey(g)] = { id: p.ami.id, name: p.ami.name, at: Date.now() };
          });
          await save();
          render();
        }) }),
      ]),
    ]);
  }

  function runCard() {
    var run = state.lastRun;
    if (!run) return h("section", { class: "card stack" }, [h("h2", { text: t("lastRun") }), h("p", { class: "muted", text: t("noRun") })]);
    var dir = "runs/" + stamp(run.started);
    var rows = (run.results || []).map(function (r) {
      return h("tr", {}, [
        h("td", { text: label(r.group) }),
        h("td", { class: r.mismatch || (r.refresh && R.isOver(r.refresh.Status) && !R.isGood(r.refresh.Status)) ? "bad" : "", text: R.outcomeOf(r) }),
        h("td", { text: r.ami ? r.ami.id + " · " + r.ami.name : "" }),
        h("td", { text: r.refresh ? (r.refresh.PercentageComplete || 0) + "%" : "" }),
        h("td", { text: r.conversation ? t("conversation", { assistant: run.assistant }) : "" }),
      ]);
    });
    var shots = h("div", { class: "shots" }, []);
    (run.results || []).forEach(function (r) {
      (r.shots || []).forEach(function (name) {
        var img = h("img", { alt: name, title: name });
        spark.files.url("app", dir + "/" + name).then(function (u) { img.src = u; }).catch(function () {});
        shots.appendChild(img);
      });
    });
    return h("section", { class: "card stack" }, [
      h("h2", { text: t("lastRun") + " · " + R.hk(run.started) + (state.running ? " · " + t("running") : "") }),
      rows.length ? table([t("colGroup"), t("outcome"), "AMI", t("colProgress"), ""], rows) : null,
      run.page ? h("p", {}, [t("page") + ": ", h("a", { href: run.page, text: run.page })]) : null,
      shots.childElementCount ? h("h3", { text: t("shots") }) : null,
      shots.childElementCount ? shots : null,
      state.log.length ? h("h3", { text: t("log") }) : null,
      state.log.length ? h("pre", { class: "log", text: state.log.map(function (l) { return R.hk(l.at).slice(11) + "  " + l.line; }).join("\n") }) : null,
    ]);
  }

  function render() {
    document.title = t("title");
    fill($("app"), [
      h("header", { class: "stack" }, [
        h("div", { class: "row spread nowrap" }, [
          h("h1", { text: t("title") }),
          state.running
            ? h("button", { text: t("stop"), onclick: function () { state.stopping = true; if (wake) wake(); } })
            : h("button", { class: "primary", text: t("runNow"), disabled: !state.settings.groups.length, onclick: guard(async function () {
              await save();
              await watch(false);
            }) }),
        ]),
        h("p", { class: "muted", text: t("intro") }),
      ]),
      state.problem ? h("p", { class: "notice bad", text: state.problem }) : null,
      runCard(),
      planCard(),
      groupsCard(),
    ]);
  }

  // A scheduled run: no one sees this page. It watches, writes the report,
  // and says how it went.
  async function scheduledRun(task) {
    try {
      if (task.task !== "watch-refresh") throw new Error("ASG refresh check has no task " + task.task);
      var run = await watch(true);
      var line = (run.ok ? t("done") : t("notDone")) + (run.page ? " " + run.page : "");
      if (run.ok) await spark.schedule.done(line);
      else await spark.schedule.fail(line);
    } catch (err) {
      await spark.schedule.fail(message(err));
    }
  }

  spark.onContext(function (c) { lang = WORDS[c.language] ? c.language : "en"; render(); });
  spark.ready.then(async function (info) {
    lang = WORDS[spark.context.language] ? spark.context.language : "en";
    state.allowed = info.permissions || [];
    state.settings = R.settingsOf(await spark.storage.get("settings"));
    state.lastRun = await spark.storage.get("lastRun");
    try { state.accounts = ((await tool("aws-auth", ["account", "list"])).accounts || []).filter(function (a) { return a.enabled !== false; }); } catch (e) { state.problem = message(e); }
    if (allowed("assistant")) {
      try { state.assistants = await spark.assistant.list(); } catch (e) { /* none here */ }
    }
    render();
    if (info.scheduled) await scheduledRun(info.scheduled);
  }).catch(function (err) { state.problem = message(err); render(); });
})();
