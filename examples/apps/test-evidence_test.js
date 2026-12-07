// Tests of the test evidence app's logic.js: node examples/apps/test-evidence_test.js
"use strict";
const assert = require("assert");
const zlib = require("zlib");
const L = require("./test-evidence/logic.js");
const T = require("./test-evidence/i18n.js");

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

test("Jira IDs are read from names", () => {
  assert.deepStrictEqual(L.jiraIds("DEMO-12 Login page"), ["DEMO-12"]);
  assert.deepStrictEqual(L.jiraIds("AOS_DEMO-12_01"), ["DEMO-12"]);
  assert.deepStrictEqual(L.jiraIds("IOS_APP2-7 and DEMO-12, DEMO-12"), ["APP2-7", "DEMO-12"]);
  assert.deepStrictEqual(L.jiraIds("Screenshot_20261207-101010_Chrome"), []);
  assert.deepStrictEqual(L.jiraIds("IMG_1234"), []);
  assert.deepStrictEqual(L.jiraIds("demo-12 lower case"), []);
  assert.deepStrictEqual(L.jiraIds("DEMO-0"), []);
  assert.deepStrictEqual(L.jiraIds("XDEMO-12a"), []);
});

test("kinds, stems and natural order", () => {
  assert.strictEqual(L.kindOf("a.PNG"), "picture");
  assert.strictEqual(L.kindOf("b.mov"), "video");
  assert.strictEqual(L.kindOf("c.zip"), "zip");
  assert.strictEqual(L.kindOf("d.txt"), "other");
  assert.strictEqual(L.kindOf("IMG_0001.HEIC"), "other"); // the page cannot draw it
  assert.strictEqual(L.stem("DEMO-1 x.final.png"), "DEMO-1 x.final");
  assert.deepStrictEqual(["a10", "a2", "a1"].sort(L.naturalCompare), ["a1", "a2", "a10"]);
  assert.deepStrictEqual(["DEMO-10", "DEMO-9", "ABC-3"].sort(L.compareIds), ["ABC-3", "DEMO-9", "DEMO-10"]);
  assert.deepStrictEqual(["notes", "DEMO-9 b", "DEMO-10 a", "archive"].sort(L.compareFolders),
    ["DEMO-10 a", "DEMO-9 b", "archive", "notes"]);
});

test("safe names and case folders", () => {
  assert.strictEqual(L.safeName('a/b:c*?"<>|.'), "a b c");
  assert.strictEqual(L.safeName("CON"), "_CON");
  assert.strictEqual(L.safeName("a".repeat(119) + ".b"), "a".repeat(119)); // the cut does not end on a dot
  assert.strictEqual(L.caseFolderName("DEMO-12", "Login: works?"), "DEMO-12 Login works");
});

test("names by rule", () => {
  const file = { id: "DEMO-12", folder: "DEMO-12 Login", summary: "Login", n: 3, name: "Screenshot_1.png", modified: "2026-12-07T17:00:00Z" };
  assert.strictEqual(L.nameByRule("{id}_{nn}", file), "DEMO-12_03.png");
  assert.strictEqual(L.nameByRule("{folder} {n}", file), "DEMO-12 Login 3.png");
  // 17:00 UTC is the next day in Hong Kong.
  assert.strictEqual(L.nameByRule("{id}-{date}-{name}", file), "DEMO-12-20261208-Screenshot_1.png");
  assert.strictEqual(L.nameByRule("", file), "Screenshot_1.png");
  assert.deepStrictEqual(L.uniqueNames(["a.png", "a.png", "b.png"], ["B.png"]), ["a.png", "a (2).png", "b (2).png"]);
});

test("stitching keeps full size and one height", () => {
  const sizes = [{ width: 1080, height: 2400 }, { width: 1080, height: 2400 }, { width: 540, height: 1200 }];
  const out = L.stitchLayout(sizes, 15, 10);
  assert.strictEqual(out.scale, 1);
  assert.strictEqual(out.height, 1200 + 20);
  assert.deepStrictEqual(out.places.map((p) => p.height), [1200, 1200, 1200]);
  assert.deepStrictEqual(out.places.map((p) => p.x), [10, 560, 1110]);
  assert.strictEqual(out.width, 10 + 540 + 10 + 540 + 10 + 540 + 10);
  const rows = L.stitchLayout(sizes, 2, 10);
  assert.strictEqual(rows.places[2].y, 10 + 1200 + 10);
  // Too wide for a canvas: all made smaller together.
  const many = L.stitchLayout(Array(40).fill({ width: 1440, height: 3200 }), 40, 16);
  assert.ok(many.scale < 1 && many.width <= 32000 && many.width * many.height <= 160e6, JSON.stringify([many.scale, many.width, many.height]));
});

test("the review sheet fits its side", () => {
  const sizes = Array(12).fill({ width: 1080, height: 2400 });
  const out = L.reviewLayout(sizes, 2400);
  assert.ok(out.width <= 2400 && out.height <= 2400 + 28, out.width + "x" + out.height);
  assert.strictEqual(out.places.length, 12);
  assert.strictEqual(out.places[11].label, "12");
});

test("a zip that unzip reads", () => {
  const files = [
    { name: "DEMO-1.png", data: Uint8Array.from([1, 2, 3, 4]), modified: "2026-12-07T02:00:00Z" },
    { name: "截图 2.png", data: Buffer.from("hello"), modified: "2026-12-07T02:00:00Z" },
  ];
  const bytes = Buffer.from(L.zip(files));
  assert.strictEqual(L.crc32(Buffer.from("hello")), zlib.crc32 ? zlib.crc32("hello") : 0x3610a686);
  // Read it back by its central directory.
  const end = bytes.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  assert.strictEqual(bytes.readUInt16LE(end + 10), 2);
  let at = bytes.readUInt32LE(end + 16);
  const names = [];
  for (let i = 0; i < 2; i++) {
    assert.strictEqual(bytes.readUInt32LE(at), 0x02014b50);
    const n = bytes.readUInt16LE(at + 28);
    const offset = bytes.readUInt32LE(at + 42);
    const name = bytes.slice(at + 46, at + 46 + n).toString("utf8");
    names.push(name);
    const size = bytes.readUInt32LE(offset + 18);
    const data = bytes.slice(offset + 30 + bytes.readUInt16LE(offset + 26), offset + 30 + bytes.readUInt16LE(offset + 26) + size);
    assert.deepStrictEqual(Buffer.from(data), Buffer.from(files[i].data));
    at += 46 + n;
  }
  assert.deepStrictEqual(names, ["DEMO-1.png", "截图 2.png"]);
});

test("video bitrate keeps under the limit", () => {
  const bits = L.videoBitrate(120, 20 * 1024 * 1024, 64000);
  assert.ok((bits + 64000) * 120 / 8 < 20 * 1024 * 1024, String(bits));
  assert.strictEqual(L.videoBitrate(100000, 1024, 0), 150000);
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
  const tables = L.tables(PAGE);
  assert.strictEqual(tables.length, 2, "the outer table and the one inside a cell; none in CDATA");
  const outer = tables[0];
  assert.strictEqual(outer.rows.length, 3);
  assert.deepStrictEqual(outer.rows[0].cells.map((c) => c.text), ["Case", "Steps", "Status", "Evidence"]);
  assert.strictEqual(outer.rows[1].cells[0].text, "DEMO-1");
  assert.strictEqual(outer.rows[1].cells[1].text, "Open the app See the home page");
  assert.strictEqual(outer.rows[2].cells.length, 4, "the inner table's cells are not the outer row's");
  assert.deepStrictEqual(L.rowsFor(outer, 0, "DEMO-1"), [1]);
  assert.deepStrictEqual(L.rowsFor(outer, 0, "DEMO-2"), [2]);
  assert.strictEqual(L.textOf("a&nbsp;&#x41;&#66;&lt;"), "a AB<");
});

test("status and evidence cells are written", () => {
  const outer = L.tables(PAGE)[0];
  const status = outer.rows[1].cells[2], evidence = outer.rows[1].cells[3], plain = outer.rows[2].cells[2];
  const inner = (c) => PAGE.slice(c.innerStart, c.innerEnd);
  const lozenge = L.statusCell(inner(status), "pass", "PASS");
  assert.ok(/ac:name="title">PASS</.test(lozenge) && /ac:name="colour">Green</.test(lozenge), lozenge);
  assert.strictEqual(L.statusCell(inner(plain), "fail", "FAIL & co"), "<p>FAIL &amp; co</p>");
  const links = L.evidenceCell(inner(evidence), ["DEMO-1 Login.png", "DEMO-1.zip"]);
  assert.strictEqual(links, '<p><ac:link><ri:attachment ri:filename="DEMO-1 Login.png" /></ac:link></p><p><ac:link><ri:attachment ri:filename="DEMO-1.zip" /></ac:link></p>');
  assert.strictEqual(L.evidenceCell(links, ["DEMO-1.zip"]), links, "a file linked already is not linked twice");
  const edited = L.editCells(PAGE, outer, [
    { row: 1, cell: 2, inner: lozenge },
    { row: 1, cell: 3, inner: links },
    { row: 2, cell: 2, inner: "<p>FAIL</p>" },
  ]);
  const again = L.tables(edited)[0];
  // A lozenge reads as its parameters, colour then title.
  assert.strictEqual(again.rows[1].cells[2].text, "GreenPASS");
  assert.ok(edited.indexOf('ri:filename="DEMO-1.zip"') > 0);
  assert.strictEqual(again.rows[2].cells[2].text, "FAIL");
  assert.ok(edited.startsWith("<p>Intro &amp; notes</p>") && edited.endsWith("]]></ac:plain-text-body></ac:structured-macro>"));
  assert.throws(() => L.editCells(PAGE, outer, [{ row: 9, cell: 0, inner: "" }]));
});

test("the model's answer is read", () => {
  assert.deepStrictEqual(L.readReview('```json\n{"covered":["A (1)"],"missing":[],"summary":"ok"}\n```'),
    { covered: ["A (1)"], missing: [], unclear: [], summary: "ok" });
  const loose = L.readReview('Here: {"covered": [], "missing": [{"check": "B"}], "summary": "no"} done');
  assert.deepStrictEqual(loose.missing, ["B"]);
  const words = L.readReview("I cannot tell.");
  assert.ok(words.raw && words.summary === "I cannot tell.");
});

test("a review passes only with every check point covered", () => {
  const all = L.readReview('{"covered":["A (1)","B (2)"],"missing":[]}');
  assert.strictEqual(L.reviewPassed(all, 2), true);
  // A point the model left out is not covered.
  assert.strictEqual(L.reviewPassed(L.readReview('{"covered":["A (1)"],"missing":[]}'), 2), false);
  assert.strictEqual(L.reviewPassed(L.readReview('{"covered":["A (1)","B (2)"],"missing":[],"unclear":["C"]}'), 2), false);
  assert.strictEqual(L.reviewPassed(L.readReview("I cannot tell."), 0), false);
  // What it looked at: new pictures or check points need another review.
  const pics = [{ dir: "DEMO-1 x", name: "a.png", size: 3, modified: "t1" }];
  const key = L.reviewKey(["A", "B"], pics);
  assert.strictEqual(L.reviewKey(["A", "B"], pics.slice()), key);
  assert.notStrictEqual(L.reviewKey(["A", "B"], pics.concat([{ dir: "DEMO-1 x", name: "b.png", size: 4, modified: "t2" }])), key);
  assert.notStrictEqual(L.reviewKey(["A", "C"], pics), key);
});

test("check points and the question", () => {
  const checks = L.checkPoints([{ step: "Open", result: "<p>Home shows</p>" }, { step: "Tap", result: "" }, { step: "", result: "" }]);
  assert.deepStrictEqual(checks, ["Home shows", "Tap"]);
  const prompt = L.reviewPrompt("DEMO-1", checks, 4);
  assert.ok(prompt.indexOf("1. Home shows") > 0 && prompt.indexOf("4 screenshot") > 0 && prompt.indexOf('"missing"') > 0);
});

test("every language has every word", () => {
  const en = Object.keys(T.languages.en).sort();
  Object.keys(T.languages).forEach((lang) => {
    assert.deepStrictEqual(Object.keys(T.languages[lang]).sort(), en, lang);
  });
  assert.strictEqual(T.t("zh-Hans", "files", { n: 3 }), "3 个文件");
  assert.strictEqual(T.t("fr", "files", { n: 3 }), "Files: 3");
});

if (failed) {
  console.log(failed + " failed");
  process.exit(1);
}
console.log("all passed");
