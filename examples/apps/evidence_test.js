// Tests of the three evidence apps (Phone screenshots, Stitch and compress,
// Upload evidence): their parts that need no page, their words, and the
// shared files each app has a copy of. node examples/apps/evidence_test.js
"use strict";
const assert = require("assert");
const fs = require("fs");
const path = require("path");
const zlib = require("zlib");

const APPS = ["phone-screenshots", "stitch-and-compress", "upload-evidence"];
const E = require("./phone-screenshots/shared/evidence.js");
const S = require("./stitch-and-compress/stitch.js");
const U = require("./upload-evidence/upload.js");
const P = require("./phone-screenshots/split.js");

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

const read = (app, file) => fs.readFileSync(path.join(__dirname, app, file), "utf8");

test("each app's shared files are the same", () => {
  for (const file of ["ui.css", "ui.js", "evidence.js"]) {
    const first = read(APPS[0], "shared/" + file);
    for (const app of APPS.slice(1)) assert.strictEqual(read(app, "shared/" + file), first, app + "/shared/" + file + " differs from " + APPS[0] + "'s");
  }
});

test("each app's page, manifest and files", () => {
  const permissions = {
    "phone-screenshots": ["files", "device", "model"],
    "stitch-and-compress": ["files"],
    "upload-evidence": ["files", "model", "connector:jira", "connector:confluence"],
  };
  for (const app of APPS) {
    const manifest = JSON.parse(read(app, "efp-app.json"));
    assert.strictEqual(manifest.type, "spark", app);
    assert.deepStrictEqual(manifest.permissions, permissions[app], app);
    assert.ok(fs.existsSync(path.join(__dirname, app, manifest.icon)), app + " icon");
    const html = read(app, manifest.entry);
    assert.ok(html.indexOf("<title>" + manifest.name + "</title>") > 0, app + " title");
    for (const m of html.matchAll(/(?:src|href)="\.\/([^"]+)"/g)) {
      if (m[1].startsWith("_spark/")) continue;
      assert.ok(fs.existsSync(path.join(__dirname, app, m[1])), app + " " + m[1]);
    }
  }
});

test("every word an app asks for, in every language", () => {
  for (const app of APPS) {
    const T = require("./" + app + "/i18n.js");
    const en = Object.keys(T.languages.en).sort();
    for (const lang of Object.keys(T.languages)) assert.deepStrictEqual(Object.keys(T.languages[lang]).sort(), en, app + " " + lang);
    const asked = new Set(["ok", "cancel", "close", "failed", "busy"]); // ui.js's
    for (const m of read(app, "app.js").matchAll(/\bt\("(\w+)"/g)) asked.add(m[1]);
    for (const key of asked) assert.ok(en.indexOf(key) >= 0, app + " has no word " + key);
    assert.deepStrictEqual(Object.keys(T.languages).sort(), ["en", "zh-Hans", "zh-Hant-HK"]);
  }
  const T = require("./phone-screenshots/i18n.js");
  assert.strictEqual(T.t("zh-Hans", "files", { n: 3 }), "3 个文件");
  assert.strictEqual(T.t("fr", "files", { n: 3 }), "3 files");
});

test("Jira IDs are read from names", () => {
  assert.deepStrictEqual(E.jiraIds("DEMO-12 Login page"), ["DEMO-12"]);
  assert.deepStrictEqual(E.jiraIds("AOS_DEMO-12_01"), ["DEMO-12"]);
  assert.deepStrictEqual(E.jiraIds("IOS_APP2-7 and DEMO-12, DEMO-12"), ["APP2-7", "DEMO-12"]);
  assert.deepStrictEqual(E.jiraIds("Screenshot_20261207-101010_Chrome"), []);
  assert.deepStrictEqual(E.jiraIds("IMG_1234"), []);
  assert.deepStrictEqual(E.jiraIds("demo-12 lower case"), []);
  assert.deepStrictEqual(E.jiraIds("DEMO-0"), []);
  assert.deepStrictEqual(E.jiraIds("XDEMO-12a"), []);
  assert.deepStrictEqual(E.jiraIds("IMG-20261207-WA0001"), [], "a chat app's picture: a day, not an issue");
  assert.deepStrictEqual(E.jiraIds("VID-20261207-WA0002 DEMO-12"), ["DEMO-12"]);
  assert.deepStrictEqual(E.jiraIds("DEMO-20261399"), ["DEMO-20261399"], "not a day");
});

test("kinds, stems and orders", () => {
  assert.strictEqual(E.kindOf("a.PNG"), "picture");
  assert.strictEqual(E.kindOf("b.mov"), "video");
  assert.strictEqual(E.kindOf("c.zip"), "zip");
  assert.strictEqual(E.kindOf("d.txt"), "other");
  assert.strictEqual(E.kindOf("IMG_0001.HEIC"), "other"); // the page cannot draw it
  assert.strictEqual(E.stem("DEMO-1 x.final.png"), "DEMO-1 x.final");
  assert.deepStrictEqual(["a10", "a2", "a1"].sort(E.naturalCompare), ["a1", "a2", "a10"]);
  assert.deepStrictEqual(["DEMO-10", "DEMO-9", "ABC-3"].sort(E.compareIds), ["ABC-3", "DEMO-9", "DEMO-10"]);
  assert.deepStrictEqual(["notes", "DEMO-9 b", "DEMO-10 a", "archive"].sort(E.compareFolders),
    ["DEMO-10 a", "DEMO-9 b", "archive", "notes"]);
  const files = [{ name: "b.png", modified: "2026-12-07T02:00:10Z" }, { name: "a.png", modified: "2026-12-07T02:00:10Z" }, { name: "c.png", modified: "2026-12-07T02:00:00Z" }];
  assert.deepStrictEqual(files.sort(E.compareTaken).map((f) => f.name), ["c.png", "a.png", "b.png"]);
  assert.deepStrictEqual(E.folderOf(["DEMO-12 Login", "AOS_DEMO-11 x"], "DEMO-11"), "AOS_DEMO-11 x");
  assert.strictEqual(E.folderOf(["DEMO-12 Login"], "DEMO-1"), "");
});

test("safe names, case folders and Hong Kong time", () => {
  assert.strictEqual(E.safeName('a/b:c*?"<>|.'), "a b c");
  assert.strictEqual(E.safeName("CON"), "_CON");
  assert.strictEqual(E.safeName("a".repeat(119) + ".b"), "a".repeat(119)); // the cut does not end on a dot
  assert.strictEqual(E.caseFolderName("DEMO-12", "Login: works?"), "DEMO-12 Login works");
  assert.deepStrictEqual(E.uniqueNames(["a.png", "a.png", "b.png"], ["B.png"]), ["a.png", "a (2).png", "b (2).png"]);
  // 17:05:09 UTC is the next day in Hong Kong, at 01:05:09.
  assert.strictEqual(E.hkDay(new Date("2026-12-07T17:05:09Z")), "20261208");
  assert.strictEqual(E.hkTime(new Date("2026-12-07T17:05:09Z")), "01:05:09");
});

test("names by rule", () => {
  const file = { id: "DEMO-12", folder: "DEMO-12 Login", summary: "Login", n: 3, name: "Screenshot_1.png", modified: "2026-12-07T17:00:00Z" };
  assert.strictEqual(S.nameByRule("{id}_{nn}", file), "DEMO-12_03.png");
  assert.strictEqual(S.nameByRule("{folder} {n}", file), "DEMO-12 Login 3.png");
  assert.strictEqual(S.nameByRule("{id}-{date}-{name}", file), "DEMO-12-20261208-Screenshot_1.png");
  assert.strictEqual(S.nameByRule("", file), "Screenshot_1.png");
});

test("a rule renames a case folder's files without an ID, in the order taken", () => {
  const entries = [
    { name: "Screenshot_2.png", modified: "2026-12-07T02:00:20Z" },
    { name: "Screenshot_1.png", modified: "2026-12-07T02:00:10Z" },
    { name: "DEMO-12 Login.png", modified: "2026-12-07T03:00:00Z" }, // made by a stitch: kept
    { name: "DEMO-12 Login_02.png", modified: "2026-12-07T01:00:00Z" }, // in the way of a new name
    { name: "notes.txt", modified: "2026-12-07T01:00:00Z" },
    { name: ".renaming-0-Screenshot_9.png", modified: "2026-12-07T01:00:00Z" }, // a rename's own: left alone
    { name: "sub", dir: true, modified: "" },
  ];
  assert.deepStrictEqual(S.renamePlan("{folder}_{nn}", "DEMO-12 Login", entries), [
    { from: "Screenshot_1.png", to: "DEMO-12 Login_01.png" },
    { from: "Screenshot_2.png", to: "DEMO-12 Login_03.png" },
  ]);
  assert.deepStrictEqual(S.renamePlan("{id} {summary} {n}", "AOS_DEMO-12_Login", entries.slice(0, 2)),
    [{ from: "Screenshot_1.png", to: "DEMO-12 Login 1.png" }, { from: "Screenshot_2.png", to: "DEMO-12 Login 2.png" }]);
  assert.deepStrictEqual(S.renamePlan("{id}", "DEMO-12", entries.slice(0, 2)),
    [{ from: "Screenshot_1.png", to: "DEMO-12.png" }, { from: "Screenshot_2.png", to: "DEMO-12 (2).png" }], "a rule without a number");
  assert.deepStrictEqual(S.renamePlan("{id}", "notes", entries), [], "a folder without an ID is no case's");
});

test("a rule run again goes on from the numbers taken", () => {
  const entries = [
    { name: "DEMO-12_01.png", modified: "2026-12-07T02:00:10Z" },
    { name: "DEMO-12_02.png", modified: "2026-12-07T02:00:20Z" },
    { name: "Screenshot_4.png", modified: "2026-12-07T02:00:40Z" },
    { name: "Screenshot_3.png", modified: "2026-12-07T02:00:30Z" },
  ];
  assert.deepStrictEqual(S.renamePlan("{id}_{nn}", "DEMO-12", entries), [
    { from: "Screenshot_3.png", to: "DEMO-12_03.png" },
    { from: "Screenshot_4.png", to: "DEMO-12_04.png" },
  ]);
});

test("what is made is named after the case folder", () => {
  assert.strictEqual(S.outputName("DEMO-12 Login", "Screenshot_1.png", "png"), "DEMO-12 Login.png");
  assert.strictEqual(S.outputName("Inbox", "Screenshot_1.png", "zip"), "Screenshot_1-all.zip");
  assert.strictEqual(S.outputName("Inbox", undefined, "png"), "evidence.png");
});

test("stitching keeps full size and one height", () => {
  const sizes = [{ width: 1080, height: 2400 }, { width: 1080, height: 2400 }, { width: 540, height: 1200 }];
  const out = S.stitchLayout(sizes, 15, 10);
  assert.strictEqual(out.scale, 1);
  assert.strictEqual(out.height, 1200 + 20);
  assert.deepStrictEqual(out.places.map((p) => p.height), [1200, 1200, 1200]);
  assert.deepStrictEqual(out.places.map((p) => p.x), [10, 560, 1110]);
  assert.strictEqual(out.width, 10 + 540 + 10 + 540 + 10 + 540 + 10);
  const rows = S.stitchLayout(sizes, 2, 10);
  assert.strictEqual(rows.places[2].y, 10 + 1200 + 10);
  // Too wide for a canvas: all made smaller together.
  const many = S.stitchLayout(Array(40).fill({ width: 1440, height: 3200 }), 40, 16);
  assert.ok(many.scale < 1 && many.width <= 32000 && many.width * many.height <= 160e6, JSON.stringify([many.scale, many.width, many.height]));
});

test("a zip that unzip reads", () => {
  const files = [
    { name: "DEMO-1.png", data: Uint8Array.from([1, 2, 3, 4]), modified: "2026-12-07T02:00:00Z" },
    { name: "截图 2.png", data: Buffer.from("hello"), modified: "2026-12-07T02:00:00Z" },
  ];
  const bytes = Buffer.from(S.zip(files));
  assert.strictEqual(S.crc32(Buffer.from("hello")), zlib.crc32 ? zlib.crc32("hello") : 0x3610a686);
  // Read it back by its central directory.
  const end = bytes.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  assert.strictEqual(bytes.readUInt16LE(end + 10), 2);
  let at = bytes.readUInt32LE(end + 16);
  const names = [];
  for (let i = 0; i < 2; i++) {
    assert.strictEqual(bytes.readUInt32LE(at), 0x02014b50);
    const n = bytes.readUInt16LE(at + 28);
    const offset = bytes.readUInt32LE(at + 42);
    names.push(bytes.slice(at + 46, at + 46 + n).toString("utf8"));
    const size = bytes.readUInt32LE(offset + 18);
    const start = offset + 30 + bytes.readUInt16LE(offset + 26);
    assert.deepStrictEqual(Buffer.from(bytes.slice(start, start + size)), Buffer.from(files[i].data));
    at += 46 + n;
  }
  assert.deepStrictEqual(names, ["DEMO-1.png", "截图 2.png"]);
});

test("video bitrate keeps under the limit", () => {
  const bits = S.videoBitrate(120, 20 * 1024 * 1024, 64000);
  assert.ok((bits + 64000) * 120 / 8 < 20 * 1024 * 1024, String(bits));
  assert.strictEqual(S.videoBitrate(100000, 1024, 0), 150000);
});

test("cases are found by the IDs in names", () => {
  const got = U.casesFrom([
    { dir: "", entries: [{ name: "DEMO-3 all.png", size: 1, modified: "t" }, { name: "Inbox", dir: true }] },
    { dir: "Inbox", entries: [{ name: "Screenshot_1.png", size: 1, modified: "t" }, { name: "DEMO-1 and DEMO-2.zip", size: 1, modified: "t" }] },
    { dir: "DEMO-1 Login", entries: [{ name: "Screenshot_2.png", size: 2, modified: "t" }, { name: "DEMO-2 stray.mp4", size: 3, modified: "t" }, { name: "notes.txt", size: 1, modified: "t" }] },
    { dir: "DEMO-1 and DEMO-4", entries: [{ name: "x.png", size: 1, modified: "t" }] },
  ]);
  assert.deepStrictEqual(Object.keys(got.found).sort(), ["DEMO-1", "DEMO-2", "DEMO-3"]);
  assert.deepStrictEqual(got.found["DEMO-1"].map((f) => f.dir + "/" + f.name), ["DEMO-1 Login/Screenshot_2.png"]);
  assert.deepStrictEqual(got.found["DEMO-2"].map((f) => [f.dir, f.name, f.kind]), [["DEMO-1 Login", "DEMO-2 stray.mp4", "video"]], "a file's own ID wins over its folder's");
  assert.deepStrictEqual(got.found["DEMO-3"].map((f) => f.dir), [""]);
  assert.deepStrictEqual(got.several, ["Inbox/DEMO-1 and DEMO-2.zip"]);
});

test("what the Jira tool answers is read", () => {
  assert.deepStrictEqual(U.versionsOf([{ id: 2, name: "2.3.0", released: true }, { id: 3, name: "2.10.0" }, { id: 4, name: "2.4.0" }, { id: 5, name: "old", archived: true }]).map((v) => v.name),
    ["2.10.0", "2.4.0", "2.3.0"]);
  assert.deepStrictEqual(U.cyclesOf({ "-1": { name: "Ad hoc", projectId: 10000 }, "301": { name: "Regression" }, recordsCount: 2 }).map((c) => [c.id, c.projectId]),
    [["-1", "10000"], ["301", ""]]);
  assert.deepStrictEqual(U.executionsOf({ executions: [{ id: 1, issueKey: "DEMO-9" }, { id: 2, issueKey: "DEMO-10", summary: "s" }, { id: 3 }] }).map((e) => e.key), ["DEMO-10", "DEMO-9"]);
  assert.deepStrictEqual(U.stepsOf({ stepBeanCollection: [1] }), [1]);
});

test("a cycle's failed and blocked cases with defects are the retests", () => {
  const list = U.executionsOf({
    status: { "2": { id: 2, name: "Fail" }, "7": { id: 7, name: "BLOCKED" } },
    executions: [
      { id: 1, issueKey: "DEMO-1", executionStatus: "2", executedOnVal: 1765160000000, executionDefects: [{ defectKey: "BUG-1", defectStatus: "Closed", defectSummary: "s" }, { defectSummary: "no key" }] },
      { id: 2, issueKey: "DEMO-2", executionStatus: "7", executionDefects: [{ defectKey: "BUG-2", defectStatus: "Open" }] },
      { id: 3, issueKey: "DEMO-3", executionStatus: "4", executionDefects: [{ defectKey: "BUG-3" }] },
      { id: 4, issueKey: "DEMO-4", executionStatus: "2" },
      { id: 5, issueKey: "DEMO-5", executionStatus: "1", executionDefects: [{ defectKey: "BUG-5" }] },
      { id: 6, issueKey: "DEMO-6" },
    ],
  });
  const by = Object.fromEntries(list.map((e) => [e.key, e]));
  // The answer's own names first, Zephyr's when it has none.
  assert.deepStrictEqual(list.map((e) => e.status), ["UNEXECUTED", "PASS", "FAIL", "BLOCKED", "BLOCKED", "FAIL"]);
  assert.deepStrictEqual(by["DEMO-1"].defects, [{ key: "BUG-1", status: "Closed", summary: "s" }]);
  assert.strictEqual(by["DEMO-1"].executedOn, 1765160000000);
  assert.strictEqual(by["DEMO-2"].executedOn, 0);
  assert.deepStrictEqual(U.retestCases(list).map((e) => [e.key, U.retestKind(e), U.retestStatus(U.retestKind(e))]),
    [["DEMO-3", "blocked", "UNEXECUTED"], ["DEMO-2", "blocked", "UNEXECUTED"], ["DEMO-1", "fail", "PASS"]]);
  assert.strictEqual(U.retestKind({ status: "FAILED" }), "fail");
});

test("a retest passes when every defect is in a status the member named", () => {
  assert.deepStrictEqual(U.statusList(" Closed，Verified;\nDone ,"), ["closed", "verified", "done"]);
  const closed = { status: "CLOSED" }, open = { status: "Open" }, resolved = { status: "Resolved" };
  assert.ok(U.defectsDone([closed, { status: " verified " }], "Closed, Verified"));
  assert.ok(!U.defectsDone([closed, open], "Closed, Verified"));
  assert.ok(!U.defectsDone([resolved], "Closed, Verified"), "resolved is not retested");
  assert.ok(!U.defectsDone([], "Closed"));
  assert.ok(!U.defectsDone([closed], ""));
});

test("the retest's evidence is what the defects got after their fix", () => {
  assert.strictEqual(U.jiraTime("2026-12-08T10:15:30.000+0800"), Date.UTC(2026, 11, 8, 2, 15, 30));
  assert.strictEqual(U.jiraTime("2026-12-08T10:15:30.000+08:00"), Date.UTC(2026, 11, 8, 2, 15, 30));
  assert.strictEqual(U.jiraTime("yesterday"), 0);
  const ran = Date.UTC(2026, 11, 7, 7, 0, 0); // 15:00 on the 7th, Hong Kong time
  const on8 = (time) => "2026-12-08T" + time + ":00.000+0800";
  const moved = (time, from, to) => ({ created: on8(time), items: [{ field: "assignee" }, { field: "status", fromString: from, toString: to }] });
  const bug1 = U.issueOf({ key: "BUG-1", fields: { status: { name: "Closed" }, attachment: [
    { id: 11, filename: "failure.png", size: 5, created: "2026-12-07T15:02:00.000+0800" }, // filed with it, after the case failed
    { id: 15, filename: "fixing.png", size: 5, created: on8("09:10") },                    // the developer's, before the fix
    { id: 12, filename: "retest.PNG", size: 6, created: on8("09:30") },
    { id: 13, filename: "log.txt", size: 7, created: on8("09:31") },
    { id: 14, filename: "retest.mp4", size: 8, created: on8("09:25") },
  ] }, changelog: { histories: [moved("09:40", "Resolved", "Closed"), moved("09:00", "Open", "In Progress"), moved("09:20", "In Progress", "Resolved")] } });
  assert.strictEqual(bug1.status, "Closed");
  assert.deepStrictEqual(bug1.attachments.map((a) => a.id), ["11", "15", "12", "13", "14"]);
  assert.deepStrictEqual(bug1.changes.map((c) => c.to), ["In Progress", "Resolved", "Closed"]);
  // The fix: the last move to a status that is not a retested one.
  assert.strictEqual(U.fixedAt(bug1, "Closed, Verified"), Date.parse("2026-12-08T09:20:00+08:00"));
  assert.strictEqual(U.fixedAt(bug1, "Closed, Resolved"), Date.parse("2026-12-08T09:00:00+08:00"));
  // Reopened, fixed again: the second fix.
  const bug2 = U.issueOf({ key: "BUG-2", fields: { status: { name: "verified" }, attachment: [
    { id: 12, filename: "retest.PNG", size: 6, created: on8("09:30") }, { id: 21, filename: "first try.jpg", created: on8("09:05") }, { id: 22, filename: "b.jpg", created: on8("09:50") },
  ] }, changelog: { histories: [moved("09:00", "Open", "Resolved"), moved("09:10", "Resolved", "Reopened"), moved("09:45", "Reopened", "Resolved"), moved("09:55", "Resolved", "Verified")] } });
  const got = U.retestEvidence([bug1, bug2], ran, "Closed, Verified");
  assert.deepStrictEqual(got.map((a) => [a.id, a.kind, a.defect]), [["14", "video", "BUG-1"], ["12", "picture", "BUG-1"], ["22", "picture", "BUG-2"]]);
  // A defect whose history does not say when it was fixed gives nothing: what it was filed with is its failure.
  const quiet = U.issueOf({ key: "BUG-3", fields: { status: { name: "Closed" }, attachment: [{ id: 31, filename: "x.png", created: on8("09:00") }] } });
  assert.deepStrictEqual(quiet.changes, []);
  assert.deepStrictEqual(U.retestEvidence([quiet], ran, "Closed"), []);
  // The case run after the fix: only what came after it.
  assert.deepStrictEqual(U.retestEvidence([bug1], Date.parse("2026-12-08T09:28:00+08:00"), "Closed").map((a) => a.id), ["12"]);
  assert.deepStrictEqual(U.issueOf(null), { key: "", status: "", attachments: [], changes: [] });
});

test("a retest's file is named for its case, the same each time", () => {
  assert.strictEqual(U.retestFileName("DEMO-3", { id: "12", name: "BUG-1 after fix.PNG" }), "DEMO-3 retest 12 after fix.png");
  assert.strictEqual(U.retestFileName("DEMO-3", { id: "13", name: "IMG-4410.jpg" }), "DEMO-3 retest 13.jpg");
  assert.strictEqual(U.retestFileName("DEMO-3", { id: "14", name: "a:b?.mp4" }), "DEMO-3 retest 14 a b.mp4");
  assert.deepStrictEqual(E.jiraIds(E.stem(U.retestFileName("DEMO-3", { id: "15", name: "DEMO-9 and BUG-2.png" }))), ["DEMO-3"]);
  assert.ok(U.isRetestFile(U.retestFileName("DEMO-3", { id: "12", name: "a.png" })));
  assert.ok(U.isRetestFile("DEMO-3 retest 12.png"));
  assert.ok(!U.isRetestFile("DEMO-3 retested.png"));
  assert.ok(!U.isRetestFile("Screenshot DEMO-3 retest 12.png"));
  // A comment goes to the tool as an argument: it leads nowhere as a path.
  assert.strictEqual(U.argText("/ ..\\x @me"), ".\\x  me");
  assert.strictEqual(U.argText("Retest: BUG-1 Closed. Evidence: 2 files."), "Retest: BUG-1 Closed. Evidence: 2 files.");
  // What an execution already has: a retest's file found there is not put on it again.
  const on = U.attachedNames({ data: [{ fileId: "9", fileName: "DEMO-3 Retest 12.PNG" }, { fileId: "10" }] });
  assert.deepStrictEqual(on, { "demo-3 retest 12.png": true });
  assert.deepStrictEqual(U.attachedNames(null), {});
  assert.deepStrictEqual(U.attachedNames([{ name: "a.mp4" }]), { "a.mp4": true });
});

const PAGE = [
  "<p>Intro &amp; notes</p>",
  "<table><tbody>",
  "<tr><th><p>Case</p></th><th>Steps</th><th>Status</th><th>Evidence</th></tr>",
  '<tr><td><p><ac:structured-macro ac:name="jira"><ac:parameter ac:name="key">DEMO-1</ac:parameter></ac:structured-macro></p></td>',
  "<td>Open the app<br/>See the <strong>home</strong> page</td>",
  '<td><ac:structured-macro ac:name="status" ac:schema-version="1"><ac:parameter ac:name="colour">Grey</ac:parameter><ac:parameter ac:name="title">TODO</ac:parameter></ac:structured-macro></td>',
  "<td><p /></td></tr>",
  "<tr><td>DEMO-2</td><td><table><tr><td>inner DEMO-1</td></tr></table></td><td>TODO</td><td></td></tr>",
  "</tbody></table>",
  '<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[<table><tr><td>not a table</td></tr></table>]]></ac:plain-text-body></ac:structured-macro>',
].join("");

test("tables of the storage format", () => {
  const tables = U.tables(PAGE);
  assert.strictEqual(tables.length, 2, "the outer table and the one inside a cell; none in CDATA");
  const outer = tables[0];
  assert.strictEqual(outer.rows.length, 3);
  assert.deepStrictEqual(outer.rows[0].cells.map((c) => c.text), ["Case", "Steps", "Status", "Evidence"]);
  assert.strictEqual(outer.rows[1].cells[0].text, "DEMO-1");
  assert.strictEqual(outer.rows[1].cells[1].text, "Open the app See the home page");
  assert.strictEqual(outer.rows[2].cells.length, 4, "the inner table's cells are not the outer row's");
  assert.deepStrictEqual(U.rowsFor(outer, 0, "DEMO-1"), [1]);
  assert.deepStrictEqual(U.rowsFor(outer, 0, "DEMO-2"), [2]);
  assert.strictEqual(U.textOf("a&nbsp;&#x41;&#66;&lt;"), "a AB<");
  assert.deepStrictEqual(U.guessColumns(outer), { idCol: 0, statusCol: 2, evidenceCol: 3 });
  const other = U.tables("<table><tr><th>Steps</th><th>测试结果</th><th>用例编号</th><th>Test case ID</th></tr></table>")[0];
  assert.deepStrictEqual(U.guessColumns(other), { idCol: 2, statusCol: 1, evidenceCol: -1 }, "the first column that names it");
});

test("status and evidence cells are written", () => {
  const outer = U.tables(PAGE)[0];
  const status = outer.rows[1].cells[2], evidence = outer.rows[1].cells[3], plain = outer.rows[2].cells[2];
  const inner = (c) => PAGE.slice(c.innerStart, c.innerEnd);
  const lozenge = U.statusCell(inner(status), "pass", "PASS");
  assert.ok(/ac:name="title">PASS</.test(lozenge) && /ac:name="colour">Green</.test(lozenge), lozenge);
  assert.strictEqual(U.statusCell(inner(plain), "fail", "FAIL & co"), "<p>FAIL &amp; co</p>");
  const links = U.evidenceCell(inner(evidence), ["DEMO-1 Login.png", "DEMO-1.zip"]);
  assert.strictEqual(links, '<p><ac:link><ri:attachment ri:filename="DEMO-1 Login.png" /></ac:link></p><p><ac:link><ri:attachment ri:filename="DEMO-1.zip" /></ac:link></p>');
  assert.strictEqual(U.evidenceCell(links, ["DEMO-1.zip"]), links, "a file linked already is not linked twice");
  const edited = U.editCells(PAGE, outer, [
    { row: 1, cell: 2, inner: lozenge },
    { row: 1, cell: 3, inner: links },
    { row: 2, cell: 2, inner: "<p>FAIL</p>" },
  ]);
  const again = U.tables(edited)[0];
  // A lozenge reads as its parameters, colour then title.
  assert.strictEqual(again.rows[1].cells[2].text, "GreenPASS");
  assert.ok(edited.indexOf('ri:filename="DEMO-1.zip"') > 0);
  assert.strictEqual(again.rows[2].cells[2].text, "FAIL");
  assert.ok(edited.startsWith("<p>Intro &amp; notes</p>") && edited.endsWith("]]></ac:plain-text-body></ac:structured-macro>"));
  assert.throws(() => U.editCells(PAGE, outer, [{ row: 9, cell: 0, inner: "" }]));
});

test("the review sheet fits its side", () => {
  const out = U.reviewLayout(Array(12).fill({ width: 1080, height: 2400 }), 2400);
  assert.ok(out.width <= 2400 && out.height <= 2400 + 28, out.width + "x" + out.height);
  assert.strictEqual(out.places.length, 12);
  assert.strictEqual(out.places[11].label, "12");
});

test("the model's answer is read", () => {
  assert.deepStrictEqual(U.readReview('```json\n{"covered":["A (1)"],"missing":[],"summary":"ok"}\n```'),
    { covered: ["A (1)"], missing: [], unclear: [], summary: "ok" });
  const loose = U.readReview('Here: {"covered": [], "missing": [{"check": "B"}], "summary": "no"} done');
  assert.deepStrictEqual(loose.missing, ["B"]);
  const words = U.readReview("I cannot tell.");
  assert.ok(words.raw && words.summary === "I cannot tell.");
});

test("a review passes only with every check point covered", () => {
  const all = U.readReview('{"covered":["A (1)","B (2)"],"missing":[]}');
  assert.strictEqual(U.reviewPassed(all, 2), true);
  // A point the model left out is not covered.
  assert.strictEqual(U.reviewPassed(U.readReview('{"covered":["A (1)"],"missing":[]}'), 2), false);
  assert.strictEqual(U.reviewPassed(U.readReview('{"covered":["A (1)","B (2)"],"missing":[],"unclear":["C"]}'), 2), false);
  assert.strictEqual(U.reviewPassed(U.readReview("I cannot tell."), 0), false);
  // What it looked at: new pictures or check points need another review.
  const pics = [{ dir: "DEMO-1 x", name: "a.png", size: 3, modified: "t1" }];
  const key = U.reviewKey(["A", "B"], pics);
  assert.strictEqual(U.reviewKey(["A", "B"], pics.slice()), key);
  assert.notStrictEqual(U.reviewKey(["A", "B"], pics.concat([{ dir: "DEMO-1 x", name: "b.png", size: 4, modified: "t2" }])), key);
  assert.notStrictEqual(U.reviewKey(["A", "C"], pics), key);
});

test("check points and the question", () => {
  const checks = U.checkPoints([{ step: "Open", result: "<p>Home shows</p>" }, { step: "Tap", result: "" }, { step: "", result: "" }]);
  assert.deepStrictEqual(checks, ["Home shows", "Tap"]);
  const prompt = U.reviewPrompt("DEMO-1", checks, 4);
  assert.ok(prompt.indexOf("1. Home shows") > 0 && prompt.indexOf("4 screenshot") > 0 && prompt.indexOf('"missing"') > 0);
});

test("a picture's look is hashed and compared", () => {
  // A grid that gets brighter to the right: every cell darker than its neighbour.
  const rising = [];
  for (let y = 0; y < 8; y++) for (let x = 0; x < 9; x++) rising.push(x * 10 + y);
  assert.strictEqual(P.hashOf(rising), "ffffffffffffffff");
  assert.strictEqual(P.hashOf(rising.map((v) => 255 - v)), "0000000000000000");
  assert.strictEqual(P.distance("ffffffffffffffff", "0000000000000000"), 64);
  assert.strictEqual(P.distance("f0f0f0f0f0f0f0f0", "f0f0f0f0f0f0f0f1"), 1);
  assert.throws(() => P.hashOf([1, 2, 3]));
  // Averaged from pixels: a 18 by 8 image, black in its first four cells, white after.
  const w = 18, h = 8, rgba = new Uint8Array(w * h * 4);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) { const v = x < 8 ? 0 : 255; rgba.set([v, v, v, 255], (y * w + x) * 4); }
  const grey = P.greyOf(rgba, w, h);
  assert.strictEqual(grey.length, 72);
  assert.ok(grey[0] === 0 && grey[8] === 255);
  assert.strictEqual(P.hashOf(grey), "1010101010101010", "only the fourth cell is darker than the one on its right");
});

test("home screens are told by how near a marked one is", () => {
  const marked = P.mark([], "ffff0000ffff0000", "home.png");
  assert.strictEqual(P.nearest("ffff0000ffff0001", marked), 1);
  assert.strictEqual(P.judge(P.nearest("ffff0000ffff0001", marked)), "home");
  assert.strictEqual(P.judge(P.nearest("0000ffff0000ffff", marked)), "other");
  assert.strictEqual(P.judge(16), "unsure");
  assert.strictEqual(P.nearest("ffff", []), 64);
  // Marking one as good as one marked does not add it twice; at most eight are kept, the newest first.
  assert.strictEqual(P.mark(marked, "ffff0000ffff0001", "again.png").length, 1);
  let many = [];
  for (let i = 0; i < 10; i++) many = P.mark(many, i.toString(16).repeat(16), "h" + i);
  assert.strictEqual(many.length, 8);
  assert.strictEqual(many[0].name, "h9");
});

test("the Inbox is cut at its home screens", () => {
  const files = ["h1", "a", "b", "h2", "h3", "c", "d", "e", "h4", "f"].map((name) => ({ name }));
  const cut = P.groupsOf(files, (f) => f.name[0] === "h");
  assert.deepStrictEqual(cut.groups.map((g) => g.map((f) => f.name).join("")), ["ab", "cde", "f"]);
  assert.deepStrictEqual(cut.homes.map((f) => f.name), ["h1", "h2", "h3", "h4"]);
  assert.deepStrictEqual(P.groupsOf([], () => false), { groups: [], homes: [] });
  // Groups go to the case folders holding nothing yet, in the order the cases are run; the rest stay.
  const folders = [{ name: "DEMO-204 Out", count: 0 }, { name: "DEMO-203 Reset", count: 3 }, { name: "DEMO-202 Finger", count: 0 }];
  assert.deepStrictEqual(P.assign(3, folders), ["DEMO-204 Out", "DEMO-202 Finger", ""]);
});

test("the model's yes or no is read", () => {
  assert.strictEqual(P.readYes("Yes."), true);
  assert.strictEqual(P.readYes(" no, it shows an app"), false);
  assert.strictEqual(P.readYes("**Yes**"), true);
  assert.strictEqual(P.readYes("是的"), true);
  assert.strictEqual(P.readYes("It might be"), null);
  assert.strictEqual(P.readYes(""), null);
});

if (failed) {
  console.log(failed + " failed");
  process.exit(1);
}
console.log("all passed");
