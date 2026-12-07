/* media.js: what the test evidence app does with pictures and videos in the
   page: stitching, the sheet the model looks at, and compressing a video. */
(function (root) {
  "use strict";
  var L = root.EvidenceLogic;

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

  function canvasOf(width, height) {
    var c = document.createElement("canvas");
    c.width = width;
    c.height = height;
    return c;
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

  function bytesToBase64(bytes) {
    return blobToBase64(new Blob([bytes]));
  }

  // The pictures side by side, perRow to a row, at full size: {blob, width, height, scale}.
  async function stitch(urls, perRow, format) {
    var images = [];
    for (var i = 0; i < urls.length; i++) images.push(await loadImage(urls[i]));
    var layout = L.stitchLayout(images.map(function (img) { return { width: img.naturalWidth, height: img.naturalHeight }; }), perRow);
    var canvas = canvasOf(layout.width, layout.height);
    var ctx = canvas.getContext("2d");
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, layout.width, layout.height);
    ctx.imageSmoothingQuality = "high";
    images.forEach(function (img, i) {
      var p = layout.places[i];
      ctx.drawImage(img, p.x, p.y, p.width, p.height);
    });
    var type = format === "jpeg" ? "image/jpeg" : "image/png";
    var blob = await toBlob(canvas, type, 0.92);
    canvas.width = canvas.height = 0;
    return { blob: blob, width: layout.width, height: layout.height, scale: layout.scale };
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
    var layout = L.reviewLayout(parts.map(function (p) { return { width: p.width, height: p.height }; }), 2400);
    var canvas = canvasOf(layout.width, layout.height);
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

  var mediabunny = null;
  function loadMediabunny() {
    // A whole address: in Spark's sandboxed frame this script counts as cross-origin, so a
    // relative import() has no base to resolve against.
    if (!mediabunny) mediabunny = import(new URL("./vendor/mediabunny.min.mjs", document.baseURI).href);
    return mediabunny;
  }

  function even(n) { return Math.max(2, Math.round(n / 2) * 2); }

  // A video compressed under limit bytes, as MP4, in this page (WebCodecs).
  // onProgress gets 0..1. Returns the bytes.
  async function compressVideo(url, limit, onProgress) {
    if (typeof VideoEncoder === "undefined") throw new Error("WebCodecs is not available");
    var mb = await loadMediabunny();
    var blob = await (await fetch(url)).blob();
    var factor = 1;
    for (var attempt = 0; attempt < 3; attempt++) {
      var input = new mb.Input({ source: new mb.BlobSource(blob), formats: mb.ALL_FORMATS });
      var video = await input.getPrimaryVideoTrack();
      if (!video) throw new Error("the file has no video");
      // Mediabunny decodes a see-through layer in workers, which an app's frame may not start.
      // Phone recordings have none; a canvas recorded in a browser can. The packets say, not
      // the header: a browser's WebM may claim one it does not carry.
      var first = await new mb.EncodedPacketSink(video).getFirstPacket();
      if (first && first.sideData && first.sideData.alpha) throw new Error("the video has a see-through layer, which an app in Spark cannot decode");
      var sound = await input.getPrimaryAudioTrack();
      var seconds = await input.computeDuration();
      var audioBits = sound ? 64000 : 0;
      var bits = Math.floor(L.videoBitrate(seconds, limit, audioBits) * factor);
      var longest = bits < 900000 ? 960 : bits < 2500000 ? 1280 : 1920;
      var w = video.displayWidth, h = video.displayHeight;
      var scale = Math.min(1, longest / Math.max(w, h));
      var width = even(w * scale), height = even(h * scale);
      var videoCodec = await mb.getFirstEncodableVideoCodec(["avc", "hevc", "vp9", "av1"], { width: width, height: height, bitrate: bits });
      if (!videoCodec) throw new Error("no video encoder");
      var audioCodec = sound ? await mb.getFirstEncodableAudioCodec(["aac", "opus"], { numberOfChannels: Math.min(2, sound.numberOfChannels || 2), sampleRate: sound.sampleRate || 48000 }) : null;
      var output = new mb.Output({ format: new mb.Mp4OutputFormat({ fastStart: "in-memory" }), target: new mb.BufferTarget() });
      var conversion = await mb.Conversion.init({
        input: input,
        output: output,
        video: { width: width, height: height, fit: "fill", codec: videoCodec, quality: new mb.Quality({ bitrate: bits }), forceTranscode: true },
        audio: audioCodec ? { codec: audioCodec, numberOfChannels: Math.min(2, sound.numberOfChannels || 2), quality: new mb.Quality({ bitrate: audioBits }) } : { discard: true },
        showWarnings: false,
      });
      if (!conversion.isValid) {
        throw new Error((conversion.discardedTracks || []).map(function (d) { return d.reason; }).join(", ") || "the video cannot be converted");
      }
      conversion.onProgress = function (p) { if (onProgress) onProgress(Math.min(1, (attempt + p) / (attempt + 1))); };
      await conversion.execute();
      var bytes = new Uint8Array(output.target.buffer);
      if (bytes.length <= limit) return bytes;
      factor *= 0.7 * limit / bytes.length;
    }
    throw new Error("the video stays larger than the limit");
  }

  root.EvidenceMedia = {
    loadImage: loadImage, stitch: stitch, reviewSheet: reviewSheet, compressVideo: compressVideo,
    blobToBase64: blobToBase64, bytesToBase64: bytesToBase64,
  };
})(this);
