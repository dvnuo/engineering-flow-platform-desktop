/* stitch.js: the parts of Stitch and compress that need no page, tested with
   node (examples/apps/evidence_test.js): names by a rule, where each picture
   goes when stitched, a zip, and the bitrate a recording is compressed to. */
(function (root) {
  "use strict";
  var E = typeof module === "object" && module.exports ? require("./shared/evidence.js") : root.Evidence;

  // ---- names by a rule ------------------------------------------------------------------

  // The name a rule gives a file. {id} the case's ID, {folder} the folder's
  // name, {summary}, {n} the file's place (1, 2…), {nn} (01, 02…), {name} its
  // name without the extension, {date} the day it was taken (YYYYMMDD). The
  // extension is kept.
  function nameByRule(rule, file) {
    var ext = E.extension(file.name);
    var when = file.modified ? new Date(file.modified) : null;
    var day = when && !isNaN(when) ? E.hkDay(when) : "";
    var n = String(file.n || 1);
    var out = String(rule || "{name}").replace(/\{(id|folder|summary|n|nn|name|date)\}/g, function (_, key) {
      switch (key) {
        case "id": return file.id || "";
        case "folder": return file.folder || "";
        case "summary": return file.summary || "";
        case "n": return n;
        case "nn": return n.length < 2 ? "0" + n : n;
        case "name": return E.stem(file.name);
        case "date": return day;
      }
      return "";
    });
    out = E.safeName(out) || E.safeName(E.stem(file.name));
    return ext ? out + "." + ext : out;
  }

  // What a rule renames in a case folder: its files whose names hold no
  // Jira ID yet, in the order they were taken, each to a name no other file
  // there has. A rule with {n} or {nn} goes on from the numbers taken
  // already: after _01 and _02, the next file is _03. entries: the folder's
  // listing. Returns [{from, to}], or none when the folder's name holds no ID.
  function renamePlan(rule, folder, entries) {
    var id = E.jiraIds(folder)[0];
    if (!id) return [];
    var files = entries.filter(function (e) {
      return !e.dir && e.name[0] !== "." && E.kindOf(e.name) !== "other" && E.jiraIds(E.stem(e.name)).length === 0;
    }).sort(E.compareTaken);
    var summary = folder.slice(folder.indexOf(id) + id.length).replace(/^[\s_\-–:]+/, "").trim();
    var keep = entries.map(function (e) { return e.name; }).filter(function (name) {
      return !files.some(function (f) { return f.name === name; });
    });
    var used = {};
    keep.forEach(function (name) { used[name.toLowerCase()] = true; });
    var numbered = /\{nn?\}/.test(rule || "");
    var next = 1;
    var plan = [];
    files.forEach(function (f) {
      var name = function (n) { return nameByRule(rule, { id: id, folder: folder, summary: summary, n: n, name: f.name, modified: f.modified }); };
      var to = name(next);
      if (numbered) {
        for (var tries = 0; used[to.toLowerCase()] && tries < 10000; tries++) to = name(++next);
        next++;
      }
      if (used[to.toLowerCase()]) to = E.uniqueNames([to], Object.keys(used))[0];
      used[to.toLowerCase()] = true;
      if (to !== f.name) plan.push({ from: f.name, to: to });
    });
    return plan;
  }

  // ---- stitching -------------------------------------------------------------------------

  var MAX_SIDE = 32000;          // what a canvas takes on every engine
  var MAX_AREA = 160 * 1000 * 1000;

  // Where each picture goes when they are put side by side, perRow to a row,
  // all at one height: the smallest of theirs, so none is enlarged. When the
  // whole would be larger than a canvas can be, all of it is made smaller
  // together (scale < 1).
  function stitchLayout(sizes, perRow, gap) {
    perRow = Math.max(1, Math.floor(perRow) || 15);
    gap = gap == null ? 16 : gap;
    var height = Math.min.apply(null, sizes.map(function (s) { return s.height; }));
    var widths = sizes.map(function (s) { return s.width * height / s.height; });
    var rows = [];
    for (var i = 0; i < sizes.length; i += perRow) rows.push(widths.slice(i, i + perRow));
    var width = Math.max.apply(null, rows.map(function (r) {
      return r.reduce(function (a, b) { return a + b; }, 0) + gap * (r.length + 1);
    }));
    var total = rows.length * height + gap * (rows.length + 1);
    var scale = Math.min(1, MAX_SIDE / width, MAX_SIDE / total, Math.sqrt(MAX_AREA / (width * total)));
    var places = [];
    var y = gap;
    rows.forEach(function (row) {
      var x = gap;
      row.forEach(function (w) {
        places.push({ x: Math.round(x * scale), y: Math.round(y * scale), width: Math.round(w * scale), height: Math.round(height * scale) });
        x += w + gap;
      });
      y += height + gap;
    });
    return { width: Math.round(width * scale), height: Math.round(total * scale), scale: scale, places: places };
  }

  // The name of what is made from a folder's files: the case folder's own
  // name, which holds the case's ID, so that Upload evidence finds it.
  function outputName(folder, first, ext) {
    var base = folder && folder !== E.INBOX ? folder : first ? E.stem(first) + "-all" : "evidence";
    return E.safeName(base) + "." + ext;
  }

  // ---- zip ---------------------------------------------------------------------------------

  var CRC = (function () {
    var table = new Uint32Array(256);
    for (var n = 0; n < 256; n++) {
      var c = n;
      for (var k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      table[n] = c >>> 0;
    }
    return table;
  })();

  function crc32(bytes) {
    var c = 0xffffffff;
    for (var i = 0; i < bytes.length; i++) c = CRC[(c ^ bytes[i]) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  }

  function utf8(text) {
    if (typeof TextEncoder !== "undefined") return new TextEncoder().encode(text);
    return Uint8Array.from(Buffer.from(text, "utf8"));
  }

  // A zip of files as they are (pictures and videos are compressed already),
  // with UTF-8 names and the time each was taken. files: [{name, data: Uint8Array, modified}].
  function zip(files) {
    var parts = [], central = [], offset = 0;
    files.forEach(function (f) {
      var name = utf8(f.name);
      var crc = crc32(f.data);
      var when = dosTime(f.modified ? new Date(f.modified) : new Date());
      var local = new DataView(new ArrayBuffer(30));
      local.setUint32(0, 0x04034b50, true);
      local.setUint16(4, 20, true);
      local.setUint16(6, 0x0800, true); // UTF-8 names
      local.setUint16(8, 0, true);      // stored
      local.setUint16(10, when.time, true);
      local.setUint16(12, when.date, true);
      local.setUint32(14, crc, true);
      local.setUint32(18, f.data.length, true);
      local.setUint32(22, f.data.length, true);
      local.setUint16(26, name.length, true);
      local.setUint16(28, 0, true);
      parts.push(new Uint8Array(local.buffer), name, f.data);
      var entry = new DataView(new ArrayBuffer(46));
      entry.setUint32(0, 0x02014b50, true);
      entry.setUint16(4, 20, true);
      entry.setUint16(6, 20, true);
      entry.setUint16(8, 0x0800, true);
      entry.setUint16(10, 0, true);
      entry.setUint16(12, when.time, true);
      entry.setUint16(14, when.date, true);
      entry.setUint32(16, crc, true);
      entry.setUint32(20, f.data.length, true);
      entry.setUint32(24, f.data.length, true);
      entry.setUint16(28, name.length, true);
      entry.setUint32(42, offset, true);
      central.push(new Uint8Array(entry.buffer), name);
      offset += 30 + name.length + f.data.length;
    });
    var size = central.reduce(function (a, b) { return a + b.length; }, 0);
    var end = new DataView(new ArrayBuffer(22));
    end.setUint32(0, 0x06054b50, true);
    end.setUint16(8, files.length, true);
    end.setUint16(10, files.length, true);
    end.setUint32(12, size, true);
    end.setUint32(16, offset, true);
    var all = parts.concat(central, [new Uint8Array(end.buffer)]);
    var out = new Uint8Array(all.reduce(function (a, b) { return a + b.length; }, 0));
    var at = 0;
    all.forEach(function (p) { out.set(p, at); at += p.length; });
    return out;
  }

  // A zip's time is local; Hong Kong's.
  function dosTime(date) {
    var t = new Date(date.getTime() + 8 * 3600 * 1000);
    var year = Math.max(1980, t.getUTCFullYear());
    return {
      time: (t.getUTCHours() << 11) | (t.getUTCMinutes() << 5) | (t.getUTCSeconds() >> 1),
      date: ((year - 1980) << 9) | ((t.getUTCMonth() + 1) << 5) | t.getUTCDate(),
    };
  }

  // ---- video ------------------------------------------------------------------------------

  // The video bitrate that keeps a video of seconds under limit bytes, with
  // its sound at audioBits and room for the container.
  function videoBitrate(seconds, limit, audioBits) {
    var bits = limit * 8 * 0.9 / Math.max(seconds, 1) - (audioBits || 0);
    return Math.max(150000, Math.floor(bits));
  }

  var api = {
    nameByRule: nameByRule, renamePlan: renamePlan, stitchLayout: stitchLayout, outputName: outputName,
    crc32: crc32, zip: zip, videoBitrate: videoBitrate,
  };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.StitchLogic = api;
})(this);
