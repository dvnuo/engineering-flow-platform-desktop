// Tests of ASG refresh check's parts that need no page (refresh.js), its
// words and its manifest. node examples/apps/refresh_test.js
"use strict";
const assert = require("assert");
const fs = require("fs");
const path = require("path");

const R = require("./asg-refresh-check/refresh.js");
const W = require("./asg-refresh-check/i18n.js");

let failed = 0;
function test(name, fn) {
  try {
    fn();
    console.log("ok   " + name);
  } catch (err) {
    failed++;
    console.log("FAIL " + name + "\n     " + (err && err.stack ? err.stack.split("\n").slice(0, 3).join("\n     ") : err));
  }
}

const read = (file) => fs.readFileSync(path.join(__dirname, "asg-refresh-check", file), "utf8");
const g = { account: "prod", region: "ap-east-1", asg: "web-asg" };

test("the manifest, the page and the words", () => {
  const m = JSON.parse(read("efp-app.json"));
  assert.deepStrictEqual(m.permissions, ["connector:aws", "connector:confluence", "browser", "assistant"]);
  assert.deepStrictEqual(m.scheduled.map((s) => s.id), ["watch-refresh"]);
  assert.ok(fs.existsSync(path.join(__dirname, "asg-refresh-check", m.icon)));
  const page = read(m.entry);
  for (const script of ["./_spark/spark-app.js", "./refresh.js", "./i18n.js", "./app.js"]) assert.ok(page.includes('src="' + script + '"'), script);
  // Each language has every word, and every word the page uses is there.
  const keys = Object.keys(W.all.en).sort();
  for (const lang of ["zh-Hans", "zh-Hant-HK"]) assert.deepStrictEqual(Object.keys(W.all[lang]).sort(), keys, lang);
  const used = new Set([...read("app.js").matchAll(/\bt\("(\w+)"/g)].map((x) => x[1]));
  for (const key of used) assert.ok(W.all.en[key], "app.js uses " + key);
  // Every {name} of a word is in each language's.
  for (const key of keys) {
    const names = (text) => (text.match(/\{\w+\}/g) || []).sort().join();
    for (const lang of ["zh-Hans", "zh-Hant-HK"]) assert.strictEqual(names(W.all[lang][key]), names(W.all.en[key]), lang + " " + key);
  }
});

test("the refresh to watch is the newest", () => {
  const data = { InstanceRefreshes: [
    { InstanceRefreshId: "old", StartTime: "2026-12-01T01:00:00Z", Status: "Successful" },
    { InstanceRefreshId: "new", StartTime: "2026-12-08T01:00:00Z", Status: "InProgress" },
  ] };
  assert.strictEqual(R.refreshToWatch(data, 0).InstanceRefreshId, "new");
  assert.strictEqual(R.refreshToWatch(data, Date.parse("2026-12-08T02:00:00Z")), null);
  assert.strictEqual(R.refreshToWatch({}, 0), null);
  assert.ok(R.isOver("Successful") && R.isOver("RollbackFailed") && !R.isOver("InProgress") && !R.isOver("Pending"));
  assert.ok(R.isGood("Successful") && !R.isGood("Cancelled"));
});

test("the launch template a refresh puts on the instances", () => {
  const group = { LaunchTemplate: { LaunchTemplateId: "lt-1", LaunchTemplateName: "web", Version: "$Latest" } };
  assert.deepStrictEqual(R.launchTemplateOf(null, group), { id: "lt-1", name: "web", version: "$Latest" });
  // The refresh's own configuration comes first.
  const refresh = { DesiredConfiguration: { LaunchTemplate: { LaunchTemplateName: "web", Version: 8 } } };
  assert.deepStrictEqual(R.launchTemplateOf(refresh, group), { id: "", name: "web", version: "8" });
  // A mixed instances policy names it one level down.
  const mixed = { MixedInstancesPolicy: { LaunchTemplate: { LaunchTemplateSpecification: { LaunchTemplateId: "lt-2" } } } };
  assert.deepStrictEqual(R.launchTemplateOf(null, mixed), { id: "lt-2", name: "", version: "$Default" });
  assert.strictEqual(R.launchTemplateOf(null, { LaunchConfigurationName: "old" }), null);
  assert.deepStrictEqual(R.templateArgs({ id: "lt-1", name: "web" }), ["--launch-template-id", "lt-1"]);
  assert.deepStrictEqual(R.templateArgs({ id: "", name: "web" }), ["--launch-template-name", "web"]);
});

test("the AMI of a launch template and of describe-images", () => {
  const v = (image) => ({ LaunchTemplateVersions: [{ VersionNumber: 7, LaunchTemplateData: { ImageId: image } }] });
  assert.deepStrictEqual(R.imageOfTemplate(v("ami-0abc")), { id: "ami-0abc", version: 7 });
  assert.deepStrictEqual(R.imageOfTemplate(v("resolve:ssm:/golden/web/latest")), { parameter: "/golden/web/latest", version: 7 });
  assert.deepStrictEqual(R.imageOfTemplate(v("resolve:ssm:/golden/web:3")), { parameter: "/golden/web", version: 7 });
  assert.strictEqual(R.imageOfTemplate({ LaunchTemplateVersions: [{ LaunchTemplateData: {} }] }), null);
  assert.deepStrictEqual(R.imageOf({ Images: [{ ImageId: "ami-0abc", Name: "web-golden", CreationDate: "2026-12-08" }] }),
    { id: "ami-0abc", name: "web-golden", created: "2026-12-08" });
  assert.strictEqual(R.imageOf({ Images: [] }), null);
});

test("progress is anything that moves; a stall is none for long enough", () => {
  const refresh = { Status: "InProgress", PercentageComplete: 50, InstancesToUpdate: 2 };
  const group = { Instances: [
    { InstanceId: "i-1", LifecycleState: "InService", HealthStatus: "Healthy", LaunchTemplate: { Version: "7" } },
    { InstanceId: "i-2", LifecycleState: "Pending", HealthStatus: "Healthy", LaunchTemplate: { Version: "7" } },
  ] };
  const before = R.progressOf(refresh, group);
  assert.strictEqual(R.progressOf(refresh, { Instances: group.Instances.slice().reverse() }), before, "order is not progress");
  group.Instances[1].LifecycleState = "InService";
  assert.notStrictEqual(R.progressOf(refresh, group), before);
  assert.deepStrictEqual(R.instancesOf(group), { total: 2, inService: 2, pending: 0, other: 0 });
  assert.ok(!R.stalled(0, 9 * 60000, 10) && R.stalled(0, 10 * 60000, 10));
});

test("an account is signed in with more than five minutes left", () => {
  const status = (p) => ({ profiles: [Object.assign({ account: "prod", present: true, expired: false, seconds_remaining: 3000 }, p)] });
  assert.ok(R.signedIn(status({}), "prod"));
  assert.ok(!R.signedIn(status({}), "dev"));
  assert.ok(!R.signedIn(status({ expired: true }), "prod"));
  assert.ok(!R.signedIn(status({ present: false }), "prod"));
  assert.ok(!R.signedIn(status({ seconds_remaining: 120 }), "prod"));
  assert.ok(!R.signedIn(null, "prod"));
});

test("settings: no progress for 5 to 60 minutes is a stall", () => {
  const s = R.settingsOf(null);
  assert.strictEqual(s.stallMinutes, 10);
  assert.deepStrictEqual(s.groups, []);
  assert.strictEqual(R.settingsOf({ stallMinutes: 2 }).stallMinutes, 5);
  assert.strictEqual(R.settingsOf({ stallMinutes: 600 }).stallMinutes, 60);
  assert.strictEqual(R.settingsOf({ stallMinutes: "x" }).stallMinutes, 10);
  assert.strictEqual(R.settingsOf({ pollSeconds: 1 }).pollSeconds, 30);
  assert.strictEqual(R.settingsOf({ consoles: false }).consoles, false);
  const kept = R.settingsOf({ groups: [{ account: "prod", region: " ap-east-1 ", asg: "web-asg " }, { account: "prod", region: "", asg: "x" }] });
  assert.deepStrictEqual(kept.groups, [g]);
  assert.ok(R.validGroup(g));
  assert.ok(!R.validGroup({ region: "Hong Kong", asg: "web" }));
  assert.ok(!R.validGroup({ region: "ap-east-1", asg: "web asg" }));
});

test("the console pages", () => {
  assert.strictEqual(R.refreshPage(g), "https://ap-east-1.console.aws.amazon.com/ec2/home?region=ap-east-1#AutoScalingGroupDetails:id=web-asg;view=instanceRefresh");
  assert.ok(R.instancesPage(g).endsWith("#Instances:tag:aws:autoscaling:groupName=web-asg"));
  assert.strictEqual(R.shotName(g, "end-refresh"), "prod-ap-east-1-web-asg-end-refresh.png");
  assert.strictEqual(R.shotName({ account: "a b", region: "r", asg: "x/y" }, "s"), "a_b-r-x_y-s.png");
});

test("the outcome and the report", () => {
  const good = { group: g, refresh: { InstanceRefreshId: "r1", Status: "Successful", PercentageComplete: 100 },
    ami: { id: "ami-1", name: "web <golden>" }, expected: { id: "ami-1" }, shots: ["a.png"], stalls: [], history: [] };
  const wrong = Object.assign({}, good, { mismatch: true, group: { account: "dev", region: "ap-east-1", asg: "api" } });
  const none = { group: g };
  assert.strictEqual(R.outcomeOf(good), "Successful");
  assert.strictEqual(R.outcomeOf(wrong), "AMI differs");
  assert.strictEqual(R.outcomeOf(none), "No refresh");
  assert.strictEqual(R.outcomeOf({ group: g, refresh: { Status: "InProgress" }, timedOut: true }), "Still running");
  assert.strictEqual(R.outcomeOf({ group: g, problem: "throttled" }), "Not checked");
  assert.strictEqual(R.outcomeOf({ group: g, problem: "x", refresh: { Status: "Successful" } }), "Successful");
  assert.ok(R.reportStorage({ results: [{ group: g, problem: "a <b>" }] }).includes("Could not be checked: a &lt;b&gt;"));
  assert.ok(R.runOk([good]));
  assert.ok(!R.runOk([good, wrong]));
  assert.ok(!R.runOk([]));
  good.summary = "a ]]> b";
  good.analysis = "line one\nline <two>";
  const page = R.reportStorage({ ok: true, started: Date.parse("2026-12-08T01:00:00Z"), ended: Date.parse("2026-12-08T02:00:00Z"),
    stallMinutes: 10, results: [good] });
  assert.ok(page.includes("web &lt;golden&gt;"), "escaped");
  assert.ok(page.includes('<ri:attachment ri:filename="a.png"/>'));
  assert.ok(page.includes("09:00") && page.includes("10:00"), "Hong Kong time");
  assert.ok(page.includes("a ]]]]><![CDATA[> b"), "a CDATA end in the summary is split");
  assert.ok(page.includes("line one<br/>line &lt;two&gt;"));
  assert.strictEqual(R.hk(Date.parse("2026-12-08T16:30:00Z")), "2026-12-09 00:30");
});

test("what the assistant is asked", () => {
  const r = { group: g, refresh: { InstanceRefreshId: "r1", Status: "InProgress", PercentageComplete: 50, InstancesToUpdate: 2 },
    ami: { id: "ami-1", name: "web" }, template: { name: "web", version: "$Latest", resolved: 7 },
    instances: { total: 4, inService: 3, pending: 1, other: 0 }, history: [{ at: 0, line: "InProgress 50%" }] };
  const prompt = R.stallPrompt(r, 10);
  assert.ok(prompt.includes("no progress for 10 minutes"));
  assert.ok(prompt.includes("change nothing"));
  assert.ok(prompt.includes("launch template web version 7"), "the version it resolved to");
  assert.ok(prompt.includes("Instances: 4 (3 in service, 1 pending, 0 other)"));
});

if (failed) {
  console.log(failed + " failed");
  process.exit(1);
}
console.log("all passed");
