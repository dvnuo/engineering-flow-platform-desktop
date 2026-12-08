/* sheet.js: the one picture Upload evidence shows the model: a case's
   screenshots in a numbered grid, as a JPEG small enough to send. */
(function (root) {
  "use strict";
  var U = root.UploadLogic;

  // A picture from an address of Spark's: asked for with CORS, so that a
  // canvas it is drawn on can still be read.
  function loadImage(url) {
    return new Promise(function (resolve, reject) {
      var img = new Image();
      img.crossOrigin = "anonymous";
      img.onload = function () { resolve(img); };
      img.onerror = function () { reject(new Error("the picture could not be read")); };
      img.src = url;
    });
  }

  function toBlob(canvas, type, quality) {
    return new Promise(function (resolve, reject) {
      canvas.toBlob(function (blob) {
        if (blob) resolve(blob);
        else reject(new Error("the picture is too large for this computer to make"));
      }, type, quality);
    });
  }

  function blobToBase64(blob) {
    return new Promise(function (resolve, reject) {
      var reader = new FileReader();
      reader.onload = function () { resolve(String(reader.result).replace(/^data:[^,]*,/, "")); };
      reader.onerror = function () { reject(reader.error); };
      reader.readAsDataURL(blob);
    });
  }

  // A wide picture (stitched ones) cut into pieces about as wide as a phone's
  // screen is, so that the sheet shows each screen large enough to read.
  function pieces(img) {
    var w = img.naturalWidth, h = img.naturalHeight;
    if (w <= h * 1.2) return [{ img: img, x: 0, y: 0, width: w, height: h }];
    var count = Math.max(1, Math.round(w / (h * 0.5)));
    var each = Math.ceil(w / count);
    var out = [];
    for (var i = 0; i < count; i++) out.push({ img: img, x: i * each, y: 0, width: Math.min(each, w - i * each), height: h });
    return out;
  }

  // The sheet for the model: every picture (or piece of a wide one) numbered
  // in a grid, as a JPEG under maxBytes. Returns {base64, count}.
  async function reviewSheet(urls, maxBytes) {
    var parts = [];
    for (var i = 0; i < urls.length; i++) parts = parts.concat(pieces(await loadImage(urls[i])));
    // More would be too small to read; none is left out without a word.
    if (parts.length > 40) throw new Error("the pictures are too many for one review (" + parts.length + " screens; 40 at most)");
    var layout = U.reviewLayout(parts.map(function (p) { return { width: p.width, height: p.height }; }), 2400);
    var canvas = document.createElement("canvas");
    canvas.width = layout.width;
    canvas.height = layout.height;
    var ctx = canvas.getContext("2d");
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, layout.width, layout.height);
    ctx.font = "bold 22px sans-serif";
    ctx.textBaseline = "top";
    parts.forEach(function (p, i) {
      var place = layout.places[i];
      ctx.fillStyle = "#c62828";
      ctx.fillText(place.label, place.x + 4, place.y - 26);
      ctx.drawImage(p.img, p.x, p.y, p.width, p.height, place.x, place.y, place.width, place.height);
    });
    var quality = 0.86, blob;
    do {
      blob = await toBlob(canvas, "image/jpeg", quality);
      quality -= 0.12;
    } while (blob.size > maxBytes && quality > 0.3);
    canvas.width = canvas.height = 0;
    if (blob.size > maxBytes) throw new Error("the pictures are too many for one review");
    return { base64: await blobToBase64(blob), count: parts.length };
  }

  root.ReviewSheet = { reviewSheet: reviewSheet };
})(this);
