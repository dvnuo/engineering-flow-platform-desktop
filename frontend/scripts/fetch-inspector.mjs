// Puts the Appium Inspector's web build, the dist-browser folder of the
// appium-inspector-plugin npm package, where Go embeds it for the Mobile tab
// (internal/mobilehost/inspector/dist). Run before every build (npm's
// prebuild); it does nothing when that version is there already.
//
//   SPARK_INSPECTOR_TGZ=<file>  use this package tarball, fetch nothing
//   SPARK_INSPECTOR_SKIP=1      build without the Inspector
//
// The package comes from the npm registry this machine is set up for (npm
// pack), the same as the frontend's own packages. Nothing in it is run.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, normalize, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { gunzipSync } from "node:zlib";

const PACKAGE = "appium-inspector-plugin";
const VERSION = "2026.9.2";

const here = dirname(fileURLToPath(import.meta.url));
const target = resolve(here, "..", "..", "internal", "mobilehost", "inspector", "dist");
const stamp = join(target, ".version");

if (process.env.SPARK_INSPECTOR_SKIP === "1") {
  console.log("fetch-inspector: skipped (SPARK_INSPECTOR_SKIP=1); this build has no Inspector");
  process.exit(0);
}
if (existsSync(join(target, "index.html")) && existsSync(stamp) && readFileSync(stamp, "utf8").trim() === VERSION) {
  process.exit(0);
}

let tarball = process.env.SPARK_INSPECTOR_TGZ || "";
let scratch = "";
try {
  if (!tarball) {
    scratch = mkdtempSync(join(tmpdir(), "spark-inspector-"));
    // Run through npm (npm_execpath), npm's own script is run with node: no
    // shell, so a folder name with a space in it stays one argument.
    const args = ["pack", `${PACKAGE}@${VERSION}`, "--silent", "--pack-destination", scratch];
    const viaNode = process.env.npm_execpath && /\.c?js$/.test(process.env.npm_execpath);
    const name = execFileSync(viaNode ? process.execPath : "npm", viaNode ? [process.env.npm_execpath, ...args] : args, {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "inherit"],
    })
      .trim()
      .split(/\r?\n/)
      .pop();
    tarball = join(scratch, name);
  }
  const files = untar(gunzipSync(readFileSync(tarball)));
  const prefix = "package/dist-browser/";
  const wanted = [...files.entries()].filter(([name]) => name.startsWith(prefix));
  if (!wanted.some(([name]) => name === prefix + "index.html")) {
    throw new Error(`${tarball} holds no ${prefix}index.html`);
  }
  const pkg = JSON.parse(files.get("package/package.json")?.toString("utf8") || "{}");
  if (pkg.name !== PACKAGE || pkg.version !== VERSION) {
    throw new Error(`${tarball} is ${pkg.name}@${pkg.version}, not ${PACKAGE}@${VERSION}`);
  }
  rmSync(target, { recursive: true, force: true });
  for (const [name, data] of wanted) {
    const rel = normalize(name.slice(prefix.length));
    const out = resolve(target, rel);
    if (!out.startsWith(target + sep)) throw new Error(`${name} leads out of the folder`);
    mkdirSync(dirname(out), { recursive: true });
    writeFileSync(out, data);
  }
  writeFileSync(stamp, VERSION + "\n");
  console.log(`fetch-inspector: ${PACKAGE}@${VERSION}, ${readdirSync(target).length} entries in ${target}`);
} catch (error) {
  console.error(`fetch-inspector: could not put the Appium Inspector in place: ${error.message}`);
  console.error("Set SPARK_INSPECTOR_TGZ to a copy of the package, or SPARK_INSPECTOR_SKIP=1 to build without it.");
  process.exit(1);
} finally {
  if (scratch) rmSync(scratch, { recursive: true, force: true });
}

// untar reads a tar archive's regular files, by name.
function untar(buf) {
  const files = new Map();
  let longName = "";
  for (let at = 0; at + 512 <= buf.length; ) {
    const header = buf.subarray(at, at + 512);
    if (header.every((b) => b === 0)) break;
    const text = (from, len) => header.subarray(from, from + len).toString("utf8").replace(/\0.*$/s, "");
    const size = parseInt(text(124, 12).trim() || "0", 8);
    const type = String.fromCharCode(header[156] || 48);
    const prefix = text(345, 155);
    let name = longName || (prefix ? `${prefix}/${text(0, 100)}` : text(0, 100));
    longName = "";
    const body = buf.subarray(at + 512, at + 512 + size);
    if (type === "x") {
      // A pax header: its path record names the next file.
      const found = /(?:^|\n)\d+ path=([^\n]*)\n/.exec(body.toString("utf8"));
      if (found) longName = found[1];
    } else if (type === "L") {
      longName = body.toString("utf8").replace(/\0.*$/s, "");
    } else if (type === "0" || type === "\0") {
      name = name.replace(/^\.\//, "");
      if (!name.split("/").includes("..")) files.set(name, Buffer.from(body));
    }
    at += 512 + Math.ceil(size / 512) * 512;
  }
  return files;
}
