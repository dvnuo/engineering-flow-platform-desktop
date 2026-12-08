/* split.js: Phone screenshots' sorting by home screen, the parts that need no
   page. A tester runs the cases one after another, in Jira ID descending
   order, and takes a screenshot of the phone's home screen between one case
   and the next: in the row of screenshots, taken oldest first, the home
   screens mark where a case ends (Requirements §1.5).

   A home screen is told by a picture's look: a difference hash (dHash) of it
   in a 9 by 8 grid of grey, near the hash of a home screen the member marked.
   A picture neither near nor far is the member's image model's to say. */
(function (root) {
  "use strict";

  var GRID_W = 9, GRID_H = 8;
  // At or under SURE bits apart: a home screen; over UNSURE: not one; between, the model says.
  var SURE = 10, UNSURE = 22;
  // The top of a screen is left out: its clock and notifications change.
  var TOP = 0.06;
  var MOST_MARKED = 8;

  // hashOf turns a 9 by 8 grid of grey (72 numbers, row by row) into 64
  // bits, each saying whether a cell is darker than the one on its right, as
  // 16 hex digits.
  function hashOf(grey) {
    if (!grey || grey.length !== GRID_W * GRID_H) throw new Error("a hash needs " + GRID_W * GRID_H + " values");
    var hex = "";
    for (var y = 0; y < GRID_H; y++) {
      var bits = 0;
      for (var x = 0; x < GRID_W - 1; x++) {
        bits = (bits << 1) | (grey[y * GRID_W + x] < grey[y * GRID_W + x + 1] ? 1 : 0);
      }
      hex += (bits < 16 ? "0" : "") + bits.toString(16);
    }
    return hex;
  }

  // greyOf averages RGBA pixels (a width by height image) into the hash's grid.
  function greyOf(rgba, width, height) {
    var grey = [];
    for (var gy = 0; gy < GRID_H; gy++) {
      for (var gx = 0; gx < GRID_W; gx++) {
        var x0 = Math.floor(gx * width / GRID_W), x1 = Math.max(x0 + 1, Math.floor((gx + 1) * width / GRID_W));
        var y0 = Math.floor(gy * height / GRID_H), y1 = Math.max(y0 + 1, Math.floor((gy + 1) * height / GRID_H));
        var sum = 0, n = 0;
        for (var y = y0; y < y1; y++) {
          for (var x = x0; x < x1; x++) {
            var i = (y * width + x) * 4;
            sum += 0.299 * rgba[i] + 0.587 * rgba[i + 1] + 0.114 * rgba[i + 2];
            n++;
          }
        }
        grey.push(n ? sum / n : 0);
      }
    }
    return grey;
  }

  // distance is how many of two hashes' bits differ.
  function distance(a, b) {
    var d = 0;
    for (var i = 0; i < 16; i++) {
      var x = parseInt(a[i], 16) ^ parseInt(b[i], 16);
      while (x) { d += x & 1; x >>= 1; }
    }
    return d;
  }

  // nearest is the smallest distance from a hash to the marked ones (64 when none).
  function nearest(hash, marked) {
    return (marked || []).reduce(function (best, m) { return Math.min(best, distance(hash, m.hash)); }, 64);
  }

  // judge says "home", "other" or "unsure" for a distance.
  function judge(d) { return d <= SURE ? "home" : d > UNSURE ? "other" : "unsure"; }

  // mark adds a home screen's hash to those marked, the newest first; one
  // already marked as good as this is not added twice.
  function mark(marked, hash, name) {
    var list = (marked || []).filter(function (m) { return distance(m.hash, hash) > 2; });
    list.unshift({ hash: hash, name: name });
    return list.slice(0, MOST_MARKED);
  }

  // groupsOf cuts files (oldest first) at the home screens: a group a case,
  // the home screens left out, no group empty. home(file) says whether a file
  // is a home screen.
  function groupsOf(files, home) {
    var groups = [], current = [], homes = [];
    files.forEach(function (f) {
      if (home(f)) {
        homes.push(f);
        if (current.length) groups.push(current);
        current = [];
      } else {
        current.push(f);
      }
    });
    if (current.length) groups.push(current);
    return { groups: groups, homes: homes };
  }

  // assign gives n groups, in the order they were taken, to the case folders
  // that hold nothing yet, in the order the cases are run; a group past them
  // stays in the Inbox ("").
  function assign(n, folders) {
    var empty = (folders || []).filter(function (f) { return !f.count; }).map(function (f) { return f.name; });
    var out = [];
    for (var i = 0; i < n; i++) out.push(empty[i] || "");
    return out;
  }

  // The question for the model, and its answer read.
  var QUESTION = "Is this screenshot the phone's home screen: its launcher, with the wallpaper and rows of app icons, " +
    "and no app open? Answer with one word: yes or no.";

  function readYes(answer) {
    var text = String(answer || "").trim().toLowerCase().replace(/^[^a-z一-鿿]+/, "");
    if (/^(yes|是|係)/.test(text)) return true;
    if (/^(no|不|否)/.test(text)) return false;
    return null;
  }

  var api = {
    GRID_W: GRID_W, GRID_H: GRID_H, TOP: TOP, SURE: SURE, UNSURE: UNSURE, QUESTION: QUESTION,
    hashOf: hashOf, greyOf: greyOf, distance: distance, nearest: nearest, judge: judge, mark: mark,
    groupsOf: groupsOf, assign: assign, readYes: readYes,
  };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.Split = api;
})(this);
